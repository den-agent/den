package sandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/den-agent/den/agent"
)

func TestMain(m *testing.M) {
	MaybeSupervise()
	os.Exit(m.Run())
}

// testInline is the output the tests see whole: a sandbox has no default
// for it.
const testInline = 16 << 10

func startSandbox(t *testing.T, cfg Config) (s *Sandbox, tools map[string]agent.Tool) {
	t.Helper()
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	if cfg.Workspace == "" {
		cfg.Workspace = t.TempDir()
	}
	if cfg.MaxInline == 0 {
		cfg.MaxInline = testInline
	}
	s, err := Start(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	tools = map[string]agent.Tool{}
	for _, tool := range s.Tools() {
		tools[tool.Name] = tool
	}
	return s, tools
}

func call(t *testing.T, tool agent.Tool, input any) (string, error) {
	t.Helper()
	data, _ := json.Marshal(input)
	return tool.Run(context.Background(), string(data))
}

func bash(t *testing.T, tools map[string]agent.Tool, command string) string {
	t.Helper()
	out, err := call(t, tools["bash"], map[string]any{"command": command})
	if err != nil {
		t.Fatalf("%s: %v", command, err)
	}
	return out
}

// F-BOX-01. F-BOX-02 3, 5, 7.
func TestBash(t *testing.T) {
	ws := t.TempDir()
	_, tools := startSandbox(t, Config{Workspace: ws})
	for _, c := range []struct{ cmd, want string }{
		{"echo hi", "hi\n[exit code 0]"},
		{"true", "[exit code 0]"},
		{"echo out; echo err >&2; exit 3", "out\nerr\n[exit code 3]"},
		// pipefail is on, and stderr does not go into the pipe
		{"ls /nope | sort", "ls: cannot access '/nope': No such file or directory\n[exit code 2]"},
		// a reader that stopped early is no failure; any other stage's is
		{"seq 1 100000 | head -1", "1\n[exit code 0]"},
		{"seq 1 100000 | false | head -1", "[exit code 1]"},
		{"nope_cmd", "bash: line 1: nope_cmd: command not found\n[exit code 127]"},
		// exported variables carry over; plain variables and the directory do not
		{"mkdir -p a/b && cd a/b && export X=1 && Y=2", "[exit code 0]"},
		{`pwd; echo "$X-$Y"`, "/workspace\n1-\n[exit code 0]"},
		// the sandbox has no network, no host home, and a read-only system
		{"curl -sS -m 2 http://1.1.1.1 >/dev/null 2>&1 || echo no network", "no network\n[exit code 0]"},
		{"ls " + os.Getenv("HOME") + " 2>&1 | head -1", "ls: cannot access '" + os.Getenv("HOME") + "': No such file or directory\n[exit code 2]"},
		{"touch /usr/x 2>&1; true", "touch: cannot touch '/usr/x': Read-only file system\n[exit code 0]"},
		{"env | grep -c -i -E 'token|key|secret' ; true", "0\n[exit code 0]"},
		{"echo $HOME; whoami >/dev/null && echo ok", "/workspace/.home\nok\n[exit code 0]"},
	} {
		if got := bash(t, tools, c.cmd); got != c.want {
			t.Errorf("%s:\n got  %q\n want %q", c.cmd, got, c.want)
		}
	}
	if _, err := os.Stat(filepath.Join(ws, "a", "b")); err != nil {
		t.Errorf("workspace not on the host: %v", err)
	}
}

type ctxKey struct{}

// F-BOX-02 6.
func TestLongOutputIsSaved(t *testing.T) {
	ws := t.TempDir()
	_, tools := startSandbox(t, Config{Workspace: ws})
	out, _ := tools["bash"].Run(context.WithValue(context.Background(), ctxKey{}, 0), `{"command":"seq 1 5000; echo boom >&2; exit 1"}`)
	if !strings.HasPrefix(out, "[output is 24KB, 5001 lines: saved to /workspace/.agent/out/output.txt]\n1\n2\n") ||
		!strings.HasSuffix(out, "\n4999\n5000\nboom\n[exit code 1]") || !strings.Contains(out, "\n20\n[lines 21 to 4981 of the output (24KB) are not shown here; the whole output is in /workspace/.agent/out/output.txt]\n4982\n") {
		t.Fatalf("got:\n%s", out)
	}
	data, err := os.ReadFile(filepath.Join(ws, ".agent", "out", "output.txt"))
	if err != nil || len(data) != 23898 {
		t.Fatalf("saved file: %d bytes, %v", len(data), err)
	}
	// The next long output gets its own file, and a short output leaves no
	// file behind.
	bash(t, tools, "seq 1 5000")
	bash(t, tools, "echo short")
	if names, _ := filepath.Glob(filepath.Join(ws, ".agent", "out", "*")); len(names) != 2 {
		t.Fatalf("out files: %v", names)
	}
}

// Short output never touches the output's directory, and a directory the
// model removed is made again when a long output needs it.
// F-BOX-02 6, A7.
func TestOutputDirGone(t *testing.T) {
	ws := t.TempDir()
	_, tools := startSandbox(t, Config{Workspace: ws})
	if got := bash(t, tools, "ls -A /workspace; echo done"); got != "done\n[exit code 0]" {
		t.Fatalf("short output made a file: %q", got)
	}
	bash(t, tools, "seq 1 5000")
	bash(t, tools, "rm -rf /workspace/.agent")
	if got := bash(t, tools, "echo short"); got != "short\n[exit code 0]" {
		t.Fatalf("after rm: %q", got)
	}
	if got := bash(t, tools, "seq 1 5000"); !strings.HasPrefix(got, "[output is 24KB, 5000 lines: saved to /workspace/.agent/out/output.txt]\n1\n") {
		t.Fatalf("long output after rm: %q", got)
	}
}

// When the output's directory cannot be written, commands still run: a
// short output comes back whole, a long one with its start and end and
// why it was not saved, and a job says it has no file.
// F-BOX-02 A6.
func TestOutputUnsaved(t *testing.T) {
	ws := t.TempDir()
	s, tools := startSandbox(t, Config{Workspace: ws})
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(ws, ".agent", "out"), 0o755) })
	if got := bash(t, tools, "mkdir -p .agent/out && chmod a-w .agent/out; echo done"); got != "done\n[exit code 0]" {
		t.Fatalf("got %q", got)
	}
	if got := bash(t, tools, "echo short"); got != "short\n[exit code 0]" {
		t.Fatalf("short: %q", got)
	}
	out := bash(t, tools, "seq 1 5000")
	if !strings.HasPrefix(out, "[output is 24KB, 5000 lines; it could not be saved: open /workspace/.agent/out/output.txt: permission denied]\n1\n2\n") ||
		!strings.Contains(out, "\n[lines 21 to 4980 of the output (24KB) are not shown here; the output was not saved]\n4981\n") ||
		!strings.HasSuffix(out, "\n5000\n[exit code 0]") {
		t.Fatalf("long:\n%s", out)
	}
	out, _ = call(t, tools["bash"], map[string]any{"command": "seq 1 3", "run_in_background": true})
	if !strings.HasPrefix(out, "[started in the background as job 1. Its output could not be saved: open /workspace/.agent/out/output.txt: permission denied. ") {
		t.Fatalf("job: %q", out)
	}
	if got := waitEnded(t, s, 1); len(got) != 1 || got[0] != "[background job 1 ended: seq 1 3]\n1\n2\n3\n[exit code 0]" {
		t.Fatalf("ended: %q", got)
	}
}

