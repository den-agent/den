package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/den-agent/den/agent"
	"github.com/den-agent/den/api"
	"github.com/den-agent/den/client"
	"github.com/den-agent/den/sandbox"
	"github.com/den-agent/den/source"
)

// F-ATT-02 4.
func TestFileName(t *testing.T) {
	long := strings.Repeat("ả", 100) + ".png" // 300 bytes before the extension
	for name, want := range map[string]string{
		"receipt.png":                  "receipt.png",
		"Hóa đơn tháng 5.pdf":          "Hóa đơn tháng 5.pdf",
		"../../etc/passwd":             "passwd",
		`C:\Users\an\scan.jpg`:         "scan.jpg",
		".bashrc":                      "bashrc",
		"a\nb\x00c.txt":                "a_b_c.txt",
		"..":                           "",
		"":                             "",
		"   ":                          "",
		"dir/":                         "dir",
		long:                           strings.Repeat("ả", 38) + ".png",
		"x." + strings.Repeat("e", 20): ("x." + strings.Repeat("e", 20)),
	} {
		if got := fileName(name); got != want {
			t.Errorf("fileName(%q) = %q, want %q", name, got, want)
		}
	}
}

// files is a bucket of named files, which counts the GETs it answers.
type files struct {
	*httptest.Server

	mu   sync.Mutex
	gets int
}

func newFiles(t *testing.T, byPath map[string]string) *files {
	t.Helper()
	f := &files{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.gets++
		f.mu.Unlock()
		data, ok := byPath[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusForbidden) // as an expired signature
			return
		}
		w.Write([]byte(data))
	}))
	t.Cleanup(f.Close)
	return f
}

func digestOf(data string) string {
	sum := sha256.Sum256([]byte(data))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// Attachments are fetched into the workspace's attachments directory
// under their names, numbered when taken, within the limit for all of
// them. One that cannot be fetched, is over the limit, has another
// digest or is at an origin not allowed is left out with why, and the
// others still come.
// F-ATT-02 4, E3, E4, E6, E7.
func TestAttach(t *testing.T) {
	bucket := newFiles(t, map[string]string{"/r": "receipt", "/big": strings.Repeat("x", 100), "/n": "notes"})
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "attachments"), 0o755)
	os.WriteFile(filepath.Join(dir, "attachments", "receipt.png"), []byte("earlier"), 0o644)

	got := attach(t.Context(), dir, []string{bucket.URL}, []api.Attachment{
		{Name: "receipt.png", URL: bucket.URL + "/r?X-Amz-Signature=secret", Digest: digestOf("receipt")},
		{Name: "gone.pdf", URL: bucket.URL + "/gone?X-Amz-Signature=secret"},
		{Name: "big.bin", URL: bucket.URL + "/big"},
		{Name: "other.txt", URL: bucket.URL + "/n", Digest: digestOf("other")},
		{Name: "elsewhere.txt", URL: "http://169.254.169.254/latest"},
		{Name: "../notes.txt", URL: bucket.URL + "/n"},
	}, 50)
	msg := msgAttached(true, got)
	want := "[the user attached 6 files:\n" +
		"/workspace/attachments/receipt-2.png, 7 bytes\n" +
		"gone.pdf, which could not be fetched: its URL answered 403 Forbidden\n" +
		"big.bin, which could not be fetched: the message's files are over 50 bytes, the most they may take in all\n" +
		"other.txt, which could not be fetched: its bytes have digest " + digestOf("notes") + ", not " + digestOf("other") + "\n" +
		"elsewhere.txt, which could not be fetched: http://169.254.169.254 is not an origin this runtime fetches attachments from (ATTACHMENT_ORIGINS)\n" +
		"/workspace/attachments/notes.txt, 5 bytes]"
	if msg != want {
		t.Errorf("got\n%s\nwant\n%s", msg, want)
	}
	if strings.Contains(msg, bucket.URL) {
		t.Error("a URL reached the model, which cannot reach it")
	}
	if !strings.Contains(got[1].err.Error(), bucket.URL+"/gone:") || strings.Contains(got[1].err.Error(), "secret") {
		t.Errorf("the error for logs is %q: want the URL without its query", got[1].err)
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "attachments"))
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if strings.Join(names, " ") != "notes.txt receipt-2.png receipt.png" {
		t.Errorf("attachments %v: a failed fetch left a file, or one replaced another", names)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "attachments", "receipt.png")); string(data) != "earlier" {
		t.Error("an earlier attachment was replaced")
	}
}

