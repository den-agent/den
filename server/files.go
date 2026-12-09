package server

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"go.opentelemetry.io/otel/trace"

	"github.com/den-agent/den/api"
	"github.com/den-agent/den/sandbox"
	"github.com/den-agent/den/source"
	"github.com/den-agent/den/telemetry"
	"github.com/den-agent/den/workspace"
)

// cwdHeader is the header in which agent-tool sends its current directory
// in the sandbox, which a relative path in a WorkspacePath field is from.
const cwdHeader = "Agent-Cwd"

// toolCallHeader is the header in which agent-tool sends the id of the tool
// call whose command it runs in (R-CALL-16).
const toolCallHeader = "Agent-Tool-Call"

// callFile is a file a call's input gives the caller: a copy of a file in
// the workspace, or a directory packed as a tar.zst, taken when the model
// called (R-CALL-09).
type callFile struct {
	api.File

	local string // the copy, in the turn's files directory
}

// contentType is the type the file is downloaded as.
func (f callFile) contentType() string {
	if f.Type == api.FileDirectory {
		return "application/zstd"
	}
	return "application/octet-stream"
}

// errTooLarge is what a copy that would go over the call's cap stops with.
var errTooLarge = errors.New("over the cap")

// takeFiles replaces the path the model gave in each of a tool's
// WorkspacePath fields with an api.File: F-CALL-05. A relative path is
// from cwd. problem is what the model reads when a path is wrong; the call
// then does not go out. The fields are top-level, as name=value has them.
func (b *broker) takeFiles(ctx context.Context, t tool, input, cwd string) (out string, files []callFile, problem string) {
	// 1.
	var fields []string
	for _, f := range source.FieldsOf(t.InputSchema) {
		if f.Format == api.WorkspacePath {
			fields = append(fields, f.Name)
		}
	}
	if len(fields) == 0 {
		return input, nil, "" // A1
	}
	members, err := orderedMembers([]byte(input))
	if err != nil {
		return "", nil, msgNotObject(err) // E1
	}
	var dir string
	left := b.maxFileBytes
	for i, m := range members {
		if !slices.Contains(fields, m.name) {
			continue
		}
		var p string
		if json.Unmarshal(m.value, &p) != nil {
			continue // A2
		}
		if dir == "" {
			if dir, err = b.workspace(ctx); err != nil {
				return "", nil, "the workspace is not ready: " + err.Error() // E2
			}
		}
		f, problem := b.takeFile(dir, m.name, p, cwd, left)
		if problem != "" {
			removeFiles(files)
			return "", nil, problem
		}
		left -= f.Size
		files = append(files, f)
		members[i].value, _ = json.Marshal(f.File) // 5.
	}
	var total int64
	for _, f := range files {
		total += f.Size
	}
	trace.SpanFromContext(ctx).SetAttributes(telemetry.Files.Int(len(files)), telemetry.FileBytes.Int64(total))
	return encodeMembers(members), files, ""
}

// takeFile copies or packs the file at p, the path the model gave in
// field, into a file of the turn's own, of at most left bytes: F-CALL-05's
// steps 2 to 4.
func (b *broker) takeFile(dir, field, p, cwd string, left int64) (f callFile, problem string) {
	// 2.
	if p = strings.TrimSpace(p); p == "" {
		return callFile{}, msgNoPath(field) // E3
	}
	if !path.IsAbs(p) {
		p = path.Join(cmp.Or(cwd, sandbox.Workspace), p)
	}
	p = path.Clean(p)
	rel, ok := strings.CutPrefix(p, sandbox.Workspace)
	if !ok || (rel != "" && rel[0] != '/') {
		return callFile{}, msgPathOutside(field, p) // E4 · R-CALL-09
	}
	rel = cmp.Or(strings.TrimPrefix(rel, "/"), ".")
	// 3.
	root, err := os.OpenRoot(dir)
	if err != nil {
		return callFile{}, "the workspace is not ready: " + err.Error() // E2
	}
	defer func() { _ = root.Close() }()
	info, err := root.Stat(rel) // follows a link only if it stays in the workspace
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return callFile{}, msgPathMissing(field, p) // E5
	case err != nil:
		return callFile{}, msgPathOutside(field, p) // E4: a link out
	case !info.IsDir() && !info.Mode().IsRegular():
		return callFile{}, msgPathKind(field, p) // E6
	}
	b.turn.mu.Lock()
	b.turn.nextFile++
	id := "f-" + strconv.Itoa(b.turn.nextFile)
	b.turn.mu.Unlock()
	// 4.
	f = callFile{ID: id, Path: p, Type: api.FileRegular, local: filepath.Join(b.filesDir, id)}
	out, err := os.OpenFile(f.local, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return callFile{}, "could not keep the file: " + err.Error() // E8
	}
	h := sha256.New()
	w := &capped{w: io.MultiWriter(out, h), left: left}
	if info.IsDir() {
		f.Type = api.FileDirectory
		err = packDir(root, rel, w, left)
	} else {
		err = copyFile(root, rel, w)
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(f.local)
		if errors.Is(err, errTooLarge) || errors.Is(err, workspace.ErrTooLarge) {
			return callFile{}, msgPathTooLarge(field, p, b.maxFileBytes) // E7
		}
		return callFile{}, msgUnreadable(field, p, err) // E8
	}
	f.Size, f.Digest = w.n, "sha256:"+hex.EncodeToString(h.Sum(nil))
	return f, ""
}

