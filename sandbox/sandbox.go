// Package sandbox runs the model's commands in a bubblewrap sandbox that
// lasts for one turn. A supervisor process inside the sandbox (the
// runtime's own binary; see MaybeSupervise) runs each command. It keeps the
// shell's current directory and environment between commands, and keeps
// background processes running until the sandbox is closed. A command that
// outlasts its timeout, or that asks for it, goes on as a job; the sandbox
// reports each job's end (see Ended).
//
// Inside the sandbox the system is read-only, /workspace (Config.Workspace)
// is writable, and /tmp starts empty. There is no network access and no
// secrets. The only way to reach anything outside is through the unix
// sockets in Config.Sockets.
package sandbox

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	semconv "go.opentelemetry.io/otel/semconv/v1.40.0"
	"go.opentelemetry.io/otel/trace"

	"github.com/den-agent/den/telemetry"
)

// Config configures a sandbox.
type Config struct {
	Workspace string            // host directory, mounted read-write at /workspace
	Env       map[string]string // extra environment on top of the defaults, such as registry mirrors
	Sockets   string            // host directory of unix sockets, mounted at /run/agent/sock; "" for none
	Forwards  []Forward         // loopback ports inside the sandbox that connect to sockets in Sockets
	ReadOnly  []string          // extra host paths to mount read-only at the same path, such as /opt/go
	Mounts    []Mount           // host paths to mount read-only at a different path, such as the turn's skills
	// ReadOnlyWorkspace mounts Workspace read-only, for a subagent. The
	// home directory, the caches and saved output (SubagentOutDir) then go
	// under /tmp.
	ReadOnlyWorkspace bool
	// Commands adds commands to PATH, after the system's own. Each key is
	// a command name and each value is the program it runs, as a path
	// inside the sandbox. The program receives the name as argv[0], the
	// way a busybox applet does.
	Commands map[string]string
	// Path adds directories inside the sandbox to PATH, after Commands, in
	// order. One that does not exist yet is looked in once it does.
	Path []string

	MaxInline int // the most output bytes the model sees in full; 0 means defaultMaxInline. Longer output is saved.
	// NoProgress keeps output out of what a running command shows (Output
	// and Running), for a turn whose output a caller checks before the
	// model reads it: a command's result and a job's end are checked, its
	// output so far is not.
	NoProgress bool

	// Cgroup, if set, is a cgroup v2 directory the runtime can write to.
	// The sandbox gets its own cgroup under it, with Limits applied.
	Cgroup string
	Limits Limits

	Bwrap      string    // "" means bwrap from PATH
	Supervisor string    // a binary that calls MaybeSupervise first; "" means this process's own binary
	Log        io.Writer // receives the supervisor's stderr; nil discards it
}

// runSize caps the sandbox's /run, which is memory (tmpfs) and holds only
// the supervisor's own files: R-BOX-20. /tmp and /dev/shm are on disk.
const runSize = 8 << 20

// Limits caps the resources a sandbox can use.
type Limits struct {
	Memory int64   // bytes; 0 means no limit
	PIDs   int     // 0 means no limit
	CPUs   float64 // 0 means no limit
}

// Mount mounts the host path Host read-only at Path inside the sandbox.
type Mount struct {
	Host string
	Path string
}

// Forward connects 127.0.0.1:Port inside the sandbox to the unix socket
// Socket, which is a file name in Config.Sockets.
type Forward struct {
	Port   int    `json:"port"`
	Socket string `json:"socket"`
}

// defaultEnv is the environment every command starts with (R-BOX-02).
var defaultEnv = map[string]string{
	"PATH":             "/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin",
	"HOME":             Workspace + "/.home",
	"XDG_CACHE_HOME":   Workspace + "/.cache",
	"GOCACHE":          Workspace + "/.cache/go-build",
	"GOMODCACHE":       Workspace + "/.cache/go-mod",
	"GOFLAGS":          "-modcacherw",
	"npm_config_cache": Workspace + "/.cache/npm",
	"PIP_CACHE_DIR":    Workspace + "/.cache/pip",
	"TMPDIR":           "/tmp",
	"LANG":             "C.UTF-8",
	"TERM":             "dumb",
	"NO_COLOR":         "1",
	"PAGER":            "cat",
	"GIT_PAGER":        "cat",
	"PYTHONUNBUFFERED": "1",
	// No registry is set here; a mirror's settings in Config.Env add one.
	"npm_config_ignore_scripts": "true",
	"PIP_ONLY_BINARY":           ":all:",
	"GOPROXY":                   "off",
	"GOTOOLCHAIN":               "local",
}

