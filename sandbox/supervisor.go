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
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/den-agent/den/agent"
)

// MaybeSupervise checks whether this process was started as a sandbox
// supervisor. If so, it runs the supervisor and exits; otherwise it
// returns. Call it first thing in main (and in TestMain), because the
// sandbox runs the runtime's own binary as its supervisor. It is
// F-BOX-01's step 5, inside the sandbox.
func MaybeSupervise() {
	if len(os.Args) < 3 || os.Args[1] != superviseArg {
		return
	}
	var s setup
	if err := json.Unmarshal([]byte(os.Args[2]), &s); err != nil {
		fmt.Fprintln(os.Stderr, "supervisor:", err)
		os.Exit(2) //nolint:revive // MaybeSupervise is the process's main when the sandbox runs it
	}
	if err := supervise(s, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "supervisor:", err) // E5
		os.Exit(1)                                  //nolint:revive // as above
	}
	os.Exit(0) //nolint:revive // as above
}

// supervise sets the supervisor up (F-BOX-01's step 5), then serves the
// runtime's requests one at a time (F-BOX-02, F-BOX-03, F-BOX-04,
// F-BOX-05, F-BOX-06).
func supervise(s setup, in io.Reader, out io.Writer) error {
	// F-BOX-01 5.
	if s.OutDir == "" {
		s.OutDir = OutDir
	}
	for _, d := range []string{stateDir, JobDir} { // the output's directory is made when a file is needed
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err // F-BOX-01 E5
		}
	}
	for _, f := range s.Forwards {
		if err := forward(f); err != nil {
			return err // F-BOX-01 E5
		}
	}
	sv := &supervisor{enc: json.NewEncoder(out), maxInline: s.MaxInline, outDir: s.OutDir, running: map[int]*capture{}}
	if err := sv.send(reply{Ready: true}); err != nil {
		return err
	}
	reqs, readErr := make(chan request), make(chan error, 1)
	go func() {
		defer close(reqs)
		dec := json.NewDecoder(bufio.NewReader(in))
		for {
			var req request
			if err := dec.Decode(&req); err != nil {
				if !errors.Is(err, io.EOF) {
					readErr <- err
				}
				return
			}
			if req.Op == opProgress {
				// F-BOX-03 A1: answered at once, while a command may run.
				if err := sv.send(reply{ID: req.ID, Running: sv.progress(), Current: sv.currentProgress()}); err != nil {
					readErr <- err
					return
				}
				continue
			}
			reqs <- req
		}
	}()
	for {
		req, ok := <-reqs
		if !ok {
			select {
			case err := <-readErr:
				return err
			default:
				return nil
			}
		}
		var rep reply
		var after func()
		var err error
		switch req.Op {
		case opRun:
			rep, after, err = sv.run(req)
		case "write":
			rep.Path, err = write(req.Path, req.Content)
		case "edit":
			rep.Path, rep.Loose, err = edit(req.Path, req.Edits)
		case "view":
			rep.Path, rep.Image, err = view(req.Path)
		case opEnv:
			err = addEnv(req.Env)
		default:
			err = fmt.Errorf("unknown op %q", req.Op)
		}
		if err != nil {
			rep = reply{Err: err.Error()} // F-BOX-02 E5
		}
		if err := sv.send(rep); err != nil {
			return err
		}
		if after != nil {
			// F-BOX-03 3.
			after()
		}
	}
}

// supervisor runs the requests, one at a time, and the jobs, which go on
// while it serves the next requests.
type supervisor struct {
	maxInline int
	outDir    string     // where long output is saved
	mu        sync.Mutex // one line at a time on enc
	enc       *json.Encoder
	runs      int // commands run so far, which name their state files
	jobs      int // commands that became jobs so far, which number them

	jmu     sync.Mutex
	running map[int]*capture // the output of each job still running, by number
	current *capture         // the output of the command a run waits for, while it runs
}

// progressMax is the most of a running job's output that progress shows.
const progressMax = 2 << 10

// progress returns how far each running job has got, in the order of
// their numbers: F-BOX-03 A1.
func (sv *supervisor) progress() []progress {
	// A1
	sv.jmu.Lock()
	defer sv.jmu.Unlock()
	out := make([]progress, 0, len(sv.running))
	for _, n := range slices.Sorted(maps.Keys(sv.running)) {
		tail, cut := sv.running[n].end(progressMax)
		out = append(out, progress{Job: n, Tail: tail, Cut: cut})
	}
	return out
}

