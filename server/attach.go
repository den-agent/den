package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/api"
	"github.com/den-agent/harness/fetch"
	"github.com/den-agent/harness/sandbox"
	"github.com/den-agent/harness/telemetry"
)

// The attachments directory, relative to the workspace, and the longest
// name a file in it gets.
const (
	attachmentDir     = "attachments"
	maxAttachmentName = 120
	fetchTimeout      = 2 * time.Minute // for one attachment
)

var digestForm = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// checkAttachments checks what a turn attaches, which is refused if
// anything is wrong. It returns what is, or "" if nothing is.
func checkAttachments(origins []string, list []api.Attachment) string {
	if len(list) > api.MaxAttachments {
		return fmt.Sprintf("%d attachments, over the %d one message may have", len(list), api.MaxAttachments)
	}
	for _, a := range list {
		if problem := checkAttachment(origins, a); problem != "" {
			return fmt.Sprintf("attachment %q: %s", a.Name, problem)
		}
	}
	return ""
}

// checkAttachment checks one attachment before it is fetched.
func checkAttachment(origins []string, a api.Attachment) string {
	switch {
	case fileName(a.Name) == "":
		return "the name has no letter a file can be named by"
	case a.Digest != "" && !digestForm.MatchString(a.Digest):
		return fmt.Sprintf("digest %q: want sha256:<64 hex digits>", a.Digest)
	}
	return fetch.Check(origins, a.URL, "attachments", "ATTACHMENT_ORIGINS")
}

