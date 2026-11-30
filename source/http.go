package source

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// Operation is one REST operation: its path and query parameters, the
// schema of its JSON request body and the schema of its JSON response, with
// every reference already resolved. It is also the format of a Catalog.
type Operation struct {
	Name        string          `json:"name"`
	Method      string          `json:"method"`
	Path        string          `json:"path"` // uses {name} for a path parameter
	Summary     string          `json:"summary"`
	Description string          `json:"description,omitempty"`
	Approval    bool            `json:"approval"`
	Parameters  []Parameter     `json:"parameters"`
	Body        json.RawMessage `json:"body,omitempty"`
	Output      json.RawMessage `json:"output,omitempty"`
}

// Parameter is a path or query parameter of an Operation.
type Parameter struct {
	Name        string          `json:"name"`
	In          string          `json:"in"` // path or query
	Required    bool            `json:"required"`
	Description string          `json:"description,omitempty"`
	Schema      json.RawMessage `json:"schema,omitempty"`
}

// HTTP is a source whose tools are the REST operations of one API. The
// model gives a tool one input object. Its fields are the operation's
// parameters followed by the body's fields, so the model never has to split
// values between path, query and body. A body that is not an object with
// properties becomes a single field named body.
type HTTP struct {
	Client *http.Client // nil means http.DefaultClient
	Base   *url.URL     // the API's base URL; operation paths are relative to it
	Header http.Header  // added to every request; this is where credentials go
	// List gives the operations to offer, once per turn: a Catalog or an
	// OpenAPISpec.
	List Lister

	ops map[string]route
}

// Lister gives the operations an HTTP source offers.
type Lister interface {
	Operations(ctx context.Context, h *HTTP) ([]Operation, error)
}

// Catalog is the path, under the API's base URL, of a list of operations in
// den's own format: {"operations": [Operation, ...]}. It suits an API that
// decides per caller which operations to offer, since it is fetched with
// the source's headers on every turn.
type Catalog string

// Operations fetches the catalog.
func (c Catalog) Operations(ctx context.Context, h *HTTP) ([]Operation, error) {
	data, err := h.Get(ctx, string(c))
	if err != nil {
		return nil, err
	}
	var list struct {
		Operations []Operation `json:"operations"`
	}
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, err
	}
	return list.Operations, nil
}

// Get fetches a path under the API's base URL with the source's headers.
func (h *HTTP) Get(ctx context.Context, path string) ([]byte, error) {
	data, _, err := h.do(ctx, http.MethodGet, path, nil)
	return data, err
}

type route struct {
	op     Operation
	params map[string]Parameter
	merged bool // the body's fields are top-level input fields; otherwise the input's body field is the body
}

