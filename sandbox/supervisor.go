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
	for _, d := range []string{stateDir, s.OutDir, JobDir} {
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

func (sv *supervisor) send(rep reply) error {
	sv.mu.Lock()
	defer sv.mu.Unlock()
	return sv.enc.Encode(rep)
}

// prelude runs before each command, with the number of the command's state
// files as $1 (R-BOX-05). It starts the command in the workspace, and its
// trap writes the command's final environment to the command's own state
// file, which keepState makes the next command's.
const prelude = `__n=$1; set --; [ -f ` + stateDir + `/env ] && . ` + stateDir + `/env; ` +
	`cd ` + Workspace + `; ` +
	`trap '__s=$?; export -p > ` + stateDir + `/$__n.env; exit $__s' EXIT; ` +
	`set -o pipefail; __c=$(< ` + stateDir + `/$__n.cmd); eval "$__c"` // kept on one line so eval's line numbers match the command's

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
	path := outPath(sv.outDir, req.Name)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_EXCL, 0o644)
	if err != nil {
		dropState(n)
		return reply{}, nil, err // F-BOX-02 E5
	}
	// A pipe given as an *os.File lets Wait return as soon as bash exits,
	// even if a background process still holds it.
	pr, pw, err := os.Pipe()
	if err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		dropState(n)
		return reply{}, nil, err // F-BOX-02 E5
	}
	cmd := exec.CommandContext(context.Background(), "bash", "--noprofile", "--norc", "-c", prelude, "bash", n)
	cmd.Dir = Workspace
	cmd.Stdout, cmd.Stderr = pw, pw
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // F-BOX-03 A2 · R-BOX-11
	err = cmd.Start()
	_ = pw.Close()
	if err != nil {
		_ = pr.Close()
		_ = f.Close()
		_ = os.Remove(path)
		dropState(n)
		return reply{}, nil, err // F-BOX-02 E5
	}
	// F-BOX-02 4.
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
		defer func() { _ = f.Close() }()
		if fin.read != nil {
			_ = os.Remove(path)
			return shown{}, 0, fin.read // F-BOX-02 E5
		}
		code, err := exitCode(fin.wait)
		if err != nil {
			_ = os.Remove(path)
			return shown{}, 0, err // F-BOX-02 E5
		}
		var sh shown
		err = out.describe(path, sv.maxInline, &sh, true)
		return sh, code, err
	}

	if !req.Background { // F-BOX-02 A2 when it is set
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
	rep := reply{Job: job, File: path, Moved: !req.Background}
	if rep.Moved {
		_ = out.describe(path, sv.maxInline, &rep.shown, false) // so far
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

// add takes the next of a command's output: F-BOX-02's step 4.
func (c *capture) add(p []byte) {
	if len(p) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	// A4 · R-BOX-06: past c.max, counted only.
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

// describe fills in the command's output in rep: F-BOX-02's step 6. remove
// is false for a command still running, whose output goes on to the file.
func (c *capture) describe(path string, maxInline int, rep *shown, remove bool) error {
	// 6. · R-BOX-06
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.size <= maxInline {
		data := make([]byte, c.size)
		if _, err := c.file.ReadAt(data, 0); err != nil && err != io.EOF {
			return err
		}
		rep.Output = string(data)
		if remove {
			// A5: the file is only where the output was kept; the
			// result stands without its removal.
			if err := os.Remove(path); err != nil {
				fmt.Fprintln(os.Stderr, "supervisor:", err)
			}
		}
		return nil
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
