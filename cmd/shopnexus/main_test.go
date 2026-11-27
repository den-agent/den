package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fake is the server as the broker reaches it: the operation list, and an
// echo of each call.
func fake(t *testing.T) *http.Client {
	t.Helper()
	ops := []Operation{
		{Name: "getAccount", Method: "GET", Path: "/v1/console/accounts/{id}", Summary: "One account",
			Parameters: []Parameter{{Name: "id", In: "path", Required: true}, {Name: "fields", In: "query"}}},
		{Name: "suspendAccount", Method: "POST", Path: "/v1/console/accounts/{id}/suspend", Summary: "Suspend an account", Approval: true,
			Parameters: []Parameter{{Name: "id", In: "path", Required: true}}, Body: json.RawMessage(`{"type":"object","properties":{"reason":{"type":"string"}}}`)},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == operationsPath {
			json.NewEncoder(w).Encode(map[string]any{"operations": ops})
			return
		}
		if strings.HasSuffix(r.URL.Path, "/missing") {
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, `{"error":{"code":"account_not_found"}}`)
			return
		}
		body, _ := io.ReadAll(r.Body)
		if r.Method == "POST" {
			w.WriteHeader(http.StatusAccepted)
		}
		json.NewEncoder(w).Encode(map[string]string{"method": r.Method, "uri": r.URL.RequestURI(), "body": string(body)})
	}))
	t.Cleanup(srv.Close)
	c := srv.Client()
	c.Transport = rewrite{srv.URL}
	return c
}

// rewrite sends the CLI's http://shopnexus requests to the test server.
type rewrite struct{ base string }

func (r rewrite) RoundTrip(req *http.Request) (*http.Response, error) {
	req.URL.Scheme, req.URL.Host = "http", strings.TrimPrefix(r.base, "http://")
	return http.DefaultTransport.RoundTrip(req)
}

func TestCLI(t *testing.T) {
	c := fake(t)
	for _, tc := range []struct {
		args []string
		want string // in stdout, or in the error
	}{
		{nil, "suspendAccount  [approval] Suspend an account"},
		{[]string{"help", "suspendAccount"}, "POST /v1/console/accounts/{id}/suspend"},
		{[]string{"getAccount", "id=a 1", "fields=x"}, `"uri":"/v1/console/accounts/a%201?fields=x"`},
		{[]string{"suspendAccount", "id=a1", "--body", `{"reason":"scam"}`}, `"body":"{\"reason\":\"scam\"}"`},
		{[]string{"suspendAccount", "id=a1"}, `"body":"{}"`},
		{[]string{"getAccount"}, "getAccount needs id"},
		{[]string{"getAccount", "id=1", "nope=2"}, `has no parameter "nope"`},
		{[]string{"getAccount", "id=missing"}, "404 Not Found: {\"error\":{\"code\":\"account_not_found\"}}"},
		{[]string{"deleteEverything"}, `no command "deleteEverything"`},
	} {
		var out bytes.Buffer
		err := run(tc.args, &out, c)
		got := out.String()
		if err != nil {
			got = err.Error()
		}
		if !strings.Contains(got, tc.want) {
			t.Errorf("%q:\n%s\nwant %q", tc.args, got, tc.want)
		}
	}
}