// A background process that writes to the command's output keeps
// writing after the command ends; the result has only what was there when
// it ended, and comes back at once.
// F-BOX-02 A3.
func TestBackgroundWriter(t *testing.T) {
	_, tools := startSandbox(t, Config{})
	start := time.Now()
	got := bash(t, tools, "yes & sleep 0.3; echo hi")
	if took := time.Since(start); took > 2*time.Second || !strings.HasSuffix(got, "[exit code 0]") {
		t.Fatalf("took %s: %.200q", took, got)
	}
	if strings.Contains(got, "[output is") {
		if lines := strings.Count(got, "\n"); lines > 100 {
			t.Fatalf("%d lines inline", lines)
		}
	}
}

// A command that prints more than maxSaved fills its file only up to
// maxSaved, and is still counted to the end.
// F-BOX-02 A4.
func TestOutputCap(t *testing.T) {
	ws := t.TempDir()
	_, tools := startSandbox(t, Config{Workspace: ws})
	out := bash(t, tools, "yes | head -c 70000000 || true")
	if !strings.Contains(out, "[output is 68360KB, 35000000 lines: its first 65536KB saved to /workspace/.agent/out/") || !strings.HasSuffix(out, "[exit code 0]") {
		t.Fatalf("got %.300q", out)
	}
	names, _ := filepath.Glob(filepath.Join(ws, ".agent", "out", "*"))
	if info, err := os.Stat(names[0]); err != nil || info.Size() != maxSaved {
		t.Fatalf("saved file: %v %v", info, err)
	}
}

