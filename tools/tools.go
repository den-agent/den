// Package tools is how tools that run outside the sandbox reach the model.
// A deployment gives the runtime tool sources; each becomes one command in
// the sandbox (agent-tool, cmd/agent-tool, under the source's name), and
// its tools that command's subcommands. The command talks to the broker,
// which checks the input, calls the source with the source's credentials,
// and checks the result, so the sandbox holds no secret and knows no
// transport.
//
// A tool has the shape of an MCP tool, so a source can be an MCP server,
// an OpenAPI (see OpenAPI), or Go code.
package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// Tool is one tool of a source, in MCP's shape.
type Tool struct {
	Name        string `json:"name"`
	Summary     string `json:"summary"` // one line, for the list in the system prompt
	Description string `json:"description,omitempty"`
	// InputSchema is a JSON Schema of an object; its properties are the
	// tool's fields, in the order the model reads them.
	InputSchema json.RawMessage `json:"inputSchema"`
	// OutputSchema, when set, is what every result must match.
	OutputSchema json.RawMessage `json:"outputSchema,omitempty"`
	// Approval marks a tool whose call does not do the change but asks a
	// person to approve it. The deployment says so, not the tool.
	Approval bool `json:"approval,omitempty"`
}

// Source is a set of tools and the way to call them. The runtime lists its
// tools once, when a turn starts.
type Source interface {
	Tools(ctx context.Context) ([]Tool, error)
	// Call runs tool with input, which has passed its InputSchema. The
	// result is JSON, or empty when the tool returns nothing. An error's
	// text reaches the model word for word, after redaction.
	Call(ctx context.Context, tool string, input json.RawMessage) (json.RawMessage, error)
}

// Line is how a tool reads in a list: its name, its fields (? marks an
// optional one), what it returns, whether it waits for approval, and its
// summary.
//
//	listOrders status? limit? → {orders[], next_cursor?}: List orders.
func Line(t Tool) string {
	var b strings.Builder
	b.WriteString(t.Name)
	for _, f := range Fields(t.InputSchema) {
		b.WriteString(" ")
		b.WriteString(f)
	}
	if s := Shape(t.OutputSchema); s != "" {
		b.WriteString(" → ")
		b.WriteString(s)
	}
	b.WriteString(":")
	if t.Approval {
		b.WriteString(" [approval]")
	}
	if s := strings.TrimSpace(t.Summary); s != "" {
		b.WriteString(" ")
		b.WriteString(s)
	}
	return b.String()
}

// Fields are the top-level properties of an object schema, in order, ?
// after an optional one.
func Fields(schema json.RawMessage) []string {
	var out []string
	for _, f := range FieldsOf(schema) {
		if f.Required {
			out = append(out, f.Name)
		} else {
			out = append(out, f.Name+"?")
		}
	}
	return out
}

// Field is a top-level property of an object schema. Type is its JSON
// Schema type ("" when the schema names none); of a list such as
// ["string","null"], the first that is not null.
type Field struct {
	Name     string
	Type     string
	Required bool
}

// FieldsOf are the top-level properties of an object schema, in order.
func FieldsOf(schema json.RawMessage) []Field {
	var out []Field
	o := parse(schema)
	for _, p := range o.props {
		out = append(out, Field{Name: p.name, Type: parse(p.schema).typ, Required: slices.Contains(o.required, p.name)})
	}
	return out
}

// Shape is a short picture of a result schema: an object's fields, []
// after an array, {} after an object, ? after an optional field. It is ""
// for no schema.
//
//	{orders[], next_cursor?}
func Shape(schema json.RawMessage) string {
	if len(bytes.TrimSpace(schema)) == 0 {
		return ""
	}
	o := parse(schema)
	switch {
	case o.typ == "array":
		return "[]"
	case len(o.props) == 0:
		return cmpOr(o.typ, "any")
	}
	var parts []string
	for _, p := range o.props {
		part := p.name
		switch parse(p.schema).typ {
		case "array":
			part += "[]"
		case "object":
			part += "{}"
		}
		if !slices.Contains(o.required, p.name) {
			part += "?"
		}
		parts = append(parts, part)
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

type prop struct {
	name   string
	schema json.RawMessage
}

type object struct {
	typ      string
	props    []prop // in the schema's order
	required []string
}

// parse reads what Line needs of a schema. A type list such as
// ["string","null"] counts as its first type that is not null.
func parse(schema json.RawMessage) object {
	var raw struct {
		Type       json.RawMessage `json:"type"`
		Properties json.RawMessage `json:"properties"`
		Required   []string        `json:"required"`
	}
	if json.Unmarshal(schema, &raw) != nil {
		return object{}
	}
	o := object{required: raw.Required}
	var one string
	var many []string
	if json.Unmarshal(raw.Type, &one) == nil {
		o.typ = one
	} else if json.Unmarshal(raw.Type, &many) == nil {
		for _, t := range many {
			if t != "null" {
				o.typ = t
				break
			}
		}
	}
	if len(raw.Properties) > 0 {
		o.props = ordered(raw.Properties)
		if o.typ == "" {
			o.typ = "object"
		}
	}
	return o
}

// ordered reads a JSON object's members in their order.
func ordered(data json.RawMessage) []prop {
	dec := json.NewDecoder(bytes.NewReader(data))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil
	}
	var out []prop
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return out
		}
		var v json.RawMessage
		if dec.Decode(&v) != nil {
			return out
		}
		out = append(out, prop{fmt.Sprint(key), v})
	}
	return out
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