// A link the model left at the attachments directory is not followed out
// of the workspace.
// F-ATT-02 E1.
func TestAttachLink(t *testing.T) {
	bucket := newFiles(t, map[string]string{"/r": "receipt"})
	dir, outside := t.TempDir(), t.TempDir()
	os.Symlink(outside, filepath.Join(dir, "attachments"))
	got := attach(t.Context(), dir, []string{bucket.URL}, []api.Attachment{{Name: "r.txt", URL: bucket.URL + "/r"}}, 1<<20)
	if got[0].err == nil {
		t.Errorf("%+v", got)
	}
	if entries, _ := os.ReadDir(outside); len(entries) > 0 {
		t.Error("an attachment was written out of the workspace")
	}
}

// A turn's attachments are checked before it starts: a bad one refuses
// it, with nothing fetched.
// F-ATT-01 E1, E2.
func TestAttachmentsRefused(t *testing.T) {
	bucket := newFiles(t, map[string]string{"/r": "receipt"})
	srv, err := New(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: &script{steps: []string{"ok"}}, Store: &dirs{root: t.TempDir()}, AttachmentOrigins: []string{bucket.URL}})
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	many := make([]api.Attachment, api.MaxAttachments+1)
	for i := range many {
		many[i] = api.Attachment{Name: "r.txt", URL: bucket.URL + "/r"}
	}
	for name, list := range map[string][]api.Attachment{
		"origin": {{Name: "r.txt", URL: "http://169.254.169.254/r"}},
		"scheme": {{Name: "r.txt", URL: "file:///etc/passwd"}},
		"name":   {{Name: "..", URL: bucket.URL + "/r"}},
		"digest": {{Name: "r.txt", URL: bucket.URL + "/r", Digest: "md5:x"}},
		"many":   many,
	} {
		code, _ := post(t, hs.URL, api.TurnRequest{ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("hi")}, Attachments: list})
		if code != api.CodeBadRequest {
			t.Errorf("%s: code %q", name, code)
		}
	}
	if bucket.gets > 0 {
		t.Error("a refused turn fetched an attachment")
	}
}

// A user's attachments are in the workspace before the first model call,
// with a notice after the user's message that says where; the notice is
// stored with the turn's messages. A call result's attachments are in
// the workspace before the command that made the call ends, which says
// where after the result.
// F-ATT-01 2, 3, A2.
// F-CALL-02 A4.
func TestAttachments(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	bucket := newFiles(t, map[string]string{"/note": "hello\n", "/chart": "PNG"})
	m := &script{steps: []string{"$ cat /workspace/attachments/note.txt; shopnexus chart; cat attachments/chart.png", "ok"}}
	srv, err := New(withTools(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: m, Store: &dirs{root: t.TempDir()}, AttachmentOrigins: []string{bucket.URL}}))
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	chart := client.Tool{
		Spec: source.Tool{Name: "chart", Summary: "Draw a chart.", InputSchema: json.RawMessage(`{"type":"object"}`)},
		Run: func(context.Context, json.RawMessage) (client.Result, error) {
			return client.Result{JSON: json.RawMessage(`{"title":"sales"}`), Attachments: []api.Attachment{{Name: "chart.png", URL: bucket.URL + "/chart"}}}, nil
		},
	}
	_, res := start(t, hs.URL, api.TurnRequest{
		ConversationID: "c", Instructions: "x", History: []agent.Message{agent.User("what does it say?")},
		Attachments: []api.Attachment{{Name: "note.txt", URL: bucket.URL + "/note"}},
	}, client.NewSource("shopnexus", chart))
	if res.Error != "" || len(res.Messages) != 4 {
		t.Fatalf("%+v", res)
	}
	if n := res.Messages[0]; !n.Notice || n.Role != agent.RoleUser || n.Content != "[the user attached a file:\n/workspace/attachments/note.txt, 6 bytes]" {
		t.Errorf("notice %+v", n)
	}
	if got := m.reqs[0].Messages; len(got) != 2 || !strings.Contains(got[1].Content, "note.txt") {
		t.Errorf("the first model call did not see the notice: %+v", got)
	}
	want := "hello\n" + `{"title":"sales"}` + "\n[the result came with a file:\n/workspace/attachments/chart.png, 3 bytes]\nPNG\n[exit code 0]"
	if got := res.Messages[2].Content; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// A steer is a user message as a turn's is: its attachments are fetched
