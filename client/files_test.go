package client

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"strings"
	"testing"
)

// File.Open needs the handler's context, and the reader of a download
// fails at its end when the bytes do not have the file's digest.
// F-CALL-06 4, E1, E6.
func TestFileOpen(t *testing.T) {
	if _, err := (File{}).Open(context.Background()); err == nil {
		t.Error("opened without a handler's context")
	}
	sum := sha256.Sum256([]byte("a,b\n"))
	digest := "sha256:" + hex.EncodeToString(sum[:])
	for body, ok := range map[string]bool{"a,b\n": true, "a,c\n": false} {
		r := &checked{body: io.NopCloser(strings.NewReader(body)), h: sha256.New(), want: digest, path: "/workspace/r.csv"}
		data, err := io.ReadAll(r)
		if (err == nil) != ok || string(data) != body {
			t.Errorf("%q: %q, %v", body, data, err)
		}
	}
}
