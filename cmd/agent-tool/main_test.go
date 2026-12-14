package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

const list = `{"tools": [{"name": "listOrders", "summary": "List orders.",
  "inputSchema": {"type": "object", "properties": {"status": {"type": "string"}, "limit": {"type": "integer"}, "paid": {"type": "boolean"}, "ids": {"type": "array"}}},
  "outputSchema": {"type": "object", "properties": {"orders": {"type": "array"}}}}]}`

// fake stands in for the broker. It lists one tool and echoes back a
// call's input.
func fake(t *testing.T) (c *http.Client, sent *[]string) {
	t.Helper()
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/sources/shopnexus":
			io.WriteString(w, list)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/sources/shopnexus/tools/listOrders":
			body, _ := io.ReadAll(r.Body)
			calls = append(calls, string(body))
			io.WriteString(w, `{"orders":[]}`)
		default:
			http.Error(w, "invalid input for x: field \"limit\": got string, want integer", http.StatusBadRequest)
		}
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	return &http.Client{Transport: rewrite{u}}, &calls
}

type rewrite struct{ to *url.URL }

func (r rewrite) RoundTrip(req *http.Request) (*http.Response, error) {
	req.URL.Scheme, req.URL.Host = r.to.Scheme, r.to.Host
	return http.DefaultTransport.RoundTrip(req)
}

// F-CALL-02 2.
func TestInput(t *testing.T) {
	for name, c := range map[string]struct {
		args  []string
		stdin string
		want  string
	}{
		"json":       {[]string{"listOrders", `{"limit": 5}`}, "", `{"limit": 5}`},
		"stdin":      {[]string{"listOrders"}, `{"status": "open"}`, `{"status": "open"}`},
		"nothing":    {[]string{"listOrders"}, "", `{}`},
		"fields":     {[]string{"listOrders", "status=open", "limit=5", "paid=true", `ids=["a"]`}, "", `{"status":"open","limit":5,"paid":true,"ids":["a"]}`},
		"not typed":  {[]string{"listOrders", "limit=five", "paid=yes", "other=1"}, "", `{"limit":"five","paid":"yes","other":"1"}`},
		"empty text": {[]string{"listOrders", "status="}, "", `{"status":""}`},
	} {
		c2, calls := fake(t)
		var stdin io.Reader
		if c.stdin != "" {
			stdin = strings.NewReader(c.stdin)
		}
		var out bytes.Buffer
		if err := run("shopnexus", c.args, stdin, &out, io.Discard, c2); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if len(*calls) != 1 || (*calls)[0] != c.want || out.String() != "{\"orders\":[]}\n" {
			t.Errorf("%s: sent %q, printed %q", name, *calls, out.String())
		}
	}
}

// F-CALL-02 E1, E2. F-CALL-08 E1, E3.
func TestInputErrors(t *testing.T) {
	for name, c := range map[string]struct {
		args []string
		want string
	}{
		"flag":        {[]string{"listOrders", "--limit", "5"}, `takes no option "--limit"`},
		"positional":  {[]string{"listOrders", "open"}, `"open" is not name=value`},
		"mixed":       {[]string{"listOrders", "limit=5", `{"a":1}`}, "not both"},
		"twice":       {[]string{"listOrders", "limit=5", "limit=6"}, "given twice"},
		"bad list":    {[]string{"listOrders", "ids=a,b"}, "field ids is a list"},
		"no tool":     {[]string{"help", "nope"}, `shopnexus has no tool "nope"; run shopnexus to list its tools`},
		"broker says": {[]string{"other"}, `invalid input for x: field "limit": got string, want integer`},
	} {
		c2, _ := fake(t)
		err := run("shopnexus", c.args, nil, io.Discard, io.Discard, c2)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", name, err, c.want)
		}
	}
	if err := run("agent-tool", nil, nil, io.Discard, io.Discard, nil); err == nil {
		t.Error("ran as agent-tool")
	}
	// Stdin from a pipe that holds nothing: the command before it printed
	// nothing, so no call goes out.
	c2, calls := fake(t)
	err := run("shopnexus", []string{"listOrders"}, strings.NewReader(" \n"), io.Discard, io.Discard, c2)
	if err == nil || err.Error() != "shopnexus listOrders got no input on stdin, so it was not called: the command before it in the pipe printed nothing" || len(*calls) != 0 {
		t.Errorf("empty stdin: %v, sent %q", err, *calls)
	}
}

// F-CALL-08 3, A1.
func TestListAndHelp(t *testing.T) {
	c, _ := fake(t)
	var out bytes.Buffer
	if err := run("shopnexus", nil, nil, &out, io.Discard, c); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out.String(), "listOrders {status?: string, limit?: number, paid?: boolean, ids?: any[]} → {orders?: any[]}: List orders.\n") {
		t.Fatalf("list:\n%s", out.String())
	}
	out.Reset()
	if err := run("shopnexus", []string{"help", "listOrders"}, nil, &out, io.Discard, c); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.HasPrefix(got, "shopnexus listOrders: List orders.\n\nInput, one JSON object (JSON Schema):\n{\n") || !strings.Contains(got, "\nResult (JSON Schema):\n{\n") {
		t.Fatalf("help:\n%s", got)
	}
}

// TestNotes checks what is written to stderr about a call's outcome when
// the result does not say it, and after it the values it hid and where
// its attachments are.
// F-CALL-02 8, A2, A3, A4, A5.
func TestNotes(t *testing.T) {
	for name, c := range map[string]struct {
		body, header, out, notes string
		hidden, attached         string
	}{
		"result":         {body: `{"orders":[]}`, out: "{\"orders\":[]}\n"},
		"empty":          {notes: "shopnexus listOrders: ok, no result\n"},
		"pending":        {header: "true", notes: "shopnexus listOrders: accepted, not finished yet\n"},
		"pending result": {body: `{"job":"J-1"}`, header: "true", out: "{\"job\":\"J-1\"}\n", notes: "shopnexus listOrders: accepted, not finished yet\n"},
		"hidden, attached": {
			body: `{"email":"a@example.com"}`, out: "{\"email\":\"a@example.com\"}\n",
			hidden: "[values hid: [hidden: EMAIL_1]]", attached: "[the result came with a file:\n/workspace/attachments/a.png, 2KB]",
			notes: "[values hid: [hidden: EMAIL_1]]\n[the result came with a file:\n/workspace/attachments/a.png, 2KB]\n",
		},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet {
				io.WriteString(w, list)
				return
			}
			if c.header != "" {
				w.Header().Set("Agent-Pending", c.header)
			}
			if c.hidden != "" {
				w.Header().Set("Agent-Hidden", url.PathEscape(c.hidden))
			}
			if c.attached != "" {
				w.Header().Set("Agent-Attached", url.PathEscape(c.attached))
			}
			io.WriteString(w, c.body)
		}))
		u, _ := url.Parse(srv.URL)
		var out, notes bytes.Buffer
		err := run("shopnexus", []string{"listOrders"}, nil, &out, &notes, &http.Client{Transport: rewrite{u}})
		srv.Close()
		if err != nil || out.String() != c.out || notes.String() != c.notes {
			t.Errorf("%s: printed %q, noted %q, error %v", name, out.String(), notes.String(), err)
		}
	}
}
