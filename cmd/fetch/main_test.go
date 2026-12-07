package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

const article = `<!doctype html><html><head><title>Rate limits | Acme docs</title>
<style>.nav{color:red}</style><script>window.track = function(){}</script></head>
<body><nav class="nav"><a href="/">Home</a> <a href="/pricing">Pricing</a> <a href="/blog">Blog</a></nav>
<header><div class="menu">Products Solutions Developers Company</div></header>
<main><article><h1>Rate limits</h1>
<p>Every API key may send at most <strong>1,250 requests a minute</strong>. Requests over the limit get a 429 with a Retry-After header, in seconds.</p>
<p>Limits are counted per key, not per account. A key used from several servers shares one budget, so spread the load across keys if one is not enough.</p>
<h2>Bursts</h2>
<p>A burst of up to 200 requests in one second is allowed once a minute. See <a href="/docs/errors">the errors page</a> for the body of a 429.</p>
<ul><li>Search: 300 a minute</li><li>Exports: 10 a minute</li></ul>
<table><thead><tr><th>Plan</th><th>Keys</th></tr></thead><tbody><tr><td>Team</td><td>5</td></tr></tbody></table>
</article></main>
<footer>© Acme. <a href="/privacy">Privacy</a> <a href="/terms">Terms</a></footer></body></html>`

func serve(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/docs/limits":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(article))
		case "/api/rates":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"VND": 25413.72}`))
		case "/files/report.pdf":
			w.Header().Set("Content-Type", "application/pdf")
			_, _ = w.Write([]byte("%PDF-1.7\x00\x01binary"))
		case "/latin1":
			w.Header().Set("Content-Type", "text/plain; charset=iso-8859-1")
			_, _ = w.Write([]byte("caf\xe9"))
		default:
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("<html><body><h1>Not found</h1></body></html>"))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func fetch(t *testing.T, args ...string) (code int, out, errOut string) {
	t.Helper()
	var o, e bytes.Buffer
	code = run(context.Background(), args, &o, &e, http.DefaultClient)
	return code, o.String(), e.String()
}

// F-EGR-04 4.
func TestPage(t *testing.T) {
	srv := serve(t)
	code, out, _ := fetch(t, srv.URL+"/docs/limits")
	if code != 0 {
		t.Fatal(code)
	}
	for _, want := range []string{"# Rate limits", srv.URL + "/docs/limits\n", "**1,250 requests a minute**", "## Bursts", "- Search: 300 a minute", "| Team | 5    |", "(" + srv.URL + "/docs/errors)"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	for _, not := range []string{"window.track", "color:red", "Products Solutions", "Privacy"} {
		if strings.Contains(out, not) {
			t.Errorf("kept %q in\n%s", not, out)
		}
	}
	_, raw, _ := fetch(t, "-raw", srv.URL+"/docs/limits")
	if raw != article {
		t.Error("-raw changed the page")
	}
}

// F-EGR-04 A2, A3, A4.
func TestOtherTypes(t *testing.T) {
	srv := serve(t)
	t.Chdir(t.TempDir())
	if _, out, _ := fetch(t, srv.URL+"/api/rates"); out != `{"VND": 25413.72}` {
		t.Errorf("json: %q", out)
	}
	if _, out, _ := fetch(t, srv.URL+"/latin1"); out != "café" {
		t.Errorf("latin1: %q", out)
	}
	_, out, _ := fetch(t, srv.URL+"/files/report.pdf")
	if out != "saved 16 bytes (application/pdf) to report.pdf\n" {
		t.Errorf("pdf: %q", out)
	}
	_, out, _ = fetch(t, srv.URL+"/files/report.pdf")
	if !strings.HasSuffix(out, "to report-2.pdf\n") {
		t.Errorf("second pdf: %q", out)
	}
	if data, _ := os.ReadFile("report.pdf"); !bytes.HasPrefix(data, []byte("%PDF")) {
		t.Errorf("saved %q", data)
	}
	_, out, _ = fetch(t, "-o", "page.html", srv.URL+"/docs/limits")
	if data, _ := os.ReadFile("page.html"); string(data) != article || !strings.Contains(out, "(text/html) to page.html") {
		t.Errorf("-o: %q", out)
	}
}

// F-EGR-04 E1, E2, E4.
func TestFailures(t *testing.T) {
	srv := serve(t)
	code, out, errOut := fetch(t, srv.URL+"/missing")
	if code != 1 || !strings.Contains(errOut, "the server answered 404 Not Found") || !strings.Contains(out, "Not found") {
		t.Errorf("404: %d %q %q", code, out, errOut)
	}
	if code, _, errOut := fetch(t, "ftp://example.com/x"); code != 2 || !strings.Contains(errOut, "not an http or https URL") {
		t.Errorf("ftp: %d %q", code, errOut)
	}
	if code, _, _ := fetch(t); code != 2 {
		t.Errorf("no url: %d", code)
	}
}

// F-EGR-04 E3, E5.
func TestRequestFails(t *testing.T) {
	srv := serve(t)
	t.Chdir(t.TempDir())
	dead := httptest.NewServer(http.NotFoundHandler())
	gone := dead.URL
	dead.Close()
	if code, _, errOut := fetch(t, gone+"/x"); code != 1 || !strings.HasPrefix(errOut, "fetch:") {
		t.Errorf("no server: %d %q", code, errOut)
	}
	if code, _, errOut := fetch(t, "-o", "no/such/dir/page.html", srv.URL+"/docs/limits"); code != 1 || !strings.HasPrefix(errOut, "fetch:") {
		t.Errorf("cannot save: %d %q", code, errOut)
	}
}
