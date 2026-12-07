package fetch

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// F-FETCH-01 1, 2, 3, E1, E2, E3.
func TestCheck(t *testing.T) {
	origins := []string{"https://bucket.example.com/", "http://garage:3900"}
	for raw, want := range map[string]string{
		"https://bucket.example.com/a?X-Amz-Signature=x": "",
		"https://Bucket.Example.com/a":                   "",
		"http://garage:3900/b":                           "",
		"http://garage/b":                                "http://garage is not an origin this runtime fetches skills from (SKILLS_ORIGINS)",
		"https://bucket.example.com:8443/a":              "is not an origin",
		"http://bucket.example.com/a":                    "is not an origin",
		"https://user@bucket.example.com/a":              "not an http or https URL",
		"file:///etc/passwd":                             "not an http or https URL",
		"/a":                                             "not an http or https URL",
	} {
		got := Check(origins, raw, "skills", "SKILLS_ORIGINS")
		if want == "" && got != "" || want != "" && !strings.Contains(got, want) {
			t.Errorf("%s: %q, want %q", raw, got, want)
		}
	}
	if got := Check(nil, "https://bucket.example.com/a", "skills", "SKILLS_ORIGINS"); got != "this runtime fetches skills from no origin (SKILLS_ORIGINS)" {
		t.Errorf("no origins: %q", got)
	}
}

// A GET returns a 200's body, follows no redirect, and names the URL in
// its errors without the query.
// F-FETCH-02 1, 2, 3, E1, E2, E3.
func TestGet(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			_, _ = io.WriteString(w, "body")
		case "/moved":
			http.Redirect(w, r, "/ok", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	body, err := Get(t.Context(), srv.URL+"/ok?X-Amz-Signature=secret")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(body)
	_ = body.Close()
	if string(data) != "body" {
		t.Errorf("body %q", data)
	}
	for path, code := range map[string]int{"/moved": http.StatusFound, "/gone": http.StatusNotFound} {
		_, err := Get(t.Context(), srv.URL+path+"?X-Amz-Signature=secret")
		var status *StatusError
		if !errors.As(err, &status) || status.Code != code || strings.Contains(err.Error(), "secret") || !strings.Contains(err.Error(), srv.URL+path) {
			t.Errorf("%s: %v", path, err)
		}
	}
	if _, err := Get(t.Context(), "http://[::1"); err == nil || !strings.Contains(err.Error(), "does not parse") {
		t.Errorf("a URL that does not parse: %v", err)
	}
	dead := httptest.NewServer(http.NotFoundHandler())
	gone := dead.URL + "/x?X-Amz-Signature=secret"
	dead.Close()
	if _, err := Get(t.Context(), gone); err == nil || strings.Contains(err.Error(), "secret") || !strings.Contains(err.Error(), dead.URL+"/x") {
		t.Errorf("no server: %v", err)
	}
}

// A PUT sends the body's length and type, and any status but 2xx fails.
// F-FETCH-03 1, 2, E1, E2, E3.
func TestPut(t *testing.T) {
	var length int64
	var ctype string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		length, ctype = r.ContentLength, r.Header.Get("Content-Type")
		if r.URL.Path != "/ok" {
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer srv.Close()
	if err := Put(t.Context(), srv.URL+"/ok", strings.NewReader("abc"), 3, "application/zstd"); err != nil {
		t.Fatal(err)
	}
	if length != 3 || ctype != "application/zstd" {
		t.Errorf("the server got %d bytes of %q", length, ctype)
	}
	err := Put(t.Context(), srv.URL+"/no?X-Amz-Signature=secret", strings.NewReader("abc"), 3, "application/zstd")
	var status *StatusError
	if !errors.As(err, &status) || status.Code != http.StatusForbidden || strings.Contains(err.Error(), "secret") {
		t.Errorf("403: %v", err)
	}
	if err := Put(t.Context(), "http://[::1", strings.NewReader(""), 0, "x"); err == nil {
		t.Error("a URL that does not parse")
	}
	dead := httptest.NewServer(http.NotFoundHandler())
	dead.Close()
	if err := Put(t.Context(), dead.URL+"/x?X-Amz-Signature=secret", strings.NewReader("abc"), 3, "x"); err == nil || strings.Contains(err.Error(), "secret") {
		t.Errorf("no server: %v", err)
	}
}

// R-FETCH-01.
func TestShown(t *testing.T) {
	if got := Shown("https://u:p@bucket.example.com/a b?X-Amz-Signature=x#f"); got != "https://bucket.example.com/a%20b" {
		t.Errorf("%q", got)
	}
}