// EnvNames returns the names of the variables every sandbox sets, sorted.
func EnvNames() []string {
	names := make([]string, 0, len(defaultEnv)+len(readOnlyEnv))
	for k := range defaultEnv {
		names = append(names, k)
	}
	for k := range readOnlyEnv {
		if _, ok := defaultEnv[k]; !ok {
			names = append(names, k)
		}
	}
	slices.Sort(names)
	return names
}

// readOnlyEnv moves what defaultEnv keeps in the workspace to /tmp, for a
// sandbox whose workspace is read-only. The Go module cache stays: it is
// only read.
var readOnlyEnv = map[string]string{
	"HOME":             "/tmp/.home",
	"XDG_CACHE_HOME":   "/tmp/.cache",
	"GOCACHE":          "/tmp/.cache/go-build",
	"npm_config_cache": "/tmp/.cache/npm",
	"PIP_CACHE_DIR":    "/tmp/.cache/pip",
}

// system lists the parts of the host's /etc and /var that the sandbox
// can see.
var system = []string{
	"/etc/alternatives", "/etc/ssl", "/etc/ca-certificates", "/etc/ld.so.cache",
	"/etc/ld.so.conf", "/etc/ld.so.conf.d", "/etc/localtime", "/etc/nsswitch.conf",
	"/etc/passwd", "/etc/group", "/etc/hosts", "/etc/gitconfig", "/etc/npmrc", "/etc/pip.conf",
	"/etc/python3", "/etc/mime.types",
	// Fonts, LibreOffice and matplotlib read their settings and caches
	// here; the office image has them, the base does not.
	"/etc/fonts", "/etc/libreoffice", "/etc/matplotlibrc", "/var/cache/fontconfig", "/var/lib/libreoffice",
}

// Sandbox is a running sandbox. It handles one request at a time.
type Sandbox struct {
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	replies chan reply
	stderr  *tail
	cgroup  string
	scratch string   // the host directory of the sandbox's /tmp and /dev/shm
	child   chan int // the PID of bwrap's child, which is PID 1 in the sandbox

	noProgress bool // Config.NoProgress

	mu        sync.Mutex // allows one request at a time
	wmu       sync.Mutex // one line at a time on stdin
	closeOnce sync.Once

	pmu     sync.Mutex
	nextID  int                // the last progress request's id
	pending map[int]chan reply // progress requests waiting for their reply, by id

	jmu     sync.Mutex
	serving served       // the request being served, for the job its reply may start
	jobs    map[int]*job // the jobs still running, by number
	ended   []string     // notices of the jobs that ended, not yet taken
	changed chan struct{}
	closing chan struct{} // closed when Close starts, since a late reply has no one to receive it
	exited  chan struct{}
}

const (
	defaultMaxInline = 16 << 10         // Config.MaxInline when it is 0
	startTimeout     = 10 * time.Second // how long Start waits for the supervisor
	childWait        = 100 * time.Millisecond
	killWait         = 5 * time.Second // how long Close waits for PID 1's namespace to empty
)