// waitEnded waits for the notices of n jobs that end.
func waitEnded(t *testing.T, s *Sandbox, n int) []string {
	t.Helper()
	var got []string
	timeout := time.After(10 * time.Second)
	for len(got) < n {
		select {
		case <-s.Changed():
			got = append(got, s.Ended()...)
		case <-timeout:
			t.Fatalf("%d of %d jobs ended: %q", len(got), n, got)
		}
	}
	return got
}

// F-BOX-02 A1, A2. F-BOX-03 1, 2, 3, 4, 5, 6, A1, A2, A3, A4.
func TestJobs(t *testing.T) {
	s, tools := startSandbox(t, Config{})
	// A process started with & keeps running between commands.
	got := bash(t, tools, "python3 -m http.server 8765 >/tmp/srv.log 2>&1 &\nsleep 0.5; echo started")
	if got != "started\n[exit code 0]" {
		t.Fatalf("start: %q", got)
	}
	if got := bash(t, tools, "curl -s -o /dev/null -w '%{http_code}' http://127.0.0.1:8765/"); got != "200\n[exit code 0]" {
		t.Fatalf("server: %q", got)
	}

	// A command that outlasts its timeout goes on as a job, which the turn
	// waits for. Its output so far comes back at once.
	start := time.Now()
	out, _ := call(t, tools["bash"], map[string]any{"command": "cd /tmp; echo before; sleep 2; echo after; exit 3", "timeout": 1})
	if !strings.HasPrefix(out, "before\n[still running after 1s, so it went on in the background as job 1. Its output goes on to /workspace/.agent/out/output.txt. "+
		"You are told when it ends, even after you answer, so do not wait for it or check whether it is still running. To stop it: kill -- -$(cat /run/agent/jobs/1.pid)]") || time.Since(start) > 5*time.Second {
		t.Fatalf("moved: %q after %s", out, time.Since(start))
	}
	if !s.Waiting() {
		t.Fatal("not waiting for a moved command")
	}
	if got := s.Running(t.Context()); len(got) != 1 || got[0] != "[background job 1 is still running: cd /tmp; echo before; sleep 2; echo after; exit 3]\nbefore" {
		t.Fatalf("running: %q", got)
	}
	// The sandbox serves other commands meanwhile; the job's cd does not
	// carry over.
	if got := bash(t, tools, "pwd"); got != "/workspace\n[exit code 0]" {
		t.Fatalf("while the job runs: %q", got)
	}
	if got := waitEnded(t, s, 1); len(got) != 1 || got[0] != "[background job 1 ended: cd /tmp; echo before; sleep 2; echo after; exit 3]\nbefore\nafter\n[exit code 3]" {
		t.Fatalf("ended: %q", got)
	}
	if s.Waiting() {
		t.Fatal("still waiting after the job ended")
	}
	if got := bash(t, tools, "pwd"); got != "/workspace\n[exit code 0]" {
		t.Fatalf("after the job: %q", got)
	}

	// A command started in the background returns at once, and is not
	// waited for. Stopping it ends it with the signal's exit code.
	out, _ = call(t, tools["bash"], map[string]any{"command": "python3 -m http.server 8766\n# the second server", "run_in_background": true})
	if out != "[started in the background as job 2. Its output goes to /workspace/.agent/out/output.txt. You are told if it ends during this turn; the end of the turn kills it. To stop it: kill -- -$(cat /run/agent/jobs/2.pid)]" {
		t.Fatalf("started: %q", out)
	}
	if s.Waiting() {
		t.Fatal("waiting for a command started in the background")
	}
	if got := bash(t, tools, "sleep 0.5; curl -s -o /dev/null -w '%{http_code}' http://127.0.0.1:8766/"); got != "200\n[exit code 0]" {
		t.Fatalf("second server: %q", got)
	}
	if got := s.Paused(); len(got) != 1 || got[0] != "[background job 2 was killed before it ended, because the turn was paused: python3 -m http.server 8766 …]" {
		t.Fatalf("paused: %q", got)
	}
	bash(t, tools, "kill -- -$(cat /run/agent/jobs/2.pid)")
	if got := waitEnded(t, s, 1); len(got) != 1 || !strings.HasPrefix(got[0], "[background job 2 ended: python3 -m http.server 8766 …]\n") || !strings.HasSuffix(got[0], "\n[exit code 143]") {
		t.Fatalf("stopped: %q", got)
	}
	if got := s.Paused(); len(got) != 0 {
		t.Fatalf("paused after every job ended: %q", got)
	}
	if got := bash(t, tools, "ls /run/agent/jobs | wc -l"); got != "0\n[exit code 0]" {
		t.Fatalf("pid files left: %q", got)
	}
}