// Tools gets the operations from List and returns one tool per operation,
// sorted by name.
func (o *HTTP) Tools(ctx context.Context) ([]Tool, error) {
	if o.List == nil {
		return nil, errors.New("list the tools: the source has no List")
	}
	ops, err := o.List.Operations(ctx, o)
	if err != nil {
		return nil, fmt.Errorf("list the tools: %w", err)
	}
	o.ops = map[string]route{}
	var out []Tool
	for _, op := range ops {
		t, r, err := toTool(op)
		if err != nil {
			return nil, err
		}
		if _, dup := o.ops[op.Name]; dup {
			return nil, fmt.Errorf("two operations named %s", op.Name)
		}
		o.ops[op.Name] = r
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b Tool) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// toTool turns op into a tool with one input object, parameters first.
func toTool(op Operation) (Tool, route, error) {
	r := route{op: op, params: map[string]Parameter{}}
	var props []prop
	var required []string
	closed := true
	for _, p := range op.Parameters {
		if p.In != "path" && p.In != "query" {
			return Tool{}, route{}, fmt.Errorf("%s: parameter %s is in %s, not path or query", op.Name, p.Name, p.In)
		}
		r.params[p.Name] = p
		props = append(props, prop{p.Name, described(p.Schema, p.Description)})
		if p.Required || p.In == "path" {
			required = append(required, p.Name)
		}
	}
	if len(bytes.TrimSpace(op.Body)) > 0 {
		body := parse(op.Body)
		var extra struct {
			AdditionalProperties *bool `json:"additionalProperties"`
		}
		json.Unmarshal(op.Body, &extra)
		if body.typ == "object" && len(body.props) > 0 {
			r.merged = true
			for _, bp := range body.props {
				if _, taken := r.params[bp.name]; taken {
					return Tool{}, route{}, fmt.Errorf("%s: %s is both a parameter and a body field", op.Name, bp.name)
				}
				props = append(props, bp)
			}
			required = append(required, body.required...)
			closed = extra.AdditionalProperties != nil && !*extra.AdditionalProperties
		} else {
			if _, taken := r.params["body"]; taken {
				return Tool{}, route{}, fmt.Errorf("%s: body is both a parameter and the body", op.Name)
			}
			props = append(props, prop{"body", op.Body})
			required = append(required, "body")
		}
	}
	return Tool{
		Name: op.Name, Summary: op.Summary, Description: op.Description,
		InputSchema: objectSchema(props, required, closed), OutputSchema: op.Output, Approval: op.Approval,
	}, r, nil
}

// described returns schema with description added, unless it already has
// one.
func described(schema json.RawMessage, description string) json.RawMessage {
	if description == "" {
		return cmpRaw(schema)
	}
	var m map[string]any
	if json.Unmarshal(cmpRaw(schema), &m) != nil {
		return cmpRaw(schema)
	}
	if _, has := m["description"]; !has {
		m["description"] = description
	}
	out, _ := json.Marshal(m)
	return out
}

func cmpRaw(schema json.RawMessage) json.RawMessage {
	if len(bytes.TrimSpace(schema)) == 0 {
		return json.RawMessage(`{}`)
	}
	return schema
}

// objectSchema builds an object schema with props in the given order.
func objectSchema(props []prop, required []string, closed bool) json.RawMessage {
	var b bytes.Buffer
	b.WriteString(`{"type":"object","properties":{`)
	for i, p := range props {
		if i > 0 {
			b.WriteByte(',')
		}
		name, _ := json.Marshal(p.name)
		b.Write(name)
		b.WriteByte(':')
		var compact bytes.Buffer
		if json.Compact(&compact, p.schema) != nil {
			compact.Reset()
			compact.WriteString(`{}`)
		}
		b.Write(compact.Bytes())
	}
	b.WriteString(`}`)
	if len(required) > 0 {
		req, _ := json.Marshal(required)
		b.WriteString(`,"required":`)
		b.Write(req)
	}
	if closed {
		b.WriteString(`,"additionalProperties":false`)
	}
	b.WriteString(`}`)
	return b.Bytes()
}

// Call sends the operation's request, built from input, and returns the
// response body. A 202 is a pending result. Any status outside 2xx is a
// *StatusError.
func (o *HTTP) Call(ctx context.Context, tool string, input json.RawMessage) (Result, error) {
	r, ok := o.ops[tool]
	if !ok {
		return Result{}, fmt.Errorf("no tool %s", tool)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(input, &fields); err != nil {
		return Result{}, err
	}
	path := r.op.Path
	query := url.Values{}
	for name, p := range r.params {
		v, given := fields[name]
		if !given {
			continue
		}
		delete(fields, name)
		values, err := text(v)
		if err != nil {
			return Result{}, fmt.Errorf("%s: %w", name, err)
		}
		if p.In == "path" {
			if len(values) != 1 {
				return Result{}, fmt.Errorf("%s: a path parameter takes one value", name)
			}
			path = strings.ReplaceAll(path, "{"+name+"}", url.PathEscape(values[0]))
		} else {
			query[name] = values
		}
	}
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	var body []byte
	switch {
	case r.merged:
		body, _ = json.Marshal(fields)
	case len(bytes.TrimSpace(r.op.Body)) > 0:
		body = fields["body"]
	}
	data, status, err := o.do(ctx, r.op.Method, path, body)
	return Result{JSON: data, Pending: status == http.StatusAccepted}, err
}

// text converts a parameter's value to URL text. A string is used as is, a
// number or boolean as JSON writes it, and an array gives one value per
// item.
func text(v json.RawMessage) ([]string, error) {
	var list []json.RawMessage
	if json.Unmarshal(v, &list) == nil {
		var out []string
		for _, item := range list {
			s, err := scalar(item)
			if err != nil {
				return nil, err
			}
			out = append(out, s)
		}
		return out, nil
	}
	s, err := scalar(v)
	return []string{s}, err
}

func scalar(v json.RawMessage) (string, error) {
	var s string
	if json.Unmarshal(v, &s) == nil {
		return s, nil
	}
	var x any
	if json.Unmarshal(v, &x) != nil {
		return "", errors.New("not JSON")
	}
	switch x.(type) {
	case float64, bool:
		return string(bytes.TrimSpace(v)), nil
	}
	return "", errors.New("a parameter takes a string, a number, a boolean or a list of them")
}

// maxAnswer is the largest response body that is read.
const maxAnswer = 32 << 20

// do sends a request and returns the response body and status.
func (o *HTTP) do(ctx context.Context, method, path string, body []byte) (json.RawMessage, int, error) {
	// path is already escaped: parameters went through url.PathEscape and
	// the query through url.Values.
	u := strings.TrimSuffix(o.Base.String(), "/") + path
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return nil, 0, err
	}
	for k, vs := range o.Header {
		req.Header[k] = slices.Clone(vs)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	c := o.Client
	if c == nil {
		c = http.DefaultClient
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
	if err != nil {
		return nil, 0, err
	}
	if len(data) > maxAnswer {
		return nil, 0, fmt.Errorf("the answer is over %dMB", maxAnswer>>20)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, resp.StatusCode, &StatusError{Code: resp.StatusCode, Body: strings.TrimSpace(string(data))}
	}
	return bytes.TrimSpace(data), resp.StatusCode, nil
}

// StatusError is an HTTP response outside 2xx. The model sees what the
// status means in words, without HTTP's numbers, and then the body, which
// usually says why (ADR 0009):
//
//	conflict: {"message":"order is in state shipped"}
//
// The words are for HTTP only. Other sources have no such codes, so the
// model is not told about these words in the system prompt.
type StatusError struct {
	Code int
	Body string
}

func (e *StatusError) Error() string {
	if e.Body == "" {
		return statusWords(e.Code)
	}
	return statusWords(e.Code) + ": " + e.Body
}

// statusWords says what an HTTP error status means. A status not listed
// falls back to its class.
func statusWords(code int) string {
	switch code {
	case 400, 422:
		return "invalid input"
	case 401:
		return "not signed in"
	case 403:
		return "not allowed"
	case 404, 410:
		return "not found"
	case 405, 501:
		return "not supported"
	case 408, 504:
		return "timed out"
	case 409, 412:
		return "conflict"
	case 413:
		return "too large"
	case 429:
		return "rate limited, try later"
	case 500:
		return "internal error"
	case 502, 503:
		return "unavailable"
	}
	if code >= 500 {
		return "failed"
	}
	return "refused"
}