// Start starts a sandbox: F-BOX-01. Close it when the turn ends, which
// kills every process in it.
func Start(cfg Config) (*Sandbox, error) {
	// 1.
	if cfg.MaxInline <= 0 {
		cfg.MaxInline = defaultMaxInline
	}
	if cfg.Bwrap == "" {
		cfg.Bwrap = "bwrap"
	}
	if cfg.Supervisor == "" {
		exe, err := os.Executable()
		if err != nil {
			return nil, err // E1
		}
		cfg.Supervisor = exe
	}
	ws, err := filepath.Abs(cfg.Workspace)
	if err != nil {
		return nil, err // E1
	}
	if err = os.MkdirAll(ws, 0o755); err != nil {
		return nil, err // E1
	}
	// R-BOX-20
	scratch, err := os.MkdirTemp("", "sandbox-")
	if err != nil {
		return nil, err // E1
	}
	started := false
	defer func() {
		if !started {
			_ = removeTree(scratch)
		}
	}()
	for _, dir := range []string{"tmp", "shm"} {
		if err = os.Mkdir(filepath.Join(scratch, dir), 0o755); err != nil {
			return nil, err // E1
		}
	}
	st := setup{MaxInline: cfg.MaxInline, Forwards: cfg.Forwards}
	bind := "--bind"
	if cfg.ReadOnlyWorkspace { // A1
		st.OutDir, bind = SubagentOutDir, "--ro-bind"
	}
	setupJSON, _ := json.Marshal(st)

	// 2. · R-BOX-01
	args := []string{
		// --unshare-all only tries a user namespace; --disable-userns needs
		// one, and keeps a process in it from making another. R-BOX-01.
		"--unshare-all", "--unshare-user", "--disable-userns",
		"--die-with-parent", "--new-session", "--info-fd", "3",
		"--ro-bind", "/usr", "/usr",
		"--proc", "/proc",
		// bwrap's /dev is a tmpfs with no size: read-only, it takes no files,
		// and /dev/shm on it gets a size of its own. R-BOX-20.
		"--dev", "/dev", "--remount-ro", "/dev",
	}
	args = append(args,
		"--bind", filepath.Join(scratch, "shm"), "/dev/shm",
		"--bind", filepath.Join(scratch, "tmp"), "/tmp",
		"--size", strconv.Itoa(runSize), "--tmpfs", "/run",
	)
	for _, dir := range []string{"bin", "sbin", "lib", "lib64"} {
		args = append(args, "--symlink", "usr/"+dir, "/"+dir)
	}
	for _, p := range append(system, cfg.ReadOnly...) {
		args = append(args, "--ro-bind-try", p, p)
	}
	for _, m := range cfg.Mounts {
		if !filepath.IsAbs(m.Path) || filepath.Clean(m.Path) != m.Path || m.Path == "/" { // E2
			return nil, fmt.Errorf("sandbox: mount path %q", m.Path)
		}
		args = append(args, "--ro-bind", m.Host, m.Path)
	}
	args = append(args,
		bind, ws, Workspace,
		"--ro-bind", cfg.Supervisor, supervisorPath,
	)
	if cfg.Sockets != "" {
		args = append(args, "--ro-bind", cfg.Sockets, SocketDir)
	}
	if len(cfg.Commands) > 0 {
		args = append(args, "--dir", CommandDir)
		for _, name := range slices.Sorted(maps.Keys(cfg.Commands)) {
			if name == "" || strings.ContainsAny(name, "/\x00") || name == "." || name == ".." { // E2
				return nil, fmt.Errorf("sandbox: command name %q", name)
			}
			args = append(args, "--symlink", cfg.Commands[name], CommandDir+"/"+name)
		}
	}
	// 3.
	args = append(args, "--chdir", Workspace, "--clearenv")
	env := map[string]string{}
	maps.Copy(env, defaultEnv)
	maps.Copy(env, cfg.Env)
	if cfg.ReadOnlyWorkspace {
		maps.Copy(env, readOnlyEnv)
	}
	if len(cfg.Commands) > 0 {
		env["PATH"] += ":" + CommandDir
	}
	for _, p := range cfg.Path {
		if !filepath.IsAbs(p) || filepath.Clean(p) != p || strings.Contains(p, ":") { // E3
			return nil, fmt.Errorf("sandbox: path %q", p)
		}
		env["PATH"] += ":" + p
	}
	for k, v := range env {
		args = append(args, "--setenv", k, v)
	}
	args = append(args, supervisorPath, superviseArg, string(setupJSON))

	// 4.
	s := &Sandbox{
		scratch: scratch, child: make(chan int, 1), replies: make(chan reply), closing: make(chan struct{}), exited: make(chan struct{}), stderr: &tail{max: 4 << 10},
		jobs: map[int]*job{}, changed: make(chan struct{}, 1), noProgress: cfg.NoProgress,
	}
	s.cmd = exec.Command(cfg.Bwrap, args...) //nolint:gosec,noctx // the runtime's own bwrap; Close ends it, not a context
	s.cmd.Env = []string{}                   // none of the runtime's environment reaches bwrap
	s.cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	var logw io.Writer = s.stderr
	if cfg.Log != nil {
		logw = io.MultiWriter(s.stderr, cfg.Log)
	}
	s.cmd.Stderr = logw
	if cfg.Cgroup != "" { // A2 · R-BOX-20
		fd, dir, cerr := newCgroup(cfg.Cgroup, cfg.Limits)
		if cerr != nil {
			return nil, fmt.Errorf("sandbox: cgroup: %w", cerr) // E4
		}
		defer func() { _ = syscall.Close(fd) }()
		s.cgroup = dir
		s.cmd.SysProcAttr.UseCgroupFD, s.cmd.SysProcAttr.CgroupFD = true, fd
	}
	if s.stdin, err = s.cmd.StdinPipe(); err != nil {
		return nil, err
	}
	stdout, err := s.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	info, infoW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	s.cmd.ExtraFiles = []*os.File{infoW}
	err = s.cmd.Start()
	_ = infoW.Close()
	if err != nil {
		_ = info.Close()
		s.removeCgroup()
		return nil, fmt.Errorf("sandbox: %w", err) // E4
	}
	go func() {
		defer func() { _ = info.Close() }()
		var v struct {
			ChildPID int `json:"child-pid"` //nolint:tagliatelle // bwrap's --info-fd names it
		}
		if json.NewDecoder(info).Decode(&v) == nil && v.ChildPID > 0 {
			s.child <- v.ChildPID
		}
	}()
	go func() {
		dec := json.NewDecoder(bufio.NewReader(stdout))
		for {
			var r reply
			if err := dec.Decode(&r); err != nil {
				break
			}
			if r.Ended != nil {
				s.end(*r.Ended)
				continue
			}
			if r.ID != 0 {
				s.pmu.Lock()
				if ch := s.pending[r.ID]; ch != nil {
					ch <- r // buffered: one reply per id
					delete(s.pending, r.ID)
				}
				s.pmu.Unlock()
				continue
			}
			if r.Job > 0 {
				s.begin(r) // F-BOX-03 2.
			}
			select {
			case s.replies <- r:
			case <-s.closing:
			}
		}
		_ = s.cmd.Wait() // its stderr is kept for the errors
		close(s.exited)
	}()

	// 6.
	select {
	case r := <-s.replies:
		if r.Ready {
			started = true
			return s, nil
		}
	case <-s.exited:
	case <-time.After(startTimeout):
	}
	_ = s.Close() // E5
	return nil, fmt.Errorf("sandbox: did not start: %s", bytes.TrimSpace(s.stderr.bytes()))
}

