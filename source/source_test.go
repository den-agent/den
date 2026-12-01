package source

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

const operations = `{"operations": [
 {"name": "listOrders", "method": "GET", "path": "/v1/orders", "summary": "List orders.", "approval": false,
  "parameters": [{"name": "status", "in": "query", "required": false, "description": "Only these.", "schema": {"type": "array", "items": {"type": "string"}}},
                 {"name": "limit", "in": "query", "required": false, "schema": {"type": "integer"}}],
  "output": {"type": "object", "required": ["orders"], "properties": {"orders": {"type": "array"}, "next": {"type": ["string", "null"]}}}},
 {"name": "replyTicket", "method": "POST", "path": "/v1/tickets/{id}/replies", "summary": "Reply to a ticket.", "approval": true,
  "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "string"}}],
  "body": {"type": "object", "required": ["text"], "additionalProperties": false, "properties": {"text": {"type": "string"}, "notify": {"type": "boolean"}}}},
 {"name": "putTags", "method": "PUT", "path": "/v1/tags", "summary": "Set the tags.", "approval": true, "parameters": [],
  "body": {"type": "array", "items": {"type": "string"}}}
]}`

type seen struct {
	method, uri, body string
	header            http.Header
}

func api(t *testing.T) (*HTTP, *seen) {
	t.Helper()
	var got seen
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/list" {
			io.WriteString(w, operations)
			return
		}
		body, _ := io.ReadAll(r.Body)
		got = seen{r.Method, r.URL.RequestURI(), string(body), r.Header.Clone()}
		if r.URL.Path == "/api/v1/tags" {
			http.Error(w, `{"error":"no tags here"}`, http.StatusUnprocessableEntity)
			return
		}
		io.WriteString(w, `{"orders": []}`+"\n")
	}))
	t.Cleanup(srv.Close)
	base, _ := url.Parse(srv.URL + "/api/")
	o := &HTTP{Base: base, List: Catalog("/list"), Header: http.Header{"Authorization": {"Bearer t"}}}
	return o, &got
}

