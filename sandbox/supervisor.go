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

	"github.com/den-agent/harness/agent"
)

// MaybeSupervise checks whether this process was started as a sandbox
// supervisor. If so, it runs the supervisor and exits; otherwise it
// returns. Call it first thing in main (and in TestMain), because the
// sandbox runs the runtime's own binary as its supervisor.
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
		fmt.Fprintln(os.Stderr, "supervisor:", err)
		os.Exit(1) //nolint:revive // as above
	}
	os.Exit(0) //nolint:revive // as above
}

func supervise(s setup, in io.Reader, out io.Writer) error {
	if s.OutDir == "" {
		s.OutDir = OutDir
	}
	for _, d := range []string{stateDir, s.OutDir, JobDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	for _, f := range s.Forwards {
		if err := forward(f); err != nil {
			return err
		}
	}
	sv := &supervisor{enc: json.NewEncoder(out), maxInline: s.MaxInline, outDir: s.OutDir, running: map[int]*capture{}}
	if err := sv.send(reply{Ready: true}); err != nil {
		return err
	}
	dec := json.NewDecoder(bufio.NewReader(in))
	for {
		var req request
		if err := dec.Decode(&req); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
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
		case "jobs":
			rep.Running = sv.progress()
		default:
			err = fmt.Errorf("unknown op %q", req.Op)
		}
		if err != nil {
			rep = reply{Err: err.Error()}
		}
		if err := sv.send(rep); err != nil {
			return err
		}
		if after != nil {
			after() // a job's end is reported only after the reply that names it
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
}

// progressMax is the most of a running job's output that progress shows.
const progressMax = 2 << 10

// progress returns how far each running job has got, in the order of
// their numbers.
func (sv *supervisor) progress() []progress {
	sv.jmu.Lock()
	defer sv.jmu.Unlock()
	out := make([]progress, 0, len(sv.running))
	for _, n := range slices.Sorted(maps.Keys(sv.running)) {
		tail, cut := sv.running[n].end(progressMax)
		out = append(out, progress{Job: n, Tail: tail, Cut: cut})
	}
	return out
}

func (sv *supervisor) send(rep reply) error {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	return sv.enc.Encode(rep)
}

// prelude runs before each command, with the number of the command's state
// files as $1. It restores the directory and environment the last command
// in the foreground ended with and turns on pipefail. It also sets a trap
// so that however the command exits, its final directory and environment
// are written to its own state files; they become the next command's only
// if the command ends in the foreground (see keepState). The command runs
// through eval, so bash reports errors as "bash: line N" using the
// command's own line numbers.
const prelude = `__n=$1; set --; [ -f ` + stateDir + `/env ] && . ` + stateDir + `/env; ` +
	`cd -- "$(cat ` + stateDir + `/cwd 2>/dev/null || echo ` + Workspace + `)" 2>/dev/null || cd ` + Workspace + `; ` +
	`trap '__s=$?; pwd > ` + stateDir + `/$__n.cwd; export -p > ` + stateDir + `/$__n.env; exit $__s' EXIT; ` +
	`set -o pipefail; __c=$(< ` + stateDir + `/$__n.cmd); eval "$__c"` // kept on one line so eval's line numbers match the command's

// finished is how a command's process and the reading of its output
// ended.
type finished struct{ read, wait error }

// run starts a command. It waits for the command to end, up to its
// timeout, and replies with its output and exit code. A command that
// outlasts its timeout, or that asks to run in the background, goes on as
// a job: the reply gives its number and its output so far, and after runs
// once the reply is sent, to report the job's end when it comes.
func (sv *supervisor) run(req request) (reply, func(), error) {
	sv.runs++
	n := strconv.Itoa(sv.runs)
	if err := os.WriteFile(stateDir+"/"+n+".cmd", []byte(req.Command), 0o600); err != nil {
		return reply{}, nil, err
	}
	path := outPath(sv.outDir, req.Name)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_EXCL, 0o644)
	if err != nil {
		dropState(n)
		return reply{}, nil, err
	}
	// The command's stdout and stderr go to one pipe, in order, which is
	// read here. A pipe given as an *os.File lets Wait return as soon as
	// bash exits, even if a background process still holds it.
	pr, pw, err := os.Pipe()
	if err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		dropState(n)
		return reply{}, nil, err
	}
	cmd := exec.CommandContext(context.Background(), "bash", "--noprofile", "--norc", "-c", prelude, "bash", n)
	cmd.Dir = Workspace
	cmd.Stdout, cmd.Stderr = pw, pw
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // own process group, so stopping a job stops its children too
	err = cmd.Start()
	_ = pw.Close()
	if err != nil {
		_ = pr.Close()
		_ = f.Close()
		_ = os.Remove(path)
		dropState(n)
		return reply{}, nil, err
	}
	out := &capture{file: f, max: maxSaved}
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
			// A background process may go on writing: what it writes is
			// dropped, as the harness section says, until it exits or the
			// sandbox closes.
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
		defer func() { _ = f.Close() }()
		if fin.read != nil {
			_ = os.Remove(path)
			return shown{}, 0, fin.read
		}
		code, err := exitCode(fin.wait)
		if err != nil {
			_ = os.Remove(path)
			return shown{}, 0, err
		}
		var sh shown
		err = out.describe(path, sv.maxInline, &sh, true)
		return sh, code, err
	}

	if !req.Background {
		timer := time.NewTimer(time.Duration(req.Timeout) * time.Millisecond)
		defer timer.Stop()
		select {
		case fin := <-done:
			sh, code, err := result(fin)
			keepState(n)
			if err != nil {
				return reply{}, nil, err
			}
			return reply{shown: sh, Exit: code}, nil, nil
		case <-timer.C:
		}
	}
	sv.jobs++
	job := sv.jobs
	sv.jmu.Lock()
	sv.running[job] = out
	sv.jmu.Unlock()
	// The PID is in a file rather than in what the model reads, which so
	// stays the same from one run to the next.
	pidFile := filepath.Join(JobDir, strconv.Itoa(job)+".pid")
	_ = os.WriteFile(pidFile, []byte(strconv.Itoa(cmd.Process.Pid)+"\n"), 0o644)
	rep := reply{Job: job, File: path, Moved: !req.Background}
	if rep.Moved {
		_ = out.describe(path, sv.maxInline, &rep.shown, false) // so far
	}
	after := func() {
		go func() {
			sh, code, err := result(<-done)
			sv.jmu.Lock()
			delete(sv.running, job)
			sv.jmu.Unlock()
			dropState(n)
			_ = os.Remove(pidFile)
			if err != nil {
				sh = shown{Output: err.Error() + "\n"}
			}
			_ = sv.send(reply{Ended: &ended{Job: job, shown: sh, Exit: code}})
		}()
	}
	return rep, after, nil
}

