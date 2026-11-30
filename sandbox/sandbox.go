// Package sandbox runs the model's commands in a bubblewrap sandbox that
// lives for one turn. A supervisor inside (the runtime's own binary, see
// MaybeSupervise) runs each command and keeps the shell's directory, its
// environment and any background processes until the sandbox is closed.
//
// Inside, the system is read-only, /workspace (Config.Workspace) is
// read-write, /tmp is empty, and the sandbox has no network and no secrets.
// Its only ways out are the unix sockets in Config.Sockets.
package sandbox

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
)

type Config struct {
	Workspace string            // host directory, mounted read-write at /workspace
	Env       map[string]string // environment on top of the defaults, such as registry mirrors
	Sockets   string            // host directory of unix sockets, mounted at /run/agent/sock; "" for none
	Forwards  []Forward         // loopback ports inside that lead to sockets in Sockets
	ReadOnly  []string          // more host paths to mount read-only at the same path, such as /opt/go
	Mounts    []Mount           // host paths to mount read-only elsewhere, such as the turn's skills
	// Commands are more commands on PATH, after the system's: a name and
	// the program it runs, a path inside the sandbox. The program sees the
	// name as argv[0], as a busybox applet does.
	Commands map[string]string

	MaxInline int // output bytes the model reads inline; 0 means 4KB. Longer output is saved.

	// Cgroup, when set, is a cgroup v2 directory the runtime may write. The
	// sandbox gets its own cgroup under it with Limits.
	Cgroup string
	Limits Limits

	Bwrap      string    // "" means bwrap from PATH
	Supervisor string    // a binary that calls MaybeSupervise first; "" means this process's own
	Log        io.Writer // the supervisor's stderr; nil discards it
}

type Limits struct {
	Memory int64   // bytes; 0 means no limit
	PIDs   int     // 0 means no limit
	CPUs   float64 // 0 means no limit
}

// Mount puts the host path Host at Path inside, read-only.
type Mount struct {
	Host string
	Path string
}

// Forward makes 127.0.0.1:Port inside the sandbox reach the unix socket
// Socket, a file name in Config.Sockets.
type Forward struct {
	Port   int    `json:"port"`
	Socket string `json:"socket"`
}

// defaultEnv is the environment of every command. Caches live under
// /workspace/.cache, which the workspace store leaves out of uploads.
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
	// Package installs run no code from the package; a mirror's settings
	// add the registry itself.
	"npm_config_ignore_scripts": "true",
	"PIP_ONLY_BINARY":           ":all:",
	"GOPROXY":                   "off",
	"GOTOOLCHAIN":               "local",
}

// etc is what the sandbox sees of the host's /etc.
var etc = []string{
	"/etc/alternatives", "/etc/ssl", "/etc/ca-certificates", "/etc/ld.so.cache",
	"/etc/ld.so.conf", "/etc/ld.so.conf.d", "/etc/localtime", "/etc/nsswitch.conf",
	"/etc/passwd", "/etc/group", "/etc/hosts", "/etc/gitconfig", "/etc/npmrc", "/etc/pip.conf",
	"/etc/python3", "/etc/mime.types",
}

type Sandbox struct {
	cfg     Config
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	replies chan reply
	stderr  *tail
	cgroup  string
	child   chan int // the PID of bwrap's child, PID 1 of the sandbox

	mu        sync.Mutex // one request at a time
	closeOnce sync.Once
	closing   chan struct{} // closed when Close starts: a late reply has no one to go to
	exited    chan struct{}
}