func TestCatalogTools(t *testing.T) {
	o, _ := api(t)
	list, err := o.Tools(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	lines := make([]string, 0, len(list))
	for _, tool := range list {
		lines = append(lines, Line(tool))
	}
	want := []string{
		"listOrders status?[] limit? → {orders[], next?}: List orders.",
		"putTags body[]: [approval] Set the tags.",
		"replyTicket id text notify?: [approval] Reply to a ticket.",
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Fatalf("lines:\n%s\nwant:\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
	// Parameters come first, in order, then the body's fields. The body's
	// additionalProperties: false makes the input closed, as it is for an
	// operation with no body. A parameter keeps its description.
	reply := string(list[2].InputSchema)
	if want := `{"type":"object","properties":{"id":{"type":"string"},"text":{"type":"string"},"notify":{"type":"boolean"}},"required":["id","text"],"additionalProperties":false}`; reply != want {
		t.Fatalf("replyTicket input\n%s\nwant\n%s", reply, want)
	}
	if !strings.Contains(string(list[0].InputSchema), `"description":"Only these."`) || !strings.HasSuffix(string(list[0].InputSchema), `"additionalProperties":false}`) {
		t.Fatalf("listOrders input %s", list[0].InputSchema)
	}
}

func TestHTTPCall(t *testing.T) {
	o, got := api(t)
	if _, err := o.Tools(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	res, err := o.Call(ctx, "listOrders", json.RawMessage(`{"status": ["open", "paid"], "limit": 5}`))
	if err != nil || string(res.JSON) != `{"orders": []}` || res.Pending {
		t.Fatalf("result %+v, %v", res, err)
	}
	if got.method != "GET" || got.uri != "/api/v1/orders?limit=5&status=open&status=paid" || got.body != "" || got.header.Get("Authorization") != "Bearer t" {
		t.Fatalf("request %+v", got)
	}

	if _, err = o.Call(ctx, "replyTicket", json.RawMessage(`{"id": "T 1/2", "text": "hi", "notify": true}`)); err != nil {
		t.Fatal(err)
	}
	if got.method != "POST" || got.uri != "/api/v1/tickets/T%201%2F2/replies" || got.body != `{"notify":true,"text":"hi"}` || got.header.Get("Content-Type") != "application/json" {
		t.Fatalf("request %+v", got)
	}

	// A path parameter of ".." would reach another operation.
	for _, id := range []string{"..", "."} {
		got.uri = ""
		if _, err = o.Call(ctx, "replyTicket", json.RawMessage(`{"id": "`+id+`", "text": "hi"}`)); err == nil || got.uri != "" {
			t.Fatalf("id %q: sent %q, %v", id, got.uri, err)
		}
	}

	// A body that is not an object is passed as the body field. An error
	// response becomes the error, starting with the status.
	_, err = o.Call(ctx, "putTags", json.RawMessage(`{"body": ["a", "b"]}`))
	var se *StatusError
	if got.body != `["a", "b"]` || !errors.As(err, &se) || se.Code != 422 || err.Error() != `422 Unprocessable Entity: {"error":"no tags here"}` {
		t.Fatalf("body %q, error %v", got.body, err)
	}
}

func TestHTTPStatus(t *testing.T) {
	for code, want := range map[int]struct {
		pending bool
		err     string
	}{
		200: {}, 201: {}, 204: {},
		202: {pending: true},
		403: {err: "403 Forbidden: why"},
		409: {err: "409 Conflict: why"},
		599: {err: "599: why"},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/catalog" {
				w.Write([]byte(`{"operations":[{"name":"x","method":"POST","path":"/x"}]}`))
				return
			}
			w.WriteHeader(code)
			if code >= 300 {
				w.Write([]byte("why"))
			}
		}))
		base, _ := url.Parse(srv.URL)
		o := &HTTP{Base: base, List: Catalog("/catalog")}
		if _, err := o.Tools(context.Background()); err != nil {
			t.Fatal(err)
		}
		res, err := o.Call(context.Background(), "x", json.RawMessage(`{}`))
		srv.Close()
		if fmt.Sprint(err) != cmp.Or(want.err, "<nil>") || res.Pending != want.pending {
			t.Errorf("%d: pending %v, error %v; want %+v", code, res.Pending, err, want)
		}
	}
}

func TestCollision(t *testing.T) {
	_, _, err := toTool(Operation{
		Name: "x", Method: "POST", Path: "/x/{id}",
		Parameters: []Parameter{{Name: "id", In: "path", Required: true}},
		Body:       json.RawMessage(`{"type": "object", "properties": {"id": {"type": "string"}}}`),
	})
	if err == nil || !strings.Contains(err.Error(), "id is both a parameter and a body field") {
		t.Fatalf("error %v", err)
	}
}

func TestShape(t *testing.T) {
	for schema, want := range map[string]string{
		``:                   "",
		`{"type": "array"}`:  "[]",
		`{"type": "string"}`: "string",
		`{"type": "object", "required": ["a"], "properties": {"a": {"type": "object"}, "b": {"type": "integer"}}}`: "{a{}, b?}",
	} {
		if got := Shape(json.RawMessage(schema)); got != want {
			t.Errorf("Shape(%s) = %q, want %q", schema, got, want)
		}
	}
}

func TestHint(t *testing.T) {
	for schema, want := range map[string]string{
		`{"type":"string","enum":["open","resolved"]}`:                     "=open|resolved",
		`{"type":["string","null"],"enum":["a",null]}`:                     "=a",
		`{"type":"integer","minimum":1,"maximum":50}`:                      "=1..50",
		`{"type":"integer","exclusiveMinimum":0}`:                          "=1..",
		`{"type":"number","maximum":0.5}`:                                  "=..0.5",
		`{"type":"array","items":{"type":"string","enum":["new","sale"]}}`: "[]=new|sale",
		`{"type":"object","properties":{"a":{}}}`:                          "{}",
		`{"const":"x"}`: "=x",
		`{"type":"string","enum":["a","b","c","d","e","f","g","h","i"]}`: "",
		`{"type":"string","minLength":1}`:                                "",
	} {
		if got := hint(json.RawMessage(schema)); got != want {
			t.Errorf("%s: got %q, want %q", schema, got, want)
		}
	}
}
