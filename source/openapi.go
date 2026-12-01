package source

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// OpenAPISpec reads the operations from an OpenAPI 3 document, in JSON or
// YAML: one tool per operation, named by its operationId.
//
// An operation's tool takes its path and query parameters and the fields of
// its application/json request body. Header and cookie parameters are left
// to the source's Header. An operation whose body is not JSON is left out,
// since the model can only give JSON. The tool's result schema is that of
// the first 2xx application/json response.
//
// Local references (#/components/...) are resolved; a reference back into
// itself becomes {}, any value. A schema's properties come out in name
// order, not the document's. OpenAPI 3.0's nullable and boolean
// exclusiveMinimum and exclusiveMaximum become their JSON Schema forms.
//
// den holds no call for approval itself: x-den-approval: true on an
// operation only tells the model that the API does, so mark only the
// operations whose API really waits for a person.
type OpenAPISpec struct {
	// The document is Data, else the local file File, else Path fetched
	// under the API's base URL with the source's headers.
	Data []byte
	File string
	Path string
	// Include, when set, is the operationIds to offer; others are left out.
	Include []string
}

// Operations reads the document and returns its operations.
func (s OpenAPISpec) Operations(ctx context.Context, h *HTTP) ([]Operation, error) {
	data := s.Data
	var err error
	switch {
	case data != nil:
	case s.File != "":
		data, err = os.ReadFile(s.File)
	case s.Path != "":
		data, err = h.Get(ctx, s.Path)
	default:
		err = errors.New("OpenAPISpec has no Data, File or Path")
	}
	if err != nil {
		return nil, err
	}
	ops, err := ParseOpenAPI(data)
	if err != nil {
		return nil, err
	}
	if len(s.Include) == 0 {
		return ops, nil
	}
	var out []Operation
	for _, name := range s.Include {
		i := slices.IndexFunc(ops, func(op Operation) bool { return op.Name == name })
		if i < 0 {
			return nil, fmt.Errorf("the document has no operation %q", name)
		}
		out = append(out, ops[i])
	}
	return out, nil
}

var methods = []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"}

// ParseOpenAPI returns the operations of an OpenAPI 3 document.
func ParseOpenAPI(data []byte) ([]Operation, error) {
	var raw any
	if err := yaml.Unmarshal(data, &raw); err != nil { // YAML reads JSON too
		return nil, fmt.Errorf("openapi: %w", err)
	}
	doc, _ := stringKeys(raw).(map[string]any)
	version, _ := doc["openapi"].(string)
	if !strings.HasPrefix(version, "3.") {
		return nil, fmt.Errorf("openapi: want an OpenAPI 3 document, got version %q", version)
	}
	r := resolver{doc: doc, v30: strings.HasPrefix(version, "3.0")}
	paths, _ := doc["paths"].(map[string]any)
	var out []Operation
	for _, path := range slices.Sorted(maps.Keys(paths)) {
		item, _ := r.deref(paths[path]).(map[string]any)
		for _, m := range methods {
			op, ok := item[m].(map[string]any)
			if !ok {
				continue
			}
			o, ok, err := r.operation(path, m, item, op)
			if err != nil {
				return nil, err
			}
			if ok {
				out = append(out, o)
			}
		}
	}
	return out, nil
}

type resolver struct {
	doc map[string]any
	v30 bool
}

func (r resolver) operation(path, method string, item, op map[string]any) (Operation, bool, error) {
	name, _ := op["operationId"].(string)
	if name == "" {
		name = method + strings.Trim(nonWord.ReplaceAllString(path, "_"), "_")
	}
	o := Operation{Name: name, Method: strings.ToUpper(method), Path: path}
	o.Summary, _ = op["summary"].(string)
	o.Description, _ = op["description"].(string)
	if o.Summary == "" {
		o.Summary, o.Description = firstSentence(o.Description), ""
	}
	o.Approval, _ = op["x-den-approval"].(bool)

	// Path-level parameters apply unless the operation redefines them.
	params := map[string]Parameter{}
	var order []string
	for _, list := range []any{item["parameters"], op["parameters"]} {
		items, _ := list.([]any)
		for _, p := range items {
			pm, _ := r.deref(p).(map[string]any)
			in, _ := pm["in"].(string)
			pname, _ := pm["name"].(string)
			if in != inPath && in != inQuery {
				continue
			}
			if _, seen := params[pname]; !seen {
				order = append(order, pname)
			}
			required, _ := pm["required"].(bool)
			desc, _ := pm["description"].(string)
			schema, err := r.schema(pm["schema"])
			if err != nil {
				return Operation{}, false, fmt.Errorf("openapi: %s: parameter %s: %w", name, pname, err)
			}
			params[pname] = Parameter{Name: pname, In: in, Required: required, Description: desc, Schema: schema}
		}
	}
	for _, pname := range order {
		o.Parameters = append(o.Parameters, params[pname])
	}

	if rb, ok := r.deref(op["requestBody"]).(map[string]any); ok {
		media, found := jsonMedia(rb["content"])
		if !found {
			return Operation{}, false, nil
		}
		schema, err := r.schema(media["schema"])
		if err != nil {
			return Operation{}, false, fmt.Errorf("openapi: %s: request body: %w", name, err)
		}
		o.Body = schema
	}

	responses, _ := op["responses"].(map[string]any)
	codes := make([]string, 0, len(responses))
	for code := range responses {
		if strings.HasPrefix(code, "2") {
			codes = append(codes, code)
		}
	}
	slices.Sort(codes) // 200 before 201 before 2XX
	// The result is checked against every success response's schema: one,
	// or anyOf them when they differ. An empty body is not checked.
	var outputs []json.RawMessage
	for _, code := range codes {
		resp, _ := r.deref(responses[code]).(map[string]any)
		if media, found := jsonMedia(resp["content"]); found {
			schema, err := r.schema(media["schema"])
			if err != nil {
				return Operation{}, false, fmt.Errorf("openapi: %s: response %s: %w", name, code, err)
			}
			if !slices.ContainsFunc(outputs, func(s json.RawMessage) bool { return bytes.Equal(s, schema) }) {
				outputs = append(outputs, schema)
			}
		}
	}
	switch len(outputs) {
	case 0:
	case 1:
		o.Output = outputs[0]
	default:
		o.Output, _ = json.Marshal(map[string]any{"anyOf": outputs})
	}
	return o, true, nil
}