// currentProgress is how far the command a run waits for has got, or nil
// when none runs: F-BOX-03 A1.
func (sv *supervisor) currentProgress() *progress {
	sv.jmu.Lock()
	defer sv.jmu.Unlock()
	if sv.current == nil {
		return nil
	}
	tail, cut := sv.current.end(progressMax)
	return &progress{Tail: tail, Cut: cut}
}

func (sv *supervisor) send(rep reply) error {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	return sv.enc.Encode(rep)
}

// prelude runs before each command, with the number of the command's state
// files as $1 (R-BOX-05) and the id of the tool call that runs it as $2. It
// starts the command in the workspace with that id in ToolCallEnv, after
// the state, so a command never inherits an earlier one's. Its trap writes
// the command's final environment to the command's own state file, which
// keepState makes the next command's.
const prelude = `__n=$1; __t=$2; set --; [ -f ` + stateDir + `/env ] && . ` + stateDir + `/env; ` +
	`[ -f ` + stateDir + `/added.env ] && . ` + stateDir + `/added.env; ` +
	`export ` + ToolCallEnv + `="$__t"; unset __t; ` +
	`cd ` + Workspace + `; ` +
	`trap '__s=$?; export -p > ` + stateDir + `/$__n.env; exit $__s' EXIT; ` +
	`set -o pipefail; __c=$(< ` + stateDir + `/$__n.cmd); __p=(); eval "$__c"$'\n''__p=("${PIPESTATUS[@]}" $?)'; ` + closedPipe // kept on one line so eval's line numbers match the command's

// closedPipe ends the command with its own status, except a pipeline that
// failed only because a reader stopped early: `seq 9 | head -1` exits 141
// (SIGPIPE) under pipefail although every stage did its job. So a 141 whose
// last stage succeeded and whose other failures are all 141 ends as 0. __p
// holds the last pipeline's statuses and then the command's; it is empty when
// the command never reached its end. An unclosed heredoc swallows the line
// that fills it, and shows it.
const closedPipe = `__e=$?; [ ${#__p[@]} -eq 0 ] && exit $__e; __s=${__p[-1]}; unset '__p[-1]'; ` +
	`if [ "$__s" = 141 ] && [ ${#__p[@]} -gt 1 ] && [ "${__p[-1]}" = 0 ]; then ` +
	`__s=0; for __x in "${__p[@]}"; do case $__x in 0|141) ;; *) __s=141 ;; esac; done; fi; ` +
	`exit $__s`

// addEnv adds variables that every later command starts with, after the
// environment the last command left, in a file of their own that no
// command's state overwrites.
func addEnv(vars map[string]string) error {
	path := stateDir + "/added.env"
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	var b strings.Builder
	b.Write(old)
	for _, k := range slices.Sorted(maps.Keys(vars)) {
		fmt.Fprintf(&b, "export %s='%s'\n", k, strings.ReplaceAll(vars[k], "'", `'\''`))
	}
	return os.WriteFile(path, []byte(b.String()), 0o600)
}

// finished is how a command's process and the reading of its output
// ended.
type finished struct{ read, wait error }

