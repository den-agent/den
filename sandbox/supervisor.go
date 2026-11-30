package sandbox

import (
	"bufio"
	"bytes"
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

	"github.com/den-agent/harness"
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
		os.Exit(2)
	}
	if err := supervise(s, os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "supervisor:", err)
		os.Exit(1)
	}
	os.Exit(0)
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
			rep.Path, err = edit(req.Path, req.Old, req.New)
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
	// The command's stdout and stderr go straight to one file, in order.
	// With a pipe, Wait would also wait for any background process the
	// command starts. With a file, Wait returns as soon as bash exits.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND|os.O_EXCL, 0o644)
	if err != nil {
		return reply{}, err
	}
	cmd := exec.Command("bash", "--noprofile", "--norc", "-c", prelude)
	cmd.Dir = Workspace
	cmd.Stdout, cmd.Stderr = f, f
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // own process group, so a timeout also kills its children
	if err := cmd.Start(); err != nil {
		f.Close()
		os.Remove(path)
		return reply{}, err
	}
	var timedOut atomic.Bool
	timer := time.AfterFunc(time.Duration(req.Timeout)*time.Millisecond, func() {
		timedOut.Store(true)
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	})
	err = cmd.Wait()
	timer.Stop()
	f.Close()

	rep := reply{TimedOut: timedOut.Load()}
	var exitErr *exec.ExitError
	switch {
	case errors.As(err, &exitErr):
		rep.Exit = exitErr.ExitCode()
	case err != nil:
		return reply{}, err
	}
	return rep, describe(path, maxInline, &rep)
}

// describe fills in the command's output in rep. If the output fits in
// maxInline, rep gets all of it and the file is removed. Otherwise the file
// is kept and rep says where it is, with an excerpt.
func describe(path string, maxInline int, rep *reply) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	size := int(info.Size())
	if size <= maxInline {
		data, err := io.ReadAll(f)
		if err != nil {
			return err
		}
		rep.Output = string(data)
		return os.Remove(path)
	}
	const chunk = 8 << 10
	lines := 0
	buf := make([]byte, 64<<10)
	var start, end []byte
	for {
		n, err := f.Read(buf)
		lines += bytes.Count(buf[:n], []byte{'\n'})
		if len(start) < chunk {
			start = append(start, buf[:min(n, chunk-len(start))]...)
		}
		end = append(end, buf[:n]...)
		if len(end) > chunk {
			end = end[len(end)-chunk:]
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	if size > 0 && !bytes.HasSuffix(end, []byte{'\n'}) {
		lines++
	}
	tailFrom := ""
	if size > 2*chunk {
		tailFrom = string(end)
	} else {
		start, _ = os.ReadFile(path)
	}
	rep.Saved, rep.Size, rep.Lines = path, size, lines
	rep.Head, rep.Tail = agent.Excerpt(string(start), tailFrom)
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

func edit(path, old, new string) (string, error) {
	path = resolve(path)
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	switch n := strings.Count(string(data), old); {
	case old == "":
		return "", errors.New(msgEmptyOld)
	case n == 0:
		return "", errors.New(msgOldNotFound(path))
	case n > 1:
		return "", errors.New(msgOldNotUnique(path, n))
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	return path, os.WriteFile(path, []byte(strings.Replace(string(data), old, new, 1)), info.Mode().Perm())
}

// forward listens on a loopback port inside the sandbox and passes each
// connection on to a unix socket that the runtime serves outside. The
// sandbox has no network of its own, so this is how it reaches the
// outside.
func forward(f Forward) error {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", f.Port))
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
				defer c.Close()
				u, err := net.Dial("unix", target)
				if err != nil {
					return
				}
				defer u.Close()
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
		io.Copy(dst, src)
		if cw, ok := dst.(interface{ CloseWrite() error }); ok {
			cw.CloseWrite()
		}
		done <- struct{}{}
	}
	go cp(a, b)
	go cp(b, a)
	<-done
	<-done
}
