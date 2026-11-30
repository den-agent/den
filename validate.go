package agent

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

// Input is checked with a full JSON Schema validator. Its error kinds carry
// their own wording ("missing property 'id'", "value must be one of 'a',
// 'b'"), so no case is written by hand here: every problem is that wording,
// placed at its field.

var english = message.NewPrinter(language.English)

// maxProblems caps how many problems one result lists.
const maxProblems = 5

// inputSchema is a compiled tool schema plus its top-level property order,
// which puts the problems in the order the model reads the schema.
type inputSchema struct {
	schema *jsonschema.Schema
	order  map[string]int
}

func compileSchema(name string, schema []byte) (*inputSchema, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schema))
	if err != nil {
		return nil, err
	}
	c := jsonschema.NewCompiler()
	url := "tool:" + name
	if err := c.AddResource(url, doc); err != nil {
		return nil, err
	}
	compiled, err := c.Compile(url)
	if err != nil {
		return nil, err
	}
	return &inputSchema{schema: compiled, order: propertyOrder(schema)}, nil
}

// propertyOrder maps each top-level property name to its position.
func propertyOrder(schema []byte) map[string]int {
	var top struct {
		Properties json.RawMessage `json:"properties"`
	}
	order := map[string]int{}
	if json.Unmarshal(schema, &top) != nil || len(top.Properties) == 0 {
		return order
	}
	dec := json.NewDecoder(bytes.NewReader(top.Properties))
	dec.Token() // {
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			break
		}
		order[fmt.Sprint(key)] = len(order)
		var skip json.RawMessage
		if dec.Decode(&skip) != nil {
			break
		}
	}
	return order
}

// Schema checks JSON against a JSON Schema and words what is wrong as a
// tool call's input problems are worded, so a tool reached another way (a
// command in the sandbox) reads the same to the model as a native one.
type Schema struct{ s *inputSchema }

// CompileSchema compiles schema; name only labels it in errors.
func CompileSchema(name string, schema []byte) (*Schema, error) {
	s, err := compileSchema(name, schema)
	if err != nil {
		return nil, err
	}
	return &Schema{s}, nil
}

// CheckInput returns what the model reads when input breaks the input
// schema of tool, "invalid input for <tool>: <problems>", or "" when it
// fits. Input must be a JSON object; a nil Schema accepts any object.
func (s *Schema) CheckInput(tool, input string) string {
	var is *inputSchema
	if s != nil {
		is = s.s
	}
	if problem := check(is, input); problem != "" {
		return msgInvalidInput(tool, problem)
	}
	return ""
}

// CheckValue returns every way the JSON value v breaks the schema, or ""
// when it fits. Unlike an input, v may be any JSON value.
func (s *Schema) CheckValue(v string) string {
	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(v))
	if err != nil {
		return msgNotJSON
	}
	return problems(s.s, doc)
}

// check returns every way input breaks schema, in words for the model, or
// "" when it fits. A nil schema accepts any object.
func check(s *inputSchema, input string) string {
	v, err := jsonschema.UnmarshalJSON(strings.NewReader(input))
	if err != nil {
		return msgNotJSONObject
	}
	if _, ok := v.(map[string]any); !ok {
		return msgNotJSONObject
	}
	return problems(s, v)
}

// problems is every way the decoded value v breaks s, or "".
func problems(s *inputSchema, v any) string {
	if s == nil {
		return ""
	}
	var ve *jsonschema.ValidationError
	if err := s.schema.Validate(v); !errors.As(err, &ve) {
		return ""
	}
	var leaves []*jsonschema.ValidationError
	var walk func(*jsonschema.ValidationError)
	walk = func(e *jsonschema.ValidationError) {
		if len(e.Causes) == 0 {
			leaves = append(leaves, e)
		}
		for _, c := range e.Causes {
			walk(c)
		}
	}
	walk(ve)
	// Problems at a field come in schema order; problems with the object
	// as a whole (missing or extra properties) come last.
	rank := func(e *jsonschema.ValidationError) int {
		if len(e.InstanceLocation) == 0 {
			return len(s.order) + 1
		}
		if i, ok := s.order[e.InstanceLocation[0]]; ok {
			return i
		}
		return len(s.order)
	}
	slices.SortStableFunc(leaves, func(a, b *jsonschema.ValidationError) int {
		if c := cmp.Compare(rank(a), rank(b)); c != 0 {
			return c
		}
		if c := cmp.Compare(strings.Join(a.InstanceLocation, "/"), strings.Join(b.InstanceLocation, "/")); c != 0 {
			return c
		}
		return cmp.Compare(a.ErrorKind.LocalizedString(english), b.ErrorKind.LocalizedString(english))
	})
	var problems []string
	for _, e := range leaves {
		problems = append(problems, msgSchemaProblem(fieldPath(e.InstanceLocation), e.ErrorKind.LocalizedString(english)))
	}
	if len(problems) > maxProblems {
		problems = append(problems[:maxProblems], fmt.Sprintf("%d more", len(problems)-maxProblems))
	}
	return strings.Join(problems, "; ")
}

// fieldPath turns a location like [items 1 id] into items[1].id.
func fieldPath(loc []string) string {
	var b strings.Builder
	for _, part := range loc {
		if _, err := strconv.Atoi(part); err == nil {
			fmt.Fprintf(&b, "[%s]", part)
			continue
		}
		if b.Len() > 0 {
			b.WriteByte('.')
		}
		b.WriteString(part)
	}
	return b.String()
}