// exitCode is a command's exit code from Wait's error. A command killed by
// a signal gets 128 plus the signal's number, as in bash.
func exitCode(err error) (int, error) {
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

// keepState makes the directory and environment that command n ended with
// the ones the next command starts with. A command killed before its trap
// ran wrote none, so the last ones stay.
func keepState(n string) {
	for _, name := range []string{"cwd", "env"} {
		_ = os.Rename(stateDir+"/"+n+"."+name, stateDir+"/"+name)
	}
	_ = os.Remove(stateDir + "/" + n + ".cmd")
}

// dropState removes command n's state files: a job's directory and
// environment do not carry over, since later commands have run since.
func dropState(n string) {
	for _, name := range []string{"cwd", "env", "cmd"} {
		_ = os.Remove(stateDir + "/" + n + "." + name)
	}
}

// maxSaved is the most of a command's output its file keeps. The rest is
// counted, and its end shown, but not stored.
const maxSaved = 64 << 20

// pipeCapacity is what a pipe holds unread when its size cannot be
// read: Linux's default.
const pipeCapacity = 64 << 10

const chunk = 8 << 10 // the most of each end of a long output that is shown

// capture is a command's output as it is read: the first max bytes go to
// file; all of it is counted; its last chunk is kept.
type capture struct {
	mu       sync.Mutex // the reading goroutine adds while a job's output so far is described
	file     *os.File
	max      int
	size     int
	lines    int
	last     byte
	tail     []byte
	writeErr error
}

// read copies r until it ends, or until bash has exited (gone is closed)
// and what it left in the pipe is read. Exiting sets a deadline that has
// passed, to wake a read that waits.
func (c *capture) read(r *os.File, gone <-chan struct{}) error {
	buf := make([]byte, 32<<10)
	for {
		select {
		case <-gone:
			return c.drain(r, buf)
		default:
		}
		n, err := r.Read(buf)
		c.add(buf[:n])
		if err == io.EOF {
			return c.writeErr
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
// takes all of it however late it runs. It reads at most the pipe's size,
// so a background process that goes on writing cannot keep it.
func (c *capture) drain(r *os.File, buf []byte) error {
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
			return c.writeErr
		}
		if rerr != nil {
			return rerr
		}
		c.add(buf[:n])
		left -= n
	}
	return c.writeErr
}

func (c *capture) add(p []byte) {
	if len(p) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if room := c.max - c.size; room > 0 && c.writeErr == nil {
		_, c.writeErr = c.file.Write(p[:min(len(p), room)])
	}
	c.size += len(p)
	c.lines += bytes.Count(p, []byte{'\n'})
	c.last = p[len(p)-1]
	c.tail = append(c.tail, p[max(0, len(p)-chunk):]...)
	if len(c.tail) > chunk {
		c.tail = c.tail[len(c.tail)-chunk:]
	}
}

// end returns the end of the output so far, at most n bytes, from the
// start of a line when it leaves earlier output out; cut reports that it
// does.
func (c *capture) end(n int) (tail string, cut bool) {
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

// describe fills in the command's output in rep. If the output fits in
// maxInline, rep gets all of it, and the file is removed if remove is set.
// Otherwise the file is kept and rep says where it is, with an excerpt.
// For a command still running, remove is false: its output goes on to the
// file.
func (c *capture) describe(path string, maxInline int, rep *shown, remove bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.size <= maxInline {
		data := make([]byte, c.size)
		if _, err := c.file.ReadAt(data, 0); err != nil && err != io.EOF {
			return err
		}
		rep.Output = string(data)
		if !remove {
			return nil
		}
		return os.Remove(path)
	}
	lines := c.lines
	if c.last != '\n' {
		lines++
	}
	head := make([]byte, min(c.size, 2*chunk))
	if _, err := c.file.ReadAt(head, 0); err != nil && err != io.EOF {
		return err
	}
	tail := ""
	if c.size > 2*chunk {
		head, tail = head[:chunk], string(c.tail)
	}
	rep.Saved, rep.Size, rep.Kept, rep.Lines = path, c.size, min(c.size, c.max), lines
	rep.Head, rep.Tail, rep.TailCut = agent.Excerpt(string(head), tail)
	return nil
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9_.-]+`)

// outPath returns the path of a new file in dir, named after the tool
// call.
func outPath(dir, name string) string {
	name = strings.Trim(unsafeName.ReplaceAllString(name, "_"), "._")
	if name == "" {
		name = "output"
	}
	name = name[:min(len(name), 64)]
	path := filepath.Join(dir, name+".txt")
	for i := 2; ; i++ {
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			return path
		}
		path = filepath.Join(dir, fmt.Sprintf("%s-%d.txt", name, i))
	}
}

// resolve makes path absolute, relative to the directory the last command
// ended in. That is how the model's next command would see it.
func resolve(path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	cwd := Workspace
	if b, err := os.ReadFile(stateDir + "/cwd"); err == nil && len(bytes.TrimSpace(b)) > 0 {
		cwd = string(bytes.TrimSpace(b))
	}
	return filepath.Join(cwd, path)
}

func write(path, content string) (string, error) {
	path = resolve(path)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	return path, os.WriteFile(path, []byte(content), 0o644)
}

// forward listens on a loopback port inside the sandbox and passes each
// connection on to a unix socket that the runtime serves outside. The
// sandbox has no network of its own, so this is how it reaches the
// outside.
func forward(f Forward) error {
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", fmt.Sprintf("127.0.0.1:%d", f.Port))
	if err != nil {
		return err
	}
	target := filepath.Join(SocketDir, f.Socket)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = c.Close() }()
				u, err := (&net.Dialer{}).DialContext(context.Background(), "unix", target)
				if err != nil {
					return
				}
				defer func() { _ = u.Close() }()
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
