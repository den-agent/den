package client

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"mime"
	"reflect"

	"github.com/den-agent/harness/api"
)

// File is an input field that takes a file or a directory in the
// workspace: the model gives its path, and the handler gets a copy taken
// when the model called. A directory comes packed as a tar.zst, the format
// of a skill's bundle. Its schema is a string with the format
// api.WorkspacePath, so in an input struct for NewTool:
//
//	type In struct {
//		Name client.File `json:"name" jsonschema:"the skill's directory"`
//	}
//
// Open it in the handler, before the handler returns: a call's files are
// kept only until it has a result.
type File struct {
	api.File
}

var fileType = reflect.TypeFor[File]()

// IsDir says whether the model gave a directory, which comes packed.
func (f File) IsDir() bool { return f.Type == api.FileDirectory }

// Open downloads the file, from the runtime that runs the turn: F-CALL-06.
// ctx must be the handler's. The reader fails, instead of ending, if the
// bytes do not have the file's digest.
func (f File) Open(ctx context.Context) (io.ReadCloser, error) {
	c, _ := ctx.Value(clientKey{}).(*Client)
	call := CallOf(ctx)
	if c == nil || call.ID == "" {
		return nil, errors.New("client: File.Open takes the context of the call's handler") // E1
	}
	// 1.
	data, err := json.Marshal(api.Invocation{CallFile: &api.CallFile{
		ConversationID: call.ConversationID, TurnID: call.TurnID, CallID: call.ID, File: f.ID,
	}})
	if err != nil {
		return nil, err
	}
	resp, err := c.invoke(ctx, call.ConversationID, "application/json", bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if mt, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); mt == "application/json" { // E2, E3, E4, E5: a refusal
		defer func() { _ = resp.Body.Close() }()
		if err := answer(resp.Body, nil); err != nil {
			return nil, err
		}
		return nil, errors.New("den: a file download answered with JSON")
	}
	return &checked{body: resp.Body, h: sha256.New(), want: f.Digest, path: f.Path}, nil
}

// checked reads a download and checks its digest at the end.
type checked struct {
	body io.ReadCloser
	h    hash.Hash
	want string
	path string
}

// Read reads the download: F-CALL-06's step 4.
func (c *checked) Read(p []byte) (int, error) {
	n, err := c.body.Read(p)
	c.h.Write(p[:n])
	if errors.Is(err, io.EOF) { // 4.
		if got := "sha256:" + hex.EncodeToString(c.h.Sum(nil)); got != c.want { // E6
			return n, fmt.Errorf("den: %s came with digest %s, not %s", c.path, got, c.want)
		}
	}
	return n, err
}

func (c *checked) Close() error { return c.body.Close() }