// Start starts a sandbox. Close it when the turn ends; that kills every
// process in it.
func Start(cfg Config) (*Sandbox, error) {
	if cfg.MaxInline <= 0 {
		cfg.MaxInline = 4 << 10
	}
	if cfg.Bwrap == "" {
		cfg.Bwrap = "bwrap"
	}
	if cfg.Supervisor == "" {
		exe, err := os.Executable()
		if err != nil {
			return nil, err
		}
		cfg.Supervisor = exe
	}
	ws, err := filepath.Abs(cfg.Workspace)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(ws, 0o755); err != nil {
		return nil, err
	}
	setupJSON, _ := json.Marshal(setup{MaxInline: cfg.MaxInline, Forwards: cfg.Forwards})

	args := []string{
		"--unshare-all", "--die-with-parent", "--new-session", "--info-fd", "3",
		"--ro-bind", "/usr", "/usr",
		"--symlink", "usr/bin", "/bin", "--symlink", "usr/sbin", "/sbin",
		"--symlink", "usr/lib", "/lib", "--symlink", "usr/lib64", "/lib64",
		"--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp", "--tmpfs", "/run",
	}
	for _, p := range append(etc, cfg.ReadOnly...) {
		args = append(args, "--ro-bind-try", p, p)
	}
	for _, m := range cfg.Mounts {
		if !filepath.IsAbs(m.Path) || filepath.Clean(m.Path) != m.Path || m.Path == "/" {
			return nil, fmt.Errorf("sandbox: mount path %q", m.Path)
		}
		args = append(args, "--ro-bind", m.Host, m.Path)
	}
	args = append(args,
		"--bind", ws, Workspace,
		"--ro-bind", cfg.Supervisor, supervisorPath,
	)
	if cfg.Sockets != "" {
		args = append(args, "--ro-bind", cfg.Sockets, SocketDir)
	}
	if len(cfg.Commands) > 0 {
		args = append(args, "--dir", CommandDir)
		for _, name := range slices.Sorted(maps.Keys(cfg.Commands)) {
			if name == "" || strings.ContainsAny(name, "/\x00") || name == "." || name == ".." {
				return nil, fmt.Errorf("sandbox: command name %q", name)
			}
			args = append(args, "--symlink", cfg.Commands[name], CommandDir+"/"+name)
		}
	}
	args = append(args, "--chdir", Workspace, "--clearenv")
	env := map[string]string{}
	for k, v := range defaultEnv {
		env[k] = v
	}
	for k, v := range cfg.Env {
		env[k] = v
	}
	if len(cfg.Commands) > 0 {
		env["PATH"] += ":" + CommandDir
	}
	for k, v := range env {
		args = append(args, "--setenv", k, v)
	}
	args = append(args, supervisorPath, superviseArg, string(setupJSON))

	s := &Sandbox{cfg: cfg, child: make(chan int, 1), replies: make(chan reply), closing: make(chan struct{}), exited: make(chan struct{}), stderr: &tail{max: 4 << 10}}
	s.cmd = exec.Command(cfg.Bwrap, args...)
	s.cmd.Env = []string{} // nothing of the runtime's environment reaches bwrap
	s.cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	var logw io.Writer = s.stderr
	if cfg.Log != nil {
		logw = io.MultiWriter(s.stderr, cfg.Log)
	}
	s.cmd.Stderr = logw
	if cfg.Cgroup != "" {
		fd, dir, err := newCgroup(cfg.Cgroup, cfg.Limits)
		if err != nil {
			return nil, fmt.Errorf("sandbox: cgroup: %w", err)
		}
		defer syscall.Close(fd)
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
	infoW.Close()
	if err != nil {
		info.Close()
		s.removeCgroup()
		return nil, fmt.Errorf("sandbox: %w", err)
	}
	go func() {
		defer info.Close()
		var v struct {
			ChildPID int `json:"child-pid"`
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
			select {
			case s.replies <- r:
			case <-s.closing:
			}
		}
		s.cmd.Wait()
		close(s.exited)
	}()

	select {
	case r := <-s.replies:
		if r.Ready {
			return s, nil
		}
	case <-s.exited:
	case <-time.After(10 * time.Second):
	}
	s.Close()
	return nil, fmt.Errorf("sandbox: did not start: %s", bytes.TrimSpace(s.stderr.bytes()))
}

// errClosed is what a request gets once the sandbox is gone.
var errClosed = errors.New("sandbox: closed")

func (s *Sandbox) do(ctx context.Context, req request) (reply, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, _ := json.Marshal(req)
	if _, err := s.stdin.Write(append(data, '\n')); err != nil {
		return reply{}, errClosed
	}
	select {
	case r := <-s.replies:
		return r, nil
	case <-s.exited:
		return reply{}, fmt.Errorf("sandbox: exited: %s", bytes.TrimSpace(s.stderr.bytes()))
	case <-ctx.Done():
		// The turn is over; nothing more runs in this sandbox.
		s.Close()
		return reply{}, ctx.Err()
	}
}

// Close kills every process in the sandbox and waits for them to go. It is
// safe to call more than once.
//
// It kills PID 1 of the sandbox. The kernel then kills every other process
// in its PID namespace and waits for them before PID 1 is gone, and bwrap
// exits only after that, so when Close returns, nothing in the sandbox runs.
func (s *Sandbox) Close() error {
	s.closeOnce.Do(func() {
		close(s.closing)
		select {
		case pid := <-s.child:
			syscall.Kill(pid, syscall.SIGKILL)
			select {
			case <-s.exited:
			case <-time.After(5 * time.Second):
			}
		case <-time.After(100 * time.Millisecond):
		}
		if s.cmd.Process != nil {
			s.cmd.Process.Kill() // bwrap itself, if it is still there
		}
		s.stdin.Close()
		<-s.exited
		s.removeCgroup()
	})
	return nil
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
		os.Remove(dir)
		return -1, "", err
	}
	return fd, dir, nil
}

func (s *Sandbox) removeCgroup() {
	if s.cgroup == "" {
		return
	}
	// Processes take a moment to leave after the kill.
	for i := 0; i < 50 && os.Remove(s.cgroup) != nil; i++ {
		os.WriteFile(filepath.Join(s.cgroup, "cgroup.kill"), []byte("1"), 0)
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

// PrepareCgroup makes dir, a cgroup v2 directory the process may write, fit
// for Config.Cgroup. cgroup v2 lets only leaf cgroups hold processes, so it
// moves every process in dir (in a container, the runtime and anything
// started with it) into dir/runtime, then turns on the memory, pids and cpu
// controllers for dir's children. Call it once, at startup.
func PrepareCgroup(dir string) error {
	leaf := filepath.Join(dir, "runtime")
	if err := os.MkdirAll(leaf, 0o755); err != nil {
		return err
	}
	procs, err := os.ReadFile(filepath.Join(dir, "cgroup.procs"))
	if err != nil {
		return err
	}
	for _, pid := range strings.Fields(string(procs)) {
		if err := os.WriteFile(filepath.Join(leaf, "cgroup.procs"), []byte(pid), 0); err != nil && !errors.Is(err, syscall.ESRCH) {
			return err
		}
	}
	return os.WriteFile(filepath.Join(dir, "cgroup.subtree_control"), []byte("+memory +pids +cpu"), 0)
}