// before it is added, with their notice after it, and its chosen skills
// must be the turn's. A steer whose attachment or skill is wrong is
// refused, and the turn goes on without it.
// F-ATT-01 A1.
// F-CTL-01 E3, E7. F-CTL-02 4.
func TestSteerAttachments(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil {
		t.Skip("no bwrap")
	}
	bucket := newFiles(t, map[string]string{"/new": "new list\n"})
	m := &script{steps: []string{"$ sleep 1.5; echo slept", "$ cat /workspace/attachments/list.txt", "ok"}}
	srv, err := New(withTools(Config{Sandbox: sandbox.Config{MaxInline: testInline}, Model: m, Store: &dirs{root: t.TempDir()}, AttachmentOrigins: []string{bucket.URL}}))
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	done := make(chan []event)
	go func() {
		_, events := post(t, hs.URL, api.TurnRequest{ConversationID: "c", TurnID: "t1", Instructions: "x", History: []agent.Message{agent.User("go")}})
		done <- events
	}()
	time.Sleep(500 * time.Millisecond) // let the first command start running
	for name, body := range map[string]api.ControlRequest{
		"origin": {TurnID: "t1", Content: "this one", Attachments: []api.Attachment{{Name: "list.txt", URL: "http://169.254.169.254/x"}}},
		"skill":  {TurnID: "t1", Content: "this one", Skills: []string{"docx"}},
	} {
		if code := control(t, hs.URL, "steer", body); code != api.CodeBadRequest {
			t.Errorf("%s: steer %q", name, code)
		}
	}
	if code := control(t, hs.URL, "steer", api.ControlRequest{
		TurnID: "t1", Content: "use this list", Attachments: []api.Attachment{{Name: "list.txt", URL: bucket.URL + "/new?X-Amz-Signature=x"}},
	}); code != "" {
		t.Fatalf("steer: %q", code)
	}
	events := <-done
	var res api.TurnResult
	json.Unmarshal([]byte(events[len(events)-1].data), &res)
	if res.Error != "" || len(res.Messages) != 7 {
		t.Fatalf("result %+v", res)
	}
	if s, n := res.Messages[2], res.Messages[3]; s.Content != "use this list" || s.Notice ||
		!n.Notice || n.Content != "[the user attached a file:\n/workspace/attachments/list.txt, 9 bytes]" {
		t.Errorf("steer %+v, then %+v", s, n)
	}
	if got := res.Messages[5].Content; got != "new list\n[exit code 0]" {
		t.Errorf("the attachment read %q", got)
	}
}

// Files past the most one message may have are left out; a call result's
// list is not checked before.
// F-ATT-02 E2.
func TestAttachTooMany(t *testing.T) {
	bucket := newFiles(t, map[string]string{"/r": "r"})
	list := make([]api.Attachment, api.MaxAttachments+1)
	for i := range list {
		list[i] = api.Attachment{Name: "r.txt", URL: bucket.URL + "/r"}
	}
	got := attach(t.Context(), t.TempDir(), []string{bucket.URL}, list, 1<<20)
	for i, a := range got {
		if last := i == api.MaxAttachments; (a.err != nil) != last {
			t.Errorf("file %d: %+v", i+1, a)
		}
	}
}

// F-ATT-02 E5.
func TestAttachSameName(t *testing.T) {
	bucket := newFiles(t, map[string]string{"/r": "r"})
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "attachments"), 0o755)
	for n := 1; n <= maxSameName; n++ {
		name := "r.txt"
		if n > 1 {
			name = "r-" + strconv.Itoa(n) + ".txt"
		}
		os.WriteFile(filepath.Join(dir, "attachments", name), nil, 0o644)
	}
	got := attach(t.Context(), dir, []string{bucket.URL}, []api.Attachment{{Name: "r.txt", URL: bucket.URL + "/r"}}, 1<<20)
	if got[0].err == nil || !strings.Contains(got[0].err.Error(), "a thousand files") {
		t.Errorf("%+v", got[0])
	}
}

// A message's attachments wait for the sandbox, and add nothing when it
// did not start.
// F-ATT-01 E3.
func TestAttacherNoSandbox(t *testing.T) {
	env := &turnSandbox{done: make(chan struct{}), err: errors.New("no sandbox")}
	close(env.done)
	if add := attacher(env, nil, 0)(t.Context(), []api.Attachment{{Name: "a.txt", URL: "http://x/a"}}); add != nil {
		t.Errorf("%+v", add)
	}
}