// run starts a command and waits for it up to its timeout: F-BOX-02's
// steps 3 to 5. A command that becomes a job is F-BOX-03: the reply gives
// its number, and after runs once the reply is sent, to report its end.
func (sv *supervisor) run(req request) (reply, func(), error) {
	// F-BOX-02 3.
	sv.runs++
	n := strconv.Itoa(sv.runs)
	if err := os.WriteFile(stateDir+"/"+n+".cmd", []byte(req.Command), 0o600); err != nil {
		return reply{}, nil, err // F-BOX-02 E5
	}
	// A pipe given as an *os.File lets Wait return as soon as bash exits,
	// even if a background process still holds it.
	pr, pw, err := os.Pipe()
	if err != nil {
		dropState(n)
		return reply{}, nil, err // F-BOX-02 E5
	}
	cmd := exec.CommandContext(context.Background(), "bash", "--noprofile", "--norc", "-c", prelude, "bash", n, req.Name)
	cmd.Dir = Workspace
	cmd.Stdout, cmd.Stderr = pw, pw
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // F-BOX-03 A2 · R-BOX-11
	err = cmd.Start()
	_ = pw.Close()
	if err != nil {
		_ = pr.Close()
		dropState(n)
		return reply{}, nil, err // F-BOX-02 E5
	}
	// F-BOX-02 4.
	out := &capture{dir: sv.outDir, name: req.Name, inline: sv.maxInline, max: maxSaved}
	done := make(chan finished, 1)
	go func() {
		gone := make(chan struct{})
		var werr error
		go func() {
			werr = cmd.Wait()
			// Wake a read that waits, so it takes what bash left in the
			// pipe and stops; the deadline is set before gone is closed.
			_ = pr.SetReadDeadline(time.Now())
			close(gone)
		}()
		readErr := out.read(pr, gone)
		<-gone
		if readErr != nil {
			_ = pr.Close()
		} else {
			// F-BOX-02 A3: what a background process writes now is dropped,
			// until it exits or the sandbox closes.
			go func() {
				_ = pr.SetReadDeadline(time.Time{})
				_, _ = io.Copy(io.Discard, pr)
				_ = pr.Close()
			}()
		}
		done <- finished{read: readErr, wait: werr}
	}()
	// result is the command's whole output and its exit code, once it has
	// ended.
	result := func(fin finished) (shown, int, error) {
		if fin.read != nil {
			out.drop()
			return shown{}, 0, fin.read // F-BOX-02 E5
		}
		code, err := exitCode(fin.wait)
		if err != nil {
			out.drop()
			return shown{}, 0, err // F-BOX-02 E5
		}
		var sh shown
		out.describe(&sh, true)
		return sh, code, nil
	}

	if !req.Background { // F-BOX-02 A2 when it is set
		sv.jmu.Lock()
		sv.current = out
		sv.jmu.Unlock()
		defer func() {
			sv.jmu.Lock()
			sv.current = nil
			sv.jmu.Unlock()
		}()
		timer := time.NewTimer(time.Duration(req.Timeout) * time.Millisecond)
		defer timer.Stop()
		select {
		case fin := <-done:
			// F-BOX-02 5.
			sh, code, err := result(fin)
			keepState(n)
			if err != nil {
				return reply{}, nil, err
			}
			return reply{shown: sh, Exit: code}, nil, nil
		case <-timer.C: // F-BOX-02 A1
		}
	}
	// F-BOX-03 1.
	sv.jobs++
	job := sv.jobs
	sv.jmu.Lock()
	sv.running[job] = out
	sv.jmu.Unlock()
	pidFile := filepath.Join(JobDir, strconv.Itoa(job)+".pid")
	_ = os.WriteFile(pidFile, []byte(strconv.Itoa(cmd.Process.Pid)+"\n"), 0o644)
	rep := reply{Job: job, Moved: !req.Background}
	rep.File, rep.NoFile = out.keep()
	if rep.Moved {
		out.describe(&rep.shown, false) // so far
	}
	after := func() {
		go func() {
			// F-BOX-03 4.
			sh, code, err := result(<-done)
			sv.jmu.Lock()
			delete(sv.running, job)
			sv.jmu.Unlock()
			dropState(n)
			_ = os.Remove(pidFile)
			if err != nil {
				sh = shown{Output: err.Error() + "\n"} // F-BOX-03 E2
			}
			_ = sv.send(reply{Ended: &ended{Job: job, shown: sh, Exit: code}})
		}()
	}
	return rep, after, nil
}

// exitCode is a command's exit code from Wait's error: F-BOX-02's step 7.
func exitCode(err error) (int, error) {
	// 7.
	var exitErr *exec.ExitError
	switch {
	case errors.As(err, &exitErr):
		if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return 128 + int(ws.Signal()), nil
		}
		return exitErr.ExitCode(), nil
	case err != nil:
		return 0, err
	default:
		return 0, nil
	}
}

// keepState makes the environment that command n ended with the one the
// next command starts with (R-BOX-05).
func keepState(n string) {
	for _, name := range []string{"env"} {
		_ = os.Rename(stateDir+"/"+n+"."+name, stateDir+"/"+name)
	}
	_ = os.Remove(stateDir + "/" + n + ".cmd")
}

// dropState removes command n's state files.
func dropState(n string) {
	for _, name := range []string{"env", "cmd"} {
		_ = os.Remove(stateDir + "/" + n + "." + name)
	}
}

// maxSaved is the most of a command's output its file keeps (R-BOX-06).
const maxSaved = 64 << 20

// pipeCapacity is what a pipe holds unread when its size cannot be
// read: Linux's default.
const pipeCapacity = 64 << 10

const chunk = 8 << 10 // the most of each end of a long output that is shown