// TestPythonUnbuffered checks that Python's output reaches the pipe as it
// is printed: in order with stderr, and in a job's output so far.
// F-BOX-01 3. F-BOX-02 A1.
func TestPythonUnbuffered(t *testing.T) {
	_, tools := startSandbox(t, Config{})
	if got := bash(t, tools, `python3 -c 'import sys; print("out"); sys.stderr.write("err\n")'`); got != "out\nerr\n[exit code 0]" {
		t.Fatalf("order: %q", got)
	}
	out, _ := call(t, tools["bash"], map[string]any{"command": `python3 -c 'import time; print("before"); time.sleep(2)'`, "timeout": 1})
	if !strings.HasPrefix(out, "before\n[still running after 1s") {
		t.Fatalf("output so far: %q", out)
	}
}

// TestCaptureEnd checks the end of a long output: whole lines, at most n
// bytes, and cut set when it leaves output out.
// F-BOX-03 A1.
func TestCaptureEnd(t *testing.T) {
	c := &capture{}
	if tail, cut := c.end(10); tail != "" || cut {
		t.Fatalf("empty: %q %v", tail, cut)
	}
	c.size, c.tail = 8, []byte("a\nb\nccc\n")
	if tail, cut := c.end(10); tail != "a\nb\nccc\n" || cut {
		t.Fatalf("whole: %q %v", tail, cut)
	}
	if tail, cut := c.end(6); tail != "ccc\n" || !cut {
		t.Fatalf("cut: %q %v", tail, cut)
	}
	c.size = 100 // the tail kept in memory is only the end
	if _, cut := c.end(10); !cut {
		t.Fatal("cut not set for output before the kept tail")
	}
}

