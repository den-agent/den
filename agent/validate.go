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

// Tool input is checked with a full JSON Schema validator. The validator's
// errors already come with readable text ("missing property 'id'", "value
// must be one of 'a', 'b'"), so no cases are hand-written here. Each
// problem is the validator's text, labeled with the field it applies to.

var english = message.NewPrinter(language.English)

// maxProblems is the most problems listed in one result.
const maxProblems = 5

// inputSchema is a compiled tool schema plus the order of its top-level
// properties. The order is used to list problems in the same order the
// model sees the fields in the schema.
type inputSchema struct {
	schema *jsonschema.Schema
	order  map[string]int
}

func compileInput(name string, schema []byte) (*inputSchema, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schema))
	if err != nil {
		return nil, err
	}
	c := jsonschema.NewCompiler()
	url := "tool:" + name
	if err = c.AddResource(url, doc); err != nil {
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
	if _, err := dec.Token(); err != nil { // {
		return order
	}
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

// Schema checks JSON against a JSON Schema and describes any problems in
// the same words used for a tool call's input. That way a tool reached some
// other way (such as a command in the sandbox) looks the same to the model
// as a native tool.
type Schema struct{ s *inputSchema }

// CompileSchema compiles schema. name is only used to label it in errors.
func CompileSchema(name string, schema []byte) (*Schema, error) {
	s, err := compileInput(name, schema)
	if err != nil {
		return nil, err
	}
	return &Schema{s}, nil
}

// CheckInput checks input against the input schema of tool. If it does not
// match, it returns the message the model sees: "invalid input for <tool>:
// <problems>". If it matches, it returns "". input must be a JSON object; a
// nil Schema accepts any object.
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

// CheckValue returns every problem with the JSON value v against the
// schema, or "" if it matches. Unlike an input, v may be any JSON value,
// not just an object.
func (s *Schema) CheckValue(v string) string {
	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(v))
	if err != nil {
		return msgNotJSON
	}
	return problems(s.s, doc)
}

// check returns every problem with input against s, worded for the model,
// or "" if it matches. A nil schema accepts any object.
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

// problems returns every problem with the decoded value v against s, or ""
// if there are none.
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
	// Problems with a field are listed in schema order. Problems with the
	// object as a whole (missing or extra properties) come last.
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