// fileName is the name an attachment is saved by: the last part of the
// name the caller gave, with no control characters and no leading dot,
// so it is not hidden. "" means none is left.
func fileName(name string) string {
	name = path.Base(strings.ReplaceAll(name, `\`, "/")) // a Windows path's last part too
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == utf8.RuneError {
			return '_'
		}
		return r
	}, name)
	name = strings.TrimLeft(strings.TrimSpace(name), ".")
	if name == "" || name == "/" {
		return ""
	}
	if len(name) > maxAttachmentName {
		ext := path.Ext(name)
		if len(ext) > 16 {
			ext = ""
		}
		stem := name[:maxAttachmentName-len(ext)]
		for !utf8.ValidString(stem) { // not in the middle of a letter
			stem = stem[:len(stem)-1]
		}
		name = stem + ext
	}
	return name
}

// attached is an attachment as the model is told of it.
type attached struct {
	name string // as the caller gave it
	path string // in the sandbox, once saved
	size int64
	err  error
}

// attach fetches list into the attachments directory of the workspace
// at dir, from origins, at most limit bytes in all, one file after
// another. A file that is not allowed or cannot be fetched or saved is
// left out, with its error, and so are those past api.MaxAttachments: a
// call result's attachments are not refused, since the command that made
// the call waits for it.
func attach(ctx context.Context, dir string, origins []string, list []api.Attachment, limit int64) []attached {
	out := make([]attached, len(list))
	left := limit
	root, err := os.OpenRoot(dir)
	if err == nil {
		defer func() { _ = root.Close() }()
		// A link the model left there is not followed out of the
		// workspace: root refuses it.
		if err = root.Mkdir(attachmentDir, 0o755); errors.Is(err, fs.ErrExist) {
			err = nil
		}
	}
	for i, a := range list {
		out[i].name = a.Name
		if err != nil {
			out[i].err = err
			continue
		}
		if i >= api.MaxAttachments {
			out[i].err = fmt.Errorf("over the %d files one message may have", api.MaxAttachments)
			continue
		}
		if problem := checkAttachment(origins, a); problem != "" {
			out[i].err = errors.New(problem)
			continue
		}
		rel, size, ferr := fetchAttachment(ctx, root, a, left)
		if errors.Is(ferr, errTooLarge) {
			ferr = fmt.Errorf("the message's files are over %s, the most they may take in all", sizeText(limit))
		}
		if ferr != nil {
			out[i].err = ferr
			continue
		}
		left -= size
		out[i].path, out[i].size = path.Join(sandbox.Workspace, rel), size
	}
	return out
}

// fetchAttachment fetches a into the attachments directory under a name
// no file there has, and returns its path in the workspace. Past limit
// bytes, it fails with errTooLarge.
func fetchAttachment(ctx context.Context, root *os.Root, a api.Attachment, limit int64) (rel string, size int64, err error) {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	ctx, span := telemetry.Start(ctx, "fetch attachment")
	defer func() {
		span.SetAttributes(telemetry.AttachmentBytes.Int64(size))
		telemetry.End(span, err)
	}()
	body, err := fetch.Get(ctx, a.URL)
	if err != nil {
		return "", 0, &fetchError{err}
	}
	defer func() { _ = body.Close() }()
	rel, f, err := createUnique(root, fileName(a.Name))
	if err != nil {
		return "", 0, err
	}
	h := sha256.New()
	w := &capped{w: io.MultiWriter(f, h), left: limit}
	_, err = io.Copy(w, body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	digest := "sha256:" + hex.EncodeToString(h.Sum(nil))
	switch {
	case errors.Is(err, errTooLarge): // attach says what the limit is
	case err != nil:
		err = &fetchError{fmt.Errorf("fetch %s: %w", fetch.Shown(a.URL), err)}
	case a.Digest != "" && digest != a.Digest:
		err = fmt.Errorf("its bytes have digest %s, not %s", digest, a.Digest)
	default:
	}
	if err != nil {
		_ = root.Remove(rel)
		return "", 0, err
	}
	return rel, w.n, nil
}

// createUnique creates name in the attachments directory, or name-2,
// name-3 and so on before its extension if it is taken, so an earlier
// file a message names stays as it was.
func createUnique(root *os.Root, name string) (string, *os.File, error) {
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	if stem == "" { // a name such as ".png" lost its dot; here, "png"
		stem, ext = ext, ""
	}
	for n := 1; n <= 1000; n++ {
		try := name
		if n > 1 {
			try = stem + "-" + strconv.Itoa(n) + ext
		}
		rel := path.Join(attachmentDir, try)
		f, err := root.OpenFile(rel, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		return rel, f, err
	}
	return "", nil, fmt.Errorf("%s: a thousand files by that name", name)
}

// msgAttached tells the model where attachments are: the user's, when
// user is true, or a call result's. It is "" for none.
func msgAttached(user bool, list []attached) string {
	if len(list) == 0 {
		return ""
	}
	var b strings.Builder
	if user {
		b.WriteString("[the user attached ")
	} else {
		b.WriteString("[the result came with ")
	}
	if len(list) == 1 {
		b.WriteString("a file:")
	} else {
		b.WriteString(strconv.Itoa(len(list)) + " files:")
	}
	for _, a := range list {
		b.WriteString("\n")
		if a.err != nil {
			fmt.Fprintf(&b, "%s, which could not be fetched: %s", fileName(a.name), reason(a.err))
			continue
		}
		fmt.Fprintf(&b, "%s, %s", a.path, roundedSize(a.size))
	}
	b.WriteString("]")
	return b.String()
}

// reason is why an attachment did not come, as the model reads it: not
// the URL, which the sandbox cannot reach, so it is no use to the model.
func reason(err error) string {
	var status *fetch.StatusError
	var fetchErr *fetchError
	switch {
	case errors.As(err, &status):
		return "its URL answered " + status.Status
	case errors.As(err, &fetchErr):
		return "the download failed"
	}
	return err.Error()
}

// fetchError is a fetch that failed on the way, such as a connection
// refused or cut; its error names the URL, for logs and traces.
type fetchError struct{ err error }

func (e *fetchError) Error() string { return e.err.Error() }
func (e *fetchError) Unwrap() error { return e.err }

// roundedSize writes a size to two figures or so: 34KB, 1.2MB.
func roundedSize(n int64) string {
	switch {
	case n >= 10<<20:
		return strconv.FormatInt((n+(1<<19))>>20, 10) + "MB"
	case n >= 1<<20:
		return strconv.FormatFloat(float64(n)/(1<<20), 'f', 1, 64) + "MB"
	case n >= 1<<10:
		return strconv.FormatInt((n+(1<<9))>>10, 10) + "KB"
	}
	return strconv.FormatInt(n, 10) + " bytes"
}

// attacher returns what fetches a message's attachments into the turn's
// workspace, once it is ready, and returns the notice that says where
// they are, or nothing for none.
func attacher(env *turnSandbox, origins []string, limit int64) func(context.Context, []api.Attachment) []agent.Message {
	return func(ctx context.Context, list []api.Attachment) []agent.Message {
		if len(list) == 0 {
			return nil
		}
		if _, err := env.get(ctx); err != nil {
			return nil // the turn ends with the error
		}
		return []agent.Message{{Role: agent.RoleUser, Content: msgAttached(true, attach(ctx, env.dir, origins, list, limit)), Notice: true}}
	}
}

// withAttachments adds the turn's attachments, those of the user's
// message, before the first model call, ahead of what next adds.
func withAttachments(next func(context.Context, bool) ([]agent.Message, bool), attachments func(context.Context, []api.Attachment) []agent.Message, list []api.Attachment) func(context.Context, bool) ([]agent.Message, bool) {
	if len(list) == 0 {
		return next
	}
	done := false
	return func(ctx context.Context, answered bool) ([]agent.Message, bool) {
		if done {
			return next(ctx, answered)
		}
		done = true
		notice := attachments(ctx, list)
		add, pause := next(ctx, answered)
		return append(notice, add...), pause
	}
}