// TestCaptureLateRead checks that what a command wrote before it ended is
// all read however late the reader gets to it, and that a process still
// holding the pipe does not keep the read going.
// F-BOX-02 4, A3.
func TestCaptureLateRead(t *testing.T) {
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer pr.Close()
	defer pw.Close() // still open during the read, as a background process keeps it
	data := bytes.Repeat([]byte("y\n"), 20000)
	if _, err := pw.Write(data); err != nil {
		t.Fatal(err)
	}
	// bash has exited, as the waiter marks it; the reader comes later.
	gone := make(chan struct{})
	_ = pr.SetReadDeadline(time.Now())
	close(gone)
	time.Sleep(300 * time.Millisecond)
	c := &capture{}
	done := make(chan error, 1)
	go func() { done <- c.read(pr, gone) }()
	select {
	case err := <-done:
		if err != nil || c.size != len(data) || c.lines != 20000 {
			t.Fatalf("read %d bytes, %d lines: %v", c.size, c.lines, err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the read waits for a pipe still held open")
	}
}

// TestTimeoutSchema checks that the timeout field's description gives
// the timeouts the code uses.
// F-BOX-02 1.
func TestTimeoutSchema(t *testing.T) {
	f, _ := reflect.TypeFor[bashInput]().FieldByName("Timeout")
	want := fmt.Sprintf("default %d, at most %d", int(DefaultTimeout.Seconds()), int(MaxTimeout.Seconds()))
	if !strings.Contains(f.Tag.Get("jsonschema"), want) {
		t.Fatalf("timeout's description %q does not say %q", f.Tag.Get("jsonschema"), want)
	}
}

// F-BOX-04, F-BOX-04 E1. F-BOX-05, F-BOX-05 E1, E2, E4, E5, E6.
func TestWriteEdit(t *testing.T) {
	ws := t.TempDir()
	_, tools := startSandbox(t, Config{Workspace: ws})
	bash(t, tools, "mkdir -p src && cd src")
	// A relative path is from /workspace, whatever directory bash is in
	// (R-BOX-12).
	if out, err := call(t, tools["write"], map[string]any{"path": "src/main.go", "content": "package main\n\nfunc main() {}\n"}); err != nil || out != "wrote 29 bytes to /workspace/src/main.go" {
		t.Fatalf("write: %q %v", out, err)
	}
	if out, err := call(t, tools["edit"], map[string]any{"path": "/workspace/src/main.go", "edits": []any{map[string]any{"old_text": "func main() {}", "new_text": "func main() { println(1) }"}}}); err != nil || out != "edited /workspace/src/main.go" {
		t.Fatalf("edit: %q %v", out, err)
	}
	if data, _ := os.ReadFile(filepath.Join(ws, "src", "main.go")); !strings.Contains(string(data), "println(1)") {
		t.Fatalf("file: %s", data)
	}
	// Each old_text matches the file as it was, so the first edit's new
	// text does not change what the second one finds.
	two := []any{
		map[string]any{"old_text": "package main", "new_text": "package app"},
		map[string]any{"old_text": "println(1)", "new_text": "println(\"package main\")"},
	}
	if out, err := call(t, tools["edit"], map[string]any{"path": "src/main.go", "edits": two}); err != nil || out != "made 2 edits to /workspace/src/main.go" {
		t.Fatalf("edits: %q %v", out, err)
	}
	if data, _ := os.ReadFile(filepath.Join(ws, "src", "main.go")); string(data) != "package app\n\nfunc main() { println(\"package main\") }\n" {
		t.Fatalf("file: %q", data)
	}
	one := func(old, repl string) []any { return []any{map[string]any{"old_text": old, "new_text": repl}} }
	for _, c := range []struct {
		tool  string
		input map[string]any
		want  string
	}{
		{"edit", map[string]any{"path": "src/main.go", "edits": one("nope", "x")}, "old_text not found in /workspace/src/main.go"},
		{"edit", map[string]any{"path": "src/main.go", "edits": one("main", "x")}, "old_text occurs 2 times in /workspace/src/main.go"},
		{"edit", map[string]any{"path": "src/gone.go", "edits": one("a", "b")}, "open /workspace/src/gone.go: no such file or directory"},
		{"edit", map[string]any{"path": "src/main.go", "edits": []any{}}, "give old_text and new_text, or edits"},
		{"edit", map[string]any{"path": "src/main.go", "old_text": "app"}, "old_text and new_text go together: give both"},
		{"edit", map[string]any{"path": "src/main.go", "old_text": "app", "new_text": "x", "edits": one("a", "b")}, "give either old_text and new_text, or edits, not both"},
		{"edit", map[string]any{"path": "src/main.go", "edits": append(one("app", "x"), one("nope", "y")...)}, "edit 2 of 2: old_text not found in /workspace/src/main.go. No edit was made."},
		{"edit", map[string]any{"path": "src/main.go", "edits": append(one("package app", "x"), one("app\n", "y")...)}, "edits 1 and 2 change overlapping text. No edit was made."},
		{"write", map[string]any{"path": "/usr/x", "content": ""}, "open /usr/x: read-only file system"},
	} {
		if _, err := call(t, tools[c.tool], c.input); err == nil || err.Error() != c.want {
			t.Errorf("%s %v: %v", c.tool, c.input, err)
		}
	}
	if data, _ := os.ReadFile(filepath.Join(ws, "src", "main.go")); !strings.HasPrefix(string(data), "package app\n") {
		t.Fatalf("a failed edit changed the file: %q", data)
	}
}

// F-BOX-08.
func TestForwardAndSocket(t *testing.T) {
	sockets := t.TempDir()
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", filepath.Join(sockets, "mirror.sock"))
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("mirror " + r.URL.Path)) })}
	go srv.Serve(ln)
	defer srv.Close()

	_, tools := startSandbox(t, Config{Sockets: sockets, Forwards: []Forward{{Port: 4873, Socket: "mirror.sock"}}, Env: map[string]string{"npm_config_registry": "http://127.0.0.1:4873/"}})
	if got := bash(t, tools, `curl -s "${npm_config_registry}left-pad"`); got != "mirror /left-pad\n[exit code 0]" {
		t.Fatalf("forward: %q", got)
	}
	if got := bash(t, tools, "curl -s --unix-socket /run/agent/sock/mirror.sock http://x/direct"); got != "mirror /direct\n[exit code 0]" {
		t.Fatalf("socket: %q", got)
	}
}

