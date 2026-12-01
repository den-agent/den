package sandbox

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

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
	for _, d := range []string{stateDir, OutDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	for _, f := range s.Forwards {
		if err := forward(f); err != nil {
			return err
		}
	}
	enc := json.NewEncoder(out)
	if err := enc.Encode(reply{Ready: true}); err != nil {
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
		var err error
		switch req.Op {
		case "run":
			rep, err = run(req, s.MaxInline)
		case "write":
			rep.Path, err = write(req.Path, req.Content)
		case "edit":
			rep.Path, rep.Loose, err = edit(req.Path, req.Edits)
		default:
			err = fmt.Errorf("unknown op %q", req.Op)
		}
		if err != nil {
			rep = reply{Err: err.Error()}
		}
		if err := enc.Encode(rep); err != nil {
			return err
		}
	}
}

// prelude runs before each command. It restores the directory and
// environment the previous command ended with and turns on pipefail. It
// also sets a trap so that however the command exits, its final directory
// and environment are saved for the next one. The command runs through
// eval, so bash reports errors as "bash: line N" using the command's own
// line numbers.
const prelude = `[ -f ` + stateDir + `/env ] && . ` + stateDir + `/env; ` +
	`cd -- "$(cat ` + stateDir + `/cwd 2>/dev/null || echo ` + Workspace + `)" 2>/dev/null || cd ` + Workspace + `; ` +
	`trap '__s=$?; pwd > ` + stateDir + `/cwd; export -p > ` + stateDir + `/env; exit $__s' EXIT; ` +
	`set -o pipefail; __c=$(< ` + stateDir + `/cmd); eval "$__c"` // kept on one line so eval's line numbers match the command's

func run(req request, maxInline int) (reply, error) {
	if err := os.WriteFile(stateDir+"/cmd", []byte(req.Command), 0o600); err != nil {
		return reply{}, err
	}
	path := outPath(req.Name)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_EXCL, 0o644)
	if err != nil {
		return reply{}, err
	}
	defer func() { _ = f.Close() }()
	// The command's stdout and stderr go to one pipe, in order, which is
	// read here. A pipe given as an *os.File lets Wait return as soon as
	// bash exits, even if a background process still holds it.
	pr, pw, err := os.Pipe()
	if err != nil {
		_ = os.Remove(path)
		return reply{}, err
	}
	cmd := exec.CommandContext(context.Background(), "bash", "--noprofile", "--norc", "-c", prelude)
	cmd.Dir = Workspace
	cmd.Stdout, cmd.Stderr = pw, pw
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // own process group, so a timeout also kills its children
	err = cmd.Start()
	_ = pw.Close()
	if err != nil {
		_ = pr.Close()
		_ = os.Remove(path)
		return reply{}, err
	}
	var timedOut atomic.Bool
	timer := time.AfterFunc(time.Duration(req.Timeout)*time.Millisecond, func() {
		timedOut.Store(true)
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	})
	exited := make(chan error, 1)
	go func() {
		werr := cmd.Wait()
		timer.Stop()
		// Once bash is gone, what it wrote is in the pipe, at most the
		// pipe's capacity. Reading stops after that, or 200ms later.
		_ = pr.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
		exited <- werr
	}()
	out := capture{file: f, max: maxSaved}
	readErr := out.read(pr, exited)
	err = <-exited
	if readErr != nil {
		_ = pr.Close()
		_ = os.Remove(path)
		return reply{}, readErr
	}
	// A background process may go on writing: what it writes is dropped,
	// as the harness section says, until it exits or the sandbox closes.
	go func() {
		_ = pr.SetReadDeadline(time.Time{})
		_, _ = io.Copy(io.Discard, pr)
		_ = pr.Close()
	}()

	rep := reply{TimedOut: timedOut.Load()}
	var exitErr *exec.ExitError
	switch {
	case errors.As(err, &exitErr):
		rep.Exit = exitErr.ExitCode()
	case err != nil:
		return reply{}, err
	default:
	}
	// describe fills in rep, so it runs before rep is returned.
	err = out.describe(path, maxInline, &rep)
	return rep, err
}

// maxSaved is the most of a command's output its file keeps. The rest is
// counted, and its end shown, but not stored.
const maxSaved = 64 << 20

// pipeCapacity is what a pipe holds unread: Linux's default.
const pipeCapacity = 64 << 10

const chunk = 8 << 10 // the most of each end of a long output that is shown

// capture is a command's output as it is read: the first max bytes go to
// file; all of it is counted; its last chunk is kept.
type capture struct {
	file     *os.File
	max      int
	size     int
	lines    int
	last     byte
	tail     []byte
	writeErr error
}

// read copies r until it ends, or, once bash has exited, until what bash
// wrote is read: at most pipeCapacity more bytes, or until the deadline
// that exiting set.
func (c *capture) read(r *os.File, exited <-chan error) error {
	buf := make([]byte, 32<<10)
	left := -1 // once bash has exited, how much more to read
	for {
		if left < 0 && len(exited) > 0 {
			left = pipeCapacity
		}
		if left == 0 {
			return c.writeErr
		}
		p := buf
		if left > 0 {
			p = buf[:min(len(buf), left)]
		}
		n, err := r.Read(p)
		c.add(p[:n])
		if left > 0 {
			left -= n
		}
		if err == io.EOF || errors.Is(err, os.ErrDeadlineExceeded) {
			return c.writeErr
		}
		if err != nil {
			return err
		}
	}
}

func (c *capture) add(p []byte) {
	if len(p) == 0 {
		return
	}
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

// describe fills in the command's output in rep. If the output fits in
// maxInline, rep gets all of it and the file is removed. Otherwise the file
// is kept and rep says where it is, with an excerpt.
func (c *capture) describe(path string, maxInline int, rep *reply) error {
	if c.size <= maxInline {
		data := make([]byte, c.size)
		if _, err := c.file.ReadAt(data, 0); err != nil && err != io.EOF {
			return err
		}
		rep.Output = string(data)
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
	rep.Head, rep.Tail = agent.Excerpt(string(head), tail)
	return nil
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9_.-]+`)

// outPath returns the path of a new file in OutDir, named after the tool
// call.
func outPath(name string) string {
	name = strings.Trim(unsafeName.ReplaceAllString(name, "_"), "._")
	if name == "" {
		name = "output"
	}
	name = name[:min(len(name), 64)]
	path := filepath.Join(OutDir, name+".txt")
	for i := 2; ; i++ {
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			return path
		}
		path = filepath.Join(OutDir, fmt.Sprintf("%s-%d.txt", name, i))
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