// capture is a command's output as it is read: all of it counted, its
// start and its last chunk kept, and, once it is longer than inline or the
// command is a job, the first max bytes saved to a file in dir.
type capture struct {
	mu     sync.Mutex // the reading goroutine adds while a job's output so far is described
	dir    string
	name   string // the tool call's, which names the file
	inline int
	max    int
	size   int
	lines  int
	last   byte
	head   []byte // the first max(inline, 2*chunk) bytes
	tail   []byte

	file    *os.File
	path    string
	saved   int   // what the file holds
	saveErr error // why the file has stopped, or never started
}

// read copies r until it ends, or until bash has exited (gone is closed)
// and what it left in the pipe is read: F-BOX-02's step 4. Exiting sets a
// deadline that has passed, to wake a read that waits.
func (c *capture) read(r *os.File, gone <-chan struct{}) error {
	// 4.
	buf := make([]byte, 32<<10)
	for {
		select {
		case <-gone:
			return c.drain(r, buf) // A3
		default:
		}
		n, err := r.Read(buf)
		c.add(buf[:n])
		if err == io.EOF {
			return nil
		}
		if errors.Is(err, os.ErrDeadlineExceeded) {
			<-gone // set only on exit, just before gone is closed
			continue
		}
		if err != nil {
			return err
		}
	}
}

// drain reads what is in r without waiting for more: until it is empty or
// ends. Once bash has exited, what it wrote is all in the pipe, so this
// takes all of it however late it runs. It is F-BOX-02 A3 (R-BOX-07).
func (c *capture) drain(r *os.File, buf []byte) error {
	// A3
	if err := r.SetReadDeadline(time.Time{}); err != nil {
		return err
	}
	rc, err := r.SyscallConn()
	if err != nil {
		return err
	}
	left := pipeCapacity
	_ = rc.Control(func(fd uintptr) {
		if size, err := unix.FcntlInt(fd, unix.F_GETPIPE_SZ, 0); err == nil && size > 0 {
			left = size
		}
	})
	for left > 0 {
		var n int
		var rerr error
		if err := rc.Read(func(fd uintptr) bool {
			n, rerr = syscall.Read(int(fd), buf[:min(len(buf), left)])
			return true // never wait for the pipe
		}); err != nil {
			return err
		}
		if rerr == syscall.EINTR {
			continue
		}
		if rerr == syscall.EAGAIN || (rerr == nil && n == 0) { // empty, or ended
			return nil
		}
		if rerr != nil {
			return rerr
		}
		c.add(buf[:n])
		left -= n
	}
	return nil
}

// add takes the next of a command's output: F-BOX-02's step 4.
func (c *capture) add(p []byte) {
	if len(p) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.size+len(p) > c.inline {
		c.open() // R-BOX-06: longer than inline, so saved
	}
	if room := max(c.inline, 2*chunk) - len(c.head); room > 0 {
		c.head = append(c.head, p[:min(len(p), room)]...)
	}
	c.save(p)
	c.size += len(p)
	c.lines += bytes.Count(p, []byte{'\n'})
	c.last = p[len(p)-1]
	c.tail = append(c.tail, p[max(0, len(p)-chunk):]...)
	if len(c.tail) > chunk {
		c.tail = c.tail[len(c.tail)-chunk:]
	}
}

// open makes the file the output is saved to, once, with what the output
// holds so far (all of it in head, as it is no longer than inline). The
// directory is made again if it is gone. When the file cannot be made,
// the output goes on unsaved: F-BOX-02 A6.
func (c *capture) open() {
	if c.file != nil || c.saveErr != nil {
		return
	}
	// A7
	if err := os.MkdirAll(c.dir, 0o755); err != nil {
		c.saveErr = err // A6
		return
	}
	f, path, err := createOut(c.dir, c.name)
	if err != nil {
		c.saveErr = err // A6
		return
	}
	c.file, c.path = f, path
	c.save(c.head)
}

// save adds p to the file, up to c.max (F-BOX-02 A4); a write that fails
// stops the file where it is (A6).
func (c *capture) save(p []byte) {
	room := c.max - c.saved
	if c.file == nil || c.saveErr != nil || room <= 0 {
		return // A4 · R-BOX-06 once room is gone: counted only.
	}
	n, err := c.file.Write(p[:min(len(p), room)])
	c.saved += n
	c.saveErr = err
}