// F-BOX-07. F-BOX-02 E4.
func TestCloseKillsEverything(t *testing.T) {
	s, tools := startSandbox(t, Config{})
	bash(t, tools, "sleep 300 >/dev/null 2>&1 &")
	pid := s.cmd.Process.Pid
	s.Close()
	if err := exec.CommandContext(context.Background(), "pgrep", "-f", "sleep 300").Run(); err == nil {
		t.Fatal("a sleep 300 outlived the sandbox")
	}
	if _, err := call(t, tools["bash"], map[string]any{"command": "true"}); err == nil {
		t.Fatalf("command after close (pid %d) worked", pid)
	}
}

// F-BOX-02 E3.
func TestCancel(t *testing.T) {
	_, tools := startSandbox(t, Config{})
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	out, err := tools["bash"].Run(ctx, `{"command":"sleep 30"}`)
	if err != nil || out != msgCancelled {
		t.Fatalf("%q %v", out, err)
	}
}

// TestCgroup needs a cgroup v2 directory this process can write to, for
// example by running it under
//
//	systemd-run --user --scope -p Delegate=yes env SANDBOX_TEST_CGROUP=1 go test -run Cgroup
//
// F-BOX-09. F-BOX-01 A2. F-BOX-07 4.
func TestCgroup(t *testing.T) {
	if os.Getenv("SANDBOX_TEST_CGROUP") == "" {
		t.Skip("set SANDBOX_TEST_CGROUP=1 inside a delegated cgroup")
	}
	self, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		t.Fatal(err)
	}
	dir := "/sys/fs/cgroup" + strings.TrimSpace(strings.TrimPrefix(string(self), "0::"))
	if err := PrepareCgroup(dir); err != nil {
		t.Fatal(err)
	}
	s, tools := startSandbox(t, Config{Cgroup: dir, Limits: Limits{Memory: 64 << 20, PIDs: 64}})
	if got := bash(t, tools, `python3 -c 'b = b"x" * (200 << 20); print("allocated")'`); strings.HasPrefix(got, "allocated") || !strings.Contains(got, "Killed") {
		t.Errorf("memory limit: %q", got)
	}
	if got := bash(t, tools, `for i in $(seq 100); do sleep 5 & done 2>&1 | tail -1; wait`); !strings.Contains(got, "fork") && !strings.Contains(got, "Resource temporarily unavailable") {
		t.Errorf("pids limit: %q", got)
	}
	cg := s.cgroup
	s.Close()
	if _, err := os.Stat(cg); err == nil {
		t.Errorf("cgroup %s left behind", cg)
	}
}