var nonWord = regexp.MustCompile(`[^A-Za-z0-9]+`)

func firstSentence(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, ". "); i >= 0 {
		return s[:i+1]
	}
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// jsonMedia is the application/json (or +json) entry of a content map.
func jsonMedia(content any) (map[string]any, bool) {
	c, _ := content.(map[string]any)
	if m, ok := c["application/json"].(map[string]any); ok {
		return m, true
	}
	for typ, m := range c {
		base, _, _ := strings.Cut(typ, ";")
		if base == "application/json" || strings.HasSuffix(base, "+json") {
			mm, _ := m.(map[string]any)
			return mm, true
		}
	}
	return nil, false
}

// deref follows a local $ref, once.
func (r resolver) deref(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	ref, ok := m["$ref"].(string)
	if !ok {
		return v
	}
	if target, err := r.lookup(ref); err == nil {
		return target
	}
	return v
}

func (r resolver) lookup(ref string) (any, error) {
	ptr, ok := strings.CutPrefix(ref, "#/")
	if !ok {
		return nil, fmt.Errorf("reference %q is not in this document", ref)
	}
	var cur any = r.doc
	for part := range strings.SplitSeq(ptr, "/") {
		part = strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("reference %q does not resolve", ref)
		}
		if cur, ok = m[part]; !ok {
			return nil, fmt.Errorf("reference %q does not resolve", ref)
		}
	}
	return cur, nil
}

// schema is a schema with its references inlined, as JSON.
func (r resolver) schema(v any) (json.RawMessage, error) {
	if v == nil {
		return nil, nil
	}
	out, err := r.inline(v, nil)
	if err != nil {
		return nil, err
	}
	return json.Marshal(out)
}

func (r resolver) inline(v any, path []string) (any, error) {
	switch x := v.(type) {
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			var err error
			if out[i], err = r.inline(item, path); err != nil {
				return nil, err
			}
		}
		return out, nil
	case map[string]any:
		if ref, ok := x["$ref"].(string); ok {
			if slices.Contains(path, ref) {
				return map[string]any{}, nil // a cycle: any value
			}
			target, err := r.lookup(ref)
			if err != nil {
				return nil, err
			}
			return r.inline(target, append(path, ref))
		}
		out := make(map[string]any, len(x))
		for k, item := range x {
			var err error
			if out[k], err = r.inline(item, path); err != nil {
				return nil, err
			}
		}
		if r.v30 {
			from30(out)
		}
		return out, nil
	}
	return v, nil
}

// from30 rewrites OpenAPI 3.0's schema keywords that JSON Schema reads
// differently.
func from30(s map[string]any) {
	if nullable, _ := s["nullable"].(bool); nullable {
		if t, ok := s["type"].(string); ok {
			s["type"] = []any{t, "null"}
		}
	}
	delete(s, "nullable")
	for bound, limit := range map[string]string{"exclusiveMinimum": "minimum", "exclusiveMaximum": "maximum"} {
		if on, ok := s[bound].(bool); ok {
			delete(s, bound)
			if v, has := s[limit]; on && has {
				s[bound] = v
				delete(s, limit)
			}
		}
	}
}

// stringKeys turns YAML's maps with non-string keys (a response code such
// as 200) into maps with string keys, as JSON has.
func stringKeys(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, item := range x {
			x[k] = stringKeys(item)
		}
		return x
	case map[any]any:
		out := make(map[string]any, len(x))
		for k, item := range x {
			out[fmt.Sprint(k)] = stringKeys(item)
		}
		return out
	case []any:
		for i, item := range x {
			x[i] = stringKeys(item)
		}
	default:
		// A scalar.
	}
	return v
}