// errClosed is returned for a request made after the sandbox is gone.
var errClosed = errors.New("sandbox: closed")

// do sends req to the supervisor and waits for its reply, one request at
// a time: F-BOX-02's step 2, which write, edit and view share.
func (s *Sandbox) do(ctx context.Context, req request) (reply, error) {
	// 2.
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return reply{}, err // E2
	}
	s.jmu.Lock()
	s.serving = served{ctx: ctx, req: req, busy: true}
	s.jmu.Unlock()
	defer func() {
		s.jmu.Lock()
		s.serving.busy = false
		s.jmu.Unlock()
	}()
	if err := s.write(req); err != nil {
		return reply{}, errClosed // E4
	}
	select {
	case r := <-s.replies:
		if r.Err != "" {
			return reply{}, errors.New(r.Err) // E5
		}
		return r, nil
	case <-s.exited:
		return reply{}, fmt.Errorf("sandbox: exited: %s", bytes.TrimSpace(s.stderr.bytes())) // E4
	case <-ctx.Done():
		// E3: nothing else will run in this sandbox.
		_ = s.Close()
		return reply{}, ctx.Err()
	}
}

// Close kills every process in the sandbox and waits for them to exit, so
// when it returns nothing in the sandbox is still running: F-BOX-07
// (R-BOX-19). It is safe to call more than once. Its error is only that
// the sandbox's /tmp could not be removed from the disk.
func (s *Sandbox) Close() error {
	var closeErr error
	s.closeOnce.Do(func() { // A1
		// 1.
		close(s.closing)
		// 2.
		select {
		case pid := <-s.child:
			select {
			case <-s.exited: // A2
			default:
				_ = syscall.Kill(pid, syscall.SIGKILL)
				select {
				case <-s.exited:
				case <-time.After(killWait):
				}
			}
		case <-time.After(childWait): // A2
		}
		// 3.
		if s.cmd.Process != nil {
			_ = s.cmd.Process.Kill()
		}
		_ = s.stdin.Close()
		<-s.exited
		// 4.
		s.removeCgroup()
		// 5.
		if err := removeTree(s.scratch); err != nil {
			closeErr = fmt.Errorf("sandbox: remove /tmp: %w", err)
		}
		// 6.
		// F-BOX-03 E1
		s.jmu.Lock()
		for _, j := range s.jobs {
			j.span.SetAttributes(telemetry.JobKilled.Bool(true))
			j.span.End()
		}
		clear(s.jobs)
		s.jmu.Unlock()
	})
	return closeErr
}