// /tmp and /dev/shm are on the runtime's disk, so a file filling them does
// not take the runtime's memory, and go when the sandbox closes, a
// directory a command made read-only included. /run is memory, with a
// size, and /dev takes no files. R-BOX-20.
func TestTmpOnDisk(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TMPDIR", root)
	s, tools := startSandbox(t, Config{})
	want := fmt.Sprintf("%d\n[exit code 0]", runSize)
	if got := bash(t, tools, `echo $(df -B1 --output=size /run | tail -1)`); got != want {
		t.Errorf("/run size %q, want %q", got, want)
	}
	if got := bash(t, tools, `echo a > /tmp/a && echo b > /dev/shm/b && mkdir /tmp/ro && touch /tmp/ro/f && chmod 500 /tmp/ro && echo ok`); got != "ok\n[exit code 0]" {
		t.Fatalf("write: %q", got)
	}
	scratch, _ := filepath.Glob(filepath.Join(root, "sandbox-*"))
	if len(scratch) != 1 {
		t.Fatalf("scratch directories %v", scratch)
	}
	for _, f := range []string{"tmp/a", "shm/b"} {
		if _, err := os.Stat(filepath.Join(scratch[0], f)); err != nil {
			t.Error(err)
		}
	}
	if got := bash(t, tools, `touch /dev/x 2>/dev/null || echo refused; echo y > /dev/null && echo null`); got != "refused\nnull\n[exit code 0]" {
		t.Errorf("/dev: %q", got)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(root); len(entries) > 0 {
		t.Errorf("left on the disk: %v", entries)
	}
}

// No process in the sandbox can make a user namespace of its own. R-BOX-01.
func TestNoUserNamespace(t *testing.T) {
	_, tools := startSandbox(t, Config{})
	got := bash(t, tools, `unshare -Ur true 2>&1; echo $?`)
	if got != "unshare: unshare failed: No space left on device\n1\n[exit code 0]" {
		t.Errorf("got %q, want unshare refused", got)
	}
}

// A command comes after the system's on PATH, and its program receives the
// command name as argv[0].
// F-BOX-01 2, 3.
func TestCommands(t *testing.T) {
	_, tools := startSandbox(t, Config{Commands: map[string]string{"hello": "/usr/bin/bash", "ls": "/usr/bin/false"}})
	out := bash(t, tools, `hello -c 'echo "$0 says hi"'; ls -d /workspace`)
	if out != "hello says hi\n/workspace\n[exit code 0]" {
		t.Fatalf("got %q", out)
	}
}

// Path's directories come after the system's and Commands', so neither
// is shadowed by them, and one made after the sandbox started is looked
// in once it is there.
// F-BOX-01 3, E3.
func TestPath(t *testing.T) {
	_, tools := startSandbox(t, Config{Commands: map[string]string{"hello": "/usr/bin/true"}, Path: []string{"/workspace/later", "/workspace/bin"}})
	out := bash(t, tools, `mkdir -p bin later && printf '#!/bin/sh\necho mine\n' > bin/hello && cp bin/hello bin/ls && cp bin/hello later/fresh && chmod +x bin/* later/*; hello; ls -d /workspace; fresh; echo "$PATH" | tr : '\n' | tail -3`)
	if out != "/workspace\nmine\n/run/agent/bin\n/workspace/later\n/workspace/bin\n[exit code 0]" {
		t.Fatalf("got %q", out)
	}
	if _, err := Start(Config{Workspace: t.TempDir(), MaxInline: testInline, Path: []string{"relative/bin"}}); err == nil {
		t.Error("a relative path was taken")
	}
}

// Start refuses a mount or a command it cannot lay out, or no MaxInline,
// and fails when bwrap does not start or the supervisor never says it is
// ready. F-BOX-01 E2, E4, E5, E6.
func TestStartRefuses(t *testing.T) {
	for name, cfg := range map[string]Config{
		"no max inline":  {MaxInline: -1},
		"relative mount": {Mounts: []Mount{{Host: t.TempDir(), Path: "skills"}}},
		"root mount":     {Mounts: []Mount{{Host: t.TempDir(), Path: "/"}}},
		"command name":   {Commands: map[string]string{"a/b": "/usr/bin/true"}},
		"no bwrap":       {Bwrap: filepath.Join(t.TempDir(), "bwrap")},
		"never ready":    {Bwrap: "/usr/bin/true"},
	} {
		cfg.Workspace = t.TempDir()
		if cfg.MaxInline == 0 {
			cfg.MaxInline = testInline
		}
		if s, err := Start(cfg); err == nil {
			s.Close()
			t.Errorf("%s: started", name)
		}
	}
}

// A tool call fails with the sandbox's error when it did not start, and
// one made after its turn ended runs nothing and says why.
// F-BOX-02 E1, E2.
func TestToolErrors(t *testing.T) {
	failed := map[string]agent.Tool{}
	for _, tool := range ToolsOf(func(context.Context) (*Sandbox, error) { return nil, errors.New("sandbox: did not start") }) {
		failed[tool.Name] = tool
	}
	if _, err := call(t, failed["bash"], map[string]any{"command": "true"}); err == nil || err.Error() != "sandbox: did not start" {
		t.Errorf("a sandbox that did not start: %v", err)
	}
	tools := map[string]agent.Tool{}
	for _, tool := range ToolsOf(func(context.Context) (*Sandbox, error) { return &Sandbox{}, nil }) {
		tools[tool.Name] = tool
	}
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	stopped, stop := context.WithCancelCause(context.Background())
	stop(agent.ErrStopped)
	for ctx, want := range map[context.Context]string{ended: msgCancelled, stopped: msgStopped} {
		if out, err := tools["bash"].Run(ctx, `{"command":"true"}`); err != nil || out != want {
			t.Errorf("after the turn: %q %v, want %q", out, err, want)
		}
	}
}

// A command the supervisor cannot set up fails with the reason, and the
// sandbox goes on serving.
// F-BOX-02 E5.
func TestCommandSetupFails(t *testing.T) {
	_, tools := startSandbox(t, Config{})
	bash(t, tools, "chmod a-w "+stateDir)
	if _, err := call(t, tools["bash"], map[string]any{"command": "echo hi"}); err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("no state file: %v", err)
	}
	if _, err := call(t, tools["write"], map[string]any{"path": "a.txt", "content": "a"}); err != nil {
		t.Fatalf("after: %v", err)
	}
}

