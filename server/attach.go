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

// The attachments directory, relative to the workspace, the longest name
// a file in it gets, how many files of one name it takes, and how long one
// attachment's fetch may take.
const (
	attachmentDir     = "attachments"
	maxAttachmentName = 120
	maxSameName       = 1000
	fetchTimeout      = 2 * time.Minute
)

var digestForm = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// checkAttachments checks what a turn or a steer attaches, which is
// refused if anything is wrong: F-ATT-01's step 1. It returns what is, or
// "" if nothing is.
func checkAttachments(origins []string, list []api.Attachment) string {
	// 1.
	if len(list) > api.MaxAttachments { // E1
		return fmt.Sprintf("%d attachments, over the %d one message may have", len(list), api.MaxAttachments)
	}
	for _, a := range list {
		if problem := checkAttachment(origins, a); problem != "" { // E2
			return fmt.Sprintf("attachment %q: %s", a.Name, problem)
		}
	}
	return ""
}

// checkAttachment checks one attachment before it is fetched: F-ATT-01's
// step 1 and F-ATT-02's step 2.
func checkAttachment(origins []string, a api.Attachment) string {
	switch {
	case fileName(a.Name) == "":
		return "the name has no letter a file can be named by"
	case a.Digest != "" && !digestForm.MatchString(a.Digest):
		return fmt.Sprintf("digest %q: want sha256:<64 hex digits>", a.Digest)
	}
	return fetch.Check(origins, a.URL, "attachments", "ATTACHMENT_ORIGINS")
}

// fileName is the name an attachment is saved by: F-ATT-02's step 4. ""
// means none is left.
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

// attach fetches list into the attachments directory of the workspace at
// dir, at most limit bytes in all: F-ATT-02. A file left out comes back
// with its error.
func attach(ctx context.Context, dir string, origins []string, list []api.Attachment, limit int64) []attached {
	out := make([]attached, len(list))
	left := limit
	// 1.
	root, err := os.OpenRoot(dir)
	if err == nil {
		defer func() { _ = root.Close() }()
		if err = root.Mkdir(attachmentDir, 0o755); errors.Is(err, fs.ErrExist) {
			err = nil
		}
	}
	for i, a := range list {
		out[i].name = a.Name
		if err != nil { // E1
			out[i].err = err
			continue
		}
		// 2.
		if i >= api.MaxAttachments { // E2
			out[i].err = fmt.Errorf("over the %d files one message may have", api.MaxAttachments)
			continue
		}
		if problem := checkAttachment(origins, a); problem != "" { // E3
			out[i].err = errors.New(problem)
			continue
		}
		rel, size, ferr := fetchAttachment(ctx, root, a, left) // 3.
		if errors.Is(ferr, errTooLarge) {                      // E6
			ferr = fmt.Errorf("the message's files are over %s, the most they may take in all", sizeText(limit))
		}
		if ferr != nil {
			out[i].err = ferr
			continue
		}
		left -= size
		out[i].path, out[i].size = path.Join(sandbox.Workspace, rel), size // 6.
	}
	return out
}

// fetchAttachment fetches a into the attachments directory under a name
// no file there has, and returns its path in the workspace: F-ATT-02's
// steps 3 to 5. Past limit bytes, it fails with errTooLarge.
func fetchAttachment(ctx context.Context, root *os.Root, a api.Attachment, limit int64) (rel string, size int64, err error) {
	// 3.
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	ctx, span := telemetry.Start(ctx, "fetch attachment")
	defer func() {
		span.SetAttributes(telemetry.AttachmentBytes.Int64(size))
		telemetry.End(span, err)
	}()
	body, err := fetch.Get(ctx, a.URL)
	if err != nil {
		return "", 0, &fetchError{err} // E4
	}
	defer func() { _ = body.Close() }()
	rel, f, err := createUnique(root, fileName(a.Name)) // 4.
	if err != nil {
		return "", 0, err
	}
	// 5.
	h := sha256.New()
	w := &capped{w: io.MultiWriter(f, h), left: limit}
	_, err = io.Copy(w, body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	digest := "sha256:" + hex.EncodeToString(h.Sum(nil))
	switch {
	case errors.Is(err, errTooLarge): // E6: attach says what the limit is
	case err != nil: // E4
		err = &fetchError{fmt.Errorf("fetch %s: %w", fetch.Shown(a.URL), err)}
	case a.Digest != "" && digest != a.Digest: // E7
		err = fmt.Errorf("its bytes have digest %s, not %s", digest, a.Digest)
	default:
	}
	if err != nil {
		_ = root.Remove(rel)
		return "", 0, err
	}
	return rel, w.n, nil
}

// createUnique creates name, or the next free name-N: F-ATT-02's step 4.
func createUnique(root *os.Root, name string) (string, *os.File, error) {
	// 4.
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	if stem == "" { // a name such as ".png" lost its dot; here, "png"
		stem, ext = ext, ""
	}
	for n := 1; n <= maxSameName; n++ {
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
	return "", nil, fmt.Errorf("%s: a thousand files by that name", name) // E5
}

// msgAttached tells the model where attachments are: the user's, when
// user is true, or a call result's. It is "" for none. It is F-ATT-02's
// step 6, and F-ATT-01's step 3 and A2.
func msgAttached(user bool, list []attached) string {
	if len(list) == 0 {
		return ""
	}
	var b strings.Builder
	if user { // F-ATT-01 3.
		b.WriteString("[the user attached ")
	} else { // F-ATT-01 A2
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
		fmt.Fprintf(&b, "%s, %s", a.path, roundedSize(a.size)) // F-ATT-02 6.
	}
	b.WriteString("]")
	return b.String()
}

// reason is why an attachment did not come, as the model reads it, with
// no URL (R-FETCH-01): F-ATT-02's E4.
func reason(err error) string {
	var status *fetch.StatusError
	var fetchErr *fetchError
	switch {
	case errors.As(err, &status): // E4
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
// they are, or nothing for none: F-ATT-01's step 2, for the turn's
// message and, from between, a steer's (A1).
func attacher(env *turnSandbox, origins []string, limit int64) func(context.Context, []api.Attachment) []agent.Message {
	return func(ctx context.Context, list []api.Attachment) []agent.Message {
		// 2.
		// A1
		if len(list) == 0 {
			return nil
		}
		if _, err := env.get(ctx); err != nil {
			return nil // E3: the turn ends with the error
		}
		return []agent.Message{{Role: agent.RoleUser, Content: msgAttached(true, attach(ctx, env.dir, origins, list, limit)), Notice: true}}
	}
}

// withAttachments adds the turn's attachments, those of the user's
// message, before the first model call, ahead of what next adds:
// F-ATT-01's steps 2 and 3.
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
		notice := attachments(ctx, list) // 2.
		add, pause := next(ctx, answered)
		return append(notice, add...), pause // 3.
	}
}