// served is a request and the context of the tool call that made it.
type served struct {
	ctx  context.Context //nolint:containedctx // held only while its request is served, for the span of the job it starts
	req  request
	busy bool // the request has no reply yet
}

// job is a command that went on in the background.
type job struct {
	command string // what the model sees of it
	waited  bool   // it outlasted its timeout, so the turn waits for it
	span    trace.Span
}

// begin records the job that a run's reply starts: F-BOX-03's step 2.
func (s *Sandbox) begin(r reply) {
	s.jmu.Lock()
	defer s.jmu.Unlock()
	_, span := telemetry.Start(context.WithoutCancel(s.serving.ctx), "bash job",
		telemetry.JobNumber.Int(r.Job), telemetry.JobMoved.Bool(r.Moved))
	s.jobs[r.Job] = &job{command: summary(s.serving.req.Command), waited: r.Moved, span: span}
}

// end records a job's end and keeps its notice for Ended: step 5 of
// F-BOX-03.
func (s *Sandbox) end(e ended) {
	// 5.
	s.jmu.Lock()
	j := s.jobs[e.Job]
	delete(s.jobs, e.Job)
	if j != nil {
		j.span.SetAttributes(semconv.ProcessExitCode(e.Exit))
		j.span.End()
		s.ended = append(s.ended, msgJobEnded(e.Job, j.command, shownText(e.shown), e.Exit))
	}
	s.jmu.Unlock()
	select {
	case s.changed <- struct{}{}:
	default:
	}
}

// Ended returns a notice for each job that ended since the last call, in
// the order they ended: what the model reads of it, with its output and
// exit code. It is F-BOX-03's step 6.
func (s *Sandbox) Ended() []string {
	// 6.
	s.jmu.Lock()
	defer s.jmu.Unlock()
	out := s.ended
	s.ended = nil
	return out
}

// Waiting reports whether a job the turn waits for is still running: a
// command that outlasted its timeout. A command started in the background
// is not waited for. It is F-BOX-03's step 6 (R-BOX-10).
func (s *Sandbox) Waiting() bool {
	s.jmu.Lock()
	defer s.jmu.Unlock()
	for _, j := range s.jobs {
		if j.waited { // A4
			return true
		}
	}
	return false
}

// write sends a request line to the supervisor.
func (s *Sandbox) write(req request) error {
	data, _ := json.Marshal(req)
	s.wmu.Lock()
	defer s.wmu.Unlock()
	_, err := s.stdin.Write(append(data, '\n'))
	return err
}