// Closing the sandbox kills a job that still runs: no notice comes, and
// the turn waits for nothing.
// F-BOX-03 E1. F-BOX-07.
func TestCloseKillsJobs(t *testing.T) {
	s, tools := startSandbox(t, Config{})
	if out, _ := call(t, tools["bash"], map[string]any{"command": "sleep 30", "timeout": 1}); !strings.Contains(out, "as job 1") {
		t.Fatalf("moved: %q", out)
	}
	s.Close()
	if s.Waiting() || len(s.Ended()) != 0 || len(s.Paused()) != 0 {
		t.Fatal("a killed job is still counted")
	}
}

// A connection to a forward whose socket does not answer is closed, and a
// forward whose port is taken keeps the sandbox from starting.
// F-BOX-08 E1, E2. F-BOX-01 E5.
func TestForwardFails(t *testing.T) {
	_, tools := startSandbox(t, Config{Sockets: t.TempDir(), Forwards: []Forward{{Port: 4875, Socket: "none.sock"}}})
	if got := bash(t, tools, "curl -s -o /dev/null -w '%{http_code}' http://127.0.0.1:4875/; true"); got != "000\n[exit code 0]" {
		t.Errorf("no socket: %q", got)
	}
	twice := []Forward{{Port: 4876, Socket: "a.sock"}, {Port: 4876, Socket: "b.sock"}}
	if s, err := Start(Config{Workspace: t.TempDir(), MaxInline: testInline, Sockets: t.TempDir(), Forwards: twice}); err == nil {
		s.Close()
		t.Error("started with a port taken")
	}
}

// PrepareCgroup fails on a directory that is not a cgroup.
// F-BOX-09 E1.
func TestPrepareCgroupFails(t *testing.T) {
	if err := PrepareCgroup(t.TempDir()); err == nil {
		t.Fatal("prepared a directory that is not a cgroup")
	}
}

// While a command runs, how far it and the jobs have got is read at once,
// without waiting for the command.
// F-BOX-03 A1.
func TestProgressWhileRunning(t *testing.T) {
	s, tools := startSandbox(t, Config{})
	if _, _, ok := s.Output(t.Context()); ok {
		t.Fatal("output of a command while none runs")
	}
	if _, err := call(t, tools["bash"], map[string]any{"command": "echo job; sleep 30", "run_in_background": true}); err != nil {
		t.Fatal(err)
	}
	done := make(chan string)
	go func() {
		done <- bash(t, tools, `for i in 1 2 3; do echo "step $i"; sleep 0.3; done; sleep 3; echo end`)
	}()
	time.Sleep(1500 * time.Millisecond)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	start := time.Now()
	tail, cut, ok := s.Output(ctx)
	running := s.Running(ctx)
	if !ok || cut || tail != "step 1\nstep 2\nstep 3\n" {
		t.Fatalf("output %q, cut %v, ok %v", tail, cut, ok)
	}
	if len(running) != 1 || !strings.Contains(running[0], "background job") {
		t.Fatalf("running %q", running)
	}
	if took := time.Since(start); took > time.Second {
		t.Fatalf("progress waited %s for the command", took)
	}
	if out := <-done; !strings.HasSuffix(out, "end\n[exit code 0]") {
		t.Fatalf("the command's result: %q", out)
	}
}