func packDir(root *os.Root, rel string, w io.Writer, limit int64) error {
	sub, err := root.OpenRoot(rel)
	if err != nil {
		return err
	}
	defer func() { _ = sub.Close() }()
	return workspace.PackRootStable(sub, w, limit)
}

func copyFile(root *os.Root, rel string, w io.Writer) error {
	in, err := root.Open(rel)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	_, err = io.Copy(w, in)
	return err
}

// capped writes to w until left bytes are written, then fails with
// errTooLarge. n counts the bytes written.
type capped struct {
	w    io.Writer
	left int64
	n    int64
}

func (c *capped) Write(p []byte) (int, error) {
	if int64(len(p)) > c.left {
		return 0, errTooLarge
	}
	n, err := c.w.Write(p)
	c.left -= int64(n)
	c.n += int64(n)
	return n, err
}

// removeFiles removes the copies of files.
func removeFiles(files []callFile) {
	for _, f := range files {
		_ = os.Remove(f.local)
	}
}

// callFileServe answers a CallFile: the bytes of a file of a call that
// waits for its result, F-CALL-06's steps 2 and 3.
func (s *Server) callFileServe(ctx context.Context, w http.ResponseWriter, req api.CallFile) {
	// 2.
	s.mu.Lock()
	t := s.busy[req.ConversationID]
	s.mu.Unlock()
	if t == nil || t.turnID != req.TurnID {
		refuse(ctx, w, api.CodeNoTurn, "no such turn is running") // E2
		return
	}
	t.mu.Lock()
	_, waiting := t.calls[req.CallID]
	f, ok := t.files[req.CallID][req.File]
	t.mu.Unlock()
	switch {
	case !waiting: // E3 · R-CALL-09
		refuse(ctx, w, api.CodeNoCall, "no such call is waiting: a call's files can be downloaded until it has a result")
		return
	case !ok: // E4
		refuse(ctx, w, api.CodeBadRequest, "the call has no file "+strconv.Quote(req.File))
		return
	}
	// 3.
	in, err := os.Open(f.local)
	if err != nil {
		refuse(ctx, w, api.CodeNoCall, "the file is gone: "+err.Error()) // E5
		return
	}
	defer func() { _ = in.Close() }()
	trace.SpanFromContext(ctx).SetAttributes(telemetry.FileBytes.Int64(f.Size))
	w.Header().Set("Content-Type", f.contentType())
	w.Header().Set("Content-Length", strconv.FormatInt(f.Size, 10))
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, in)
}

// member is a member of a JSON object, in the order it came.
type member struct {
	name  string
	value json.RawMessage
}

// orderedMembers returns a JSON object's members in their order.
func orderedMembers(data []byte) ([]member, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, errors.New("want an object")
	}
	var out []member
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return nil, err
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		out = append(out, member{fmt.Sprint(key), v})
	}
	return out, nil
}

func encodeMembers(members []member) string {
	var b strings.Builder
	b.WriteByte('{')
	for i, m := range members {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(m.name)
		b.Write(k)
		b.WriteByte(':')
		b.Write(m.value)
	}
	b.WriteByte('}')
	return b.String()
}

func msgNotObject(err error) string { return "the input is not a JSON object: " + err.Error() }

func msgUnreadable(field, p string, err error) string {
	return fmt.Sprintf("field %s: could not read %s: %v", field, p, err)
}

func msgNoPath(field string) string {
	return fmt.Sprintf("field %s takes the path of a file or a directory in /workspace, and is empty", field)
}

func msgPathOutside(field, p string) string {
	return fmt.Sprintf("field %s: %s is not in /workspace: give the path of a file or a directory in /workspace", field, p)
}

func msgPathMissing(field, p string) string {
	return fmt.Sprintf("field %s: there is no file or directory at %s: write it first, then call", field, p)
}

func msgPathKind(field, p string) string {
	return fmt.Sprintf("field %s: %s is not a file or a directory", field, p)
}

func msgPathTooLarge(field, p string, limit int64) string {
	return fmt.Sprintf("field %s: %s is over %s, the most one call can send", field, p, sizeText(limit))
}

// sizeText writes a size the way a person reads it: 64MB, 900KB, 512 bytes.
func sizeText(n int64) string {
	switch {
	case n >= 1<<20 && n%(1<<20) == 0:
		return strconv.FormatInt(n>>20, 10) + "MB"
	case n >= 1<<10 && n%(1<<10) == 0:
		return strconv.FormatInt(n>>10, 10) + "KB"
	}
	return strconv.FormatInt(n, 10) + " bytes"
}