// progress asks the supervisor how far the running command and jobs have
// got. It does not wait for the request being served: the supervisor
// answers it at once, so it may be called while a command runs.
func (s *Sandbox) progress(ctx context.Context) (reply, error) {
	ch := make(chan reply, 1)
	s.pmu.Lock()
	s.nextID++
	id := s.nextID
	if s.pending == nil {
		s.pending = map[int]chan reply{}
	}
	s.pending[id] = ch
	s.pmu.Unlock()
	defer func() {
		s.pmu.Lock()
		delete(s.pending, id)
		s.pmu.Unlock()
	}()
	if err := s.write(request{Op: opProgress, ID: id}); err != nil {
		return reply{}, errClosed
	}
	select {
	case r := <-ch:
		return r, nil
	case <-s.exited:
		return reply{}, errClosed
	case <-s.closing:
		return reply{}, errClosed
	case <-ctx.Done():
		return reply{}, ctx.Err()
	}
}

// Output returns the end of the output so far of the command a bash call
// waits for: at most 2KB, from the start of a line, with cut set when
// earlier output is left out. ok is false when no such command runs. It
// may be called while the command runs (F-BOX-03 A1).
func (s *Sandbox) Output(ctx context.Context) (tail string, cut, ok bool) {
	s.jmu.Lock()
	busy := s.serving.busy && s.serving.req.Op == opRun && !s.serving.req.Background
	s.jmu.Unlock()
	if !busy || s.noProgress {
		return "", false, false
	}
	ctx, span := telemetry.Start(ctx, "bash command progress")
	r, err := s.progress(ctx)
	telemetry.End(span, err)
	if err != nil || r.Current == nil {
		return "", false, false
	}
	return r.Current.Tail, r.Current.Cut, true
}

// Running returns a notice for each job still running, with the end of
// its output so far: F-BOX-03 A1. It asks the supervisor only if a job
// runs, and may be called while a command runs: the supervisor answers
// it at once.
func (s *Sandbox) Running(ctx context.Context) []string {
	// A1
	s.jmu.Lock()
	n := len(s.jobs)
	if s.noProgress {
		defer s.jmu.Unlock()
		out := make([]string, 0, n)
		for _, k := range slices.Sorted(maps.Keys(s.jobs)) {
			out = append(out, msgJobStillRunning(k, s.jobs[k].command))
		}
		return out
	}
	s.jmu.Unlock()
	if n == 0 {
		return nil
	}
	ctx, span := telemetry.Start(ctx, "bash job progress", telemetry.JobCount.Int(n))
	r, err := s.progress(ctx)
	telemetry.End(span, err)
	if err != nil {
		return nil // E3
	}
	s.jmu.Lock()
	defer s.jmu.Unlock()
	out := make([]string, 0, len(r.Running))
	for _, p := range r.Running {
		if j := s.jobs[p.Job]; j != nil { // nil: it ended meanwhile, and its notice says so
			out = append(out, msgJobRunning(p.Job, j.command, p.Tail, p.Cut))
		}
	}
	return out
}

// Commands returns what the model sees of each command running now: the
// one a bash call waits for, then the jobs.
func (s *Sandbox) Commands() []string {
	s.jmu.Lock()
	defer s.jmu.Unlock()
	var out []string
	if s.serving.busy && s.serving.req.Op == opRun {
		out = append(out, summary(s.serving.req.Command))
	}
	for _, n := range slices.Sorted(maps.Keys(s.jobs)) {
		out = append(out, s.jobs[n].command)
	}
	return out
}

// Changed receives when a job ends.
func (s *Sandbox) Changed() <-chan struct{} { return s.changed }

// Paused returns a notice for each job still running, which closing the
// sandbox at the end of a paused turn kills: F-BOX-03 A3.
func (s *Sandbox) Paused() []string {
	// A3
	s.jmu.Lock()
	defer s.jmu.Unlock()
	out := make([]string, 0, len(s.jobs))
	for _, n := range slices.Sorted(maps.Keys(s.jobs)) {
		out = append(out, msgJobPaused(n, s.jobs[n].command))
	}
	return out
}