// keep saves a job's output from now on, as its result names the file:
// F-BOX-03's step 1. It returns the file, or why there is none.
func (c *capture) keep() (path, unsaved string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.open()
	if c.file == nil {
		return "", c.saveErr.Error() // F-BOX-02 A6
	}
	return c.path, ""
}

// drop closes and removes the file, if there is one.
func (c *capture) drop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.dropFile()
}

func (c *capture) dropFile() {
	if c.file == nil {
		return
	}
	_ = c.file.Close()
	if err := os.Remove(c.path); err != nil {
		fmt.Fprintln(os.Stderr, "supervisor:", err)
	}
	c.file = nil
}

// end returns the end of the output so far, at most n bytes, from the
// start of a line when it leaves earlier output out; cut reports that it
// does. It is F-BOX-03 A1 (R-BOX-09).
func (c *capture) end(n int) (tail string, cut bool) {
	// A1
	c.mu.Lock()
	defer c.mu.Unlock()
	t := c.tail
	if len(t) > n {
		t = t[len(t)-n:]
		if i := bytes.IndexByte(t, '\n'); i >= 0 && i < len(t)-1 {
			t = t[i+1:]
		}
	}
	return strings.ToValidUTF8(string(t), "�"), c.size > len(t)
}

// describe fills in the command's output in rep: F-BOX-02's step 6. done
// says the command has ended: its file is closed then, and removed if the
// output is shown whole.
func (c *capture) describe(rep *shown, done bool) {
	// 6. · R-BOX-06
	c.mu.Lock()
	defer c.mu.Unlock()
	if done {
		defer func() {
			if c.file != nil {
				_ = c.file.Close()
			}
		}()
	}
	if c.size <= c.inline {
		rep.Output = string(c.head[:c.size])
		if done {
			c.dropFile()
		}
		return
	}
	lines := c.lines
	if c.last != '\n' {
		lines++
	}
	head := c.head[:min(c.size, 2*chunk)]
	tail := ""
	if c.size > 2*chunk {
		head, tail = head[:chunk], string(c.tail)
	}
	rep.Size, rep.Lines = c.size, lines
	rep.Head, rep.Tail, rep.TailCut = agent.Excerpt(string(head), tail)
	if c.saved == 0 {
		// A6
		rep.Unsaved = c.saveErr.Error()
		if done {
			c.dropFile()
		}
		return
	}
	rep.Saved, rep.Kept = c.path, c.saved
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9_.-]+`)

// createOut creates a new file in dir, named after the tool call.
func createOut(dir, name string) (*os.File, string, error) {
	name = strings.Trim(unsafeName.ReplaceAllString(name, "_"), "._")
	if name == "" {
		name = "output"
	}
	name = name[:min(len(name), 64)]
	path := filepath.Join(dir, name+".txt")
	for i := 2; ; i++ {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o644)
		if !errors.Is(err, os.ErrExist) || i > 10000 {
			return f, path, err
		}
		path = filepath.Join(dir, fmt.Sprintf("%s-%d.txt", name, i))
	}
}

// resolve makes path absolute, relative to the workspace, whatever
// directory bash is in (R-BOX-12).
func resolve(path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(Workspace, path)
}

// write is F-BOX-04's step 2.
func write(path, content string) (string, error) {
	// 2.
	path = resolve(path)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err // E1
	}
	return path, os.WriteFile(path, []byte(content), 0o644) // E1 when it fails
}

// forward listens on a loopback port inside the sandbox and passes each
// connection on to a unix socket that the runtime serves outside: F-BOX-08
// (R-BOX-03).
func forward(f Forward) error {
	// 1.
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", fmt.Sprintf("127.0.0.1:%d", f.Port))
	if err != nil {
		return err // E1
	}
	target := filepath.Join(SocketDir, f.Socket)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				// 2.
				defer func() { _ = c.Close() }()
				u, err := (&net.Dialer{}).DialContext(context.Background(), "unix", target)
				if err != nil {
					return // E2
				}
				defer func() { _ = u.Close() }()
				// 3.
				pipe(c, u)
			}()
		}
	}()
	return nil
}

// pipe copies data in both directions until both are done.
func pipe(a, b net.Conn) {
	done := make(chan struct{}, 2)
	cp := func(dst, src net.Conn) {
		_, _ = io.Copy(dst, src)
		if cw, ok := dst.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		}
		done <- struct{}{}
	}
	go cp(a, b)
	go cp(b, a)
	<-done
	<-done
}