// summaryRunes is the most of a command's first line that its job's
// notices show.
const summaryRunes = 60

// summary is what a job's notice shows of its command: its first line,
// cut short.
func summary(command string) string {
	line, _, more := strings.Cut(strings.TrimSpace(command), "\n")
	if r := []rune(line); len(r) > summaryRunes {
		line, more = string(r[:summaryRunes]), true
	}
	if more {
		line += " …"
	}
	return line
}

func newCgroup(parent string, l Limits) (fd int, dir string, err error) {
	dir, err = os.MkdirTemp(parent, "sandbox-")
	if err != nil {
		return -1, "", err
	}
	set := func(file, value string) error {
		return os.WriteFile(filepath.Join(dir, file), []byte(value), 0)
	}
	if l.Memory > 0 {
		err = errors.Join(err, set("memory.max", strconv.FormatInt(l.Memory, 10)), set("memory.swap.max", "0"))
	}
	if l.PIDs > 0 {
		err = errors.Join(err, set("pids.max", strconv.Itoa(l.PIDs)))
	}
	if l.CPUs > 0 {
		err = errors.Join(err, set("cpu.max", fmt.Sprintf("%d 100000", int(l.CPUs*100000))))
	}
	if err == nil {
		fd, err = syscall.Open(dir, syscall.O_DIRECTORY|syscall.O_RDONLY|syscall.O_CLOEXEC, 0)
	}
	if err != nil {
		_ = os.Remove(dir)
		return -1, "", err
	}
	return fd, dir, nil
}

func (s *Sandbox) removeCgroup() {
	if s.cgroup == "" {
		return
	}
	// Processes take a moment to leave the cgroup after being killed.
	for i := 0; i < 50 && os.Remove(s.cgroup) != nil; i++ {
		_ = os.WriteFile(filepath.Join(s.cgroup, "cgroup.kill"), []byte("1"), 0)
		time.Sleep(20 * time.Millisecond)
	}
}

// tail keeps the last max bytes written to it, for error messages.
type tail struct {
	mu  sync.Mutex
	buf []byte
	max int
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > t.max {
		t.buf = t.buf[len(t.buf)-t.max:]
	}
	return len(p), nil
}

func (t *tail) bytes() []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	return bytes.Clone(t.buf)
}

// PrepareCgroup sets up dir, a cgroup v2 directory this process can write
// to, so it can be used as Config.Cgroup: it moves every process in dir
// into dir/runtime, and enables the memory, pids and cpu controllers for
// dir's children. Call it once, at startup. It is F-BOX-09.
func PrepareCgroup(dir string) error {
	// 1.
	leaf := filepath.Join(dir, "runtime")
	if err := os.MkdirAll(leaf, 0o755); err != nil { //nolint:gosec // dir is the operator's config, not input
		return err // E1
	}
	// 2.
	procs, err := os.ReadFile(filepath.Join(dir, "cgroup.procs")) //nolint:gosec // as above
	if err != nil {
		return err // E1
	}
	for pid := range strings.FieldsSeq(string(procs)) {
		// A1: a process that exited is skipped.
		if err := os.WriteFile(filepath.Join(leaf, "cgroup.procs"), []byte(pid), 0); err != nil && !errors.Is(err, syscall.ESRCH) { //nolint:gosec // as above
			return err // E1
		}
	}
	// 3.
	return os.WriteFile(filepath.Join(dir, "cgroup.subtree_control"), []byte("+memory +pids +cpu"), 0) //nolint:gosec // as above
}

// removeTree removes dir and everything in it, making each directory
// writable first, since a command may have left one read-only.
func removeTree(dir string) error {
	if root, err := os.OpenRoot(dir); err == nil {
		_ = fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
			if err == nil && d.IsDir() {
				_ = root.Chmod(p, 0o700)
			}
			return nil
		})
		_ = root.Close()
	}
	return os.RemoveAll(dir)
}
