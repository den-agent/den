// Package source lets the model use tools that run outside the sandbox.
//
// A deployment gives the runtime a set of tool sources. Each source becomes
// one command in the sandbox (agent-tool, from cmd/agent-tool, installed
// under the source's name), and the source's tools become that command's
// subcommands. The command talks to a broker outside the sandbox. The
// broker checks the input, calls the source with the source's own
// credentials, and checks the result. This way the sandbox holds no
// secrets and does not need to know how the source is reached.
//
// A tool has the same shape as an MCP tool, so a source can be an MCP
// server, an HTTP API described by an OpenAPI document or a Catalog (see
// HTTP), or Go code.
package source

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// The JSON Schema types and the OpenAPI parameter locations den reads.
const (
	typeObject = "object"
	typeArray  = "array"
	inPath     = "path"
	inQuery    = "query"
)

// Tool is one tool from a source, in the same shape as an MCP tool.
type Tool struct {
	Name        string `json:"name"`
	Summary     string `json:"summary"` // one line, for the tool list in the system prompt
	Description string `json:"description,omitempty"`
	// InputSchema is the JSON Schema of an object. Its properties are the
	// tool's fields, in the order the model sees them.
	InputSchema json.RawMessage `json:"inputSchema"`
	// OutputSchema, if set, is a schema that every result must match.
	OutputSchema json.RawMessage `json:"outputSchema,omitempty"`
	// Approval marks a tool whose call does not make the change itself but
	// asks a person to approve it. The deployment sets this, not the tool.
	Approval bool `json:"approval,omitempty"`
}

// Source is a set of tools and a way to call them. The runtime lists a
// source's tools once, when a turn starts.
type Source interface {
	// Tools lists the source's tools.
	Tools(ctx context.Context) ([]Tool, error)
	// Call runs tool with input, which has already been checked against
	// the tool's InputSchema. An error's text is shown to the model as is,
	// after secrets are redacted.
	Call(ctx context.Context, tool string, input json.RawMessage) (Result, error)
}

// Result is what a call that did not fail returns.
type Result struct {
	// JSON is the result, or empty if the tool returns nothing.
	JSON json.RawMessage
	// Pending marks a call the source accepted but has not finished, such
	// as an HTTP 202: what it asked for may still fail. The model is told
	// so (experiment 0009).
	Pending bool
}

// Line formats a tool as one line of a tool list. The line has its name,
// its fields (? marks an optional one), the shape of its result, whether it
// waits for approval, and its summary.
//
//	listOrders status? limit? → {orders[], next_cursor?}: List orders.
func Line(t Tool) string {
	var b strings.Builder
	b.WriteString(t.Name)
	o := parse(t.InputSchema)
	for _, p := range o.props {
		b.WriteString(" ")
		b.WriteString(p.name)
		if !slices.Contains(o.required, p.name) {
			b.WriteString("?")
		}
		b.WriteString(hint(p.schema))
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

// maxValues is the most values of an enum a tool's line lists; a longer
// enum is left to the tool's help.
const maxValues = 8

// hint is what a tool's line shows of a field's schema beyond its name:
// [] for a list and {} for an object, then =a|b for the values it takes or
// =1..50 for its range, so the model can get a call right the first time.
//
//	status=open|resolved  limit?=1..50  ids?[]  tags?[]=new|sale
func hint(schema json.RawMessage) string {
	var v struct {
		Type    json.RawMessage `json:"type"`
		Enum    []any           `json:"enum"`
		Const   any             `json:"const"`
		Minimum *float64        `json:"minimum"`
		Maximum *float64        `json:"maximum"`
		ExMin   *float64        `json:"exclusiveMinimum"`
		ExMax   *float64        `json:"exclusiveMaximum"`
		Items   json.RawMessage `json:"items"`
	}
	if json.Unmarshal(schema, &v) != nil {
		return ""
	}
	typ := parse(schema).typ
	switch typ {
	case typeArray:
		return "[]" + hint(v.Items)
	case typeObject:
		return "{}"
	}
	if v.Const != nil {
		v.Enum = []any{v.Const}
	}
	if len(v.Enum) > 0 {
		if len(v.Enum) > maxValues {
			return ""
		}
		var vals []string
		for _, e := range v.Enum {
			if e == nil {
				continue
			}
			vals = append(vals, fmt.Sprint(e))
		}
		return "=" + strings.Join(vals, "|")
	}
	lo, hi := v.Minimum, v.Maximum
	if typ == "integer" { // an exclusive bound of an integer is the next integer
		if v.ExMin != nil {
			n := *v.ExMin + 1
			lo = &n
		}
		if v.ExMax != nil {
			n := *v.ExMax - 1
			hi = &n
		}
	}
	if lo == nil && hi == nil {
		return ""
	}
	num := func(f *float64) string {
		if f == nil {
			return ""
		}
		return strconv.FormatFloat(*f, 'f', -1, 64)
	}
	return "=" + num(lo) + ".." + num(hi)
}

// Field is a top-level property of an object schema. Type is its JSON
// Schema type, or "" if the schema gives none. For a type list such as
// ["string","null"], Type is the first entry that is not null.
type Field struct {
	Name     string
	Type     string
	Required bool
}

// FieldsOf returns the top-level properties of an object schema, in order.
func FieldsOf(schema json.RawMessage) []Field {
	o := parse(schema)
	out := make([]Field, 0, len(o.props))
	for _, p := range o.props {
		out = append(out, Field{Name: p.name, Type: parse(p.schema).typ, Required: slices.Contains(o.required, p.name)})
	}
	return out
}

// Shape returns a short outline of a result schema. It lists an object's
// fields, with [] after an array field, {} after an object field, and ?
// after an optional field. It returns "" if there is no schema.
//
//	{orders[], next_cursor?}
//
// A result that may take one of several shapes (anyOf) shows each, with |
// between them.
func Shape(schema json.RawMessage) string {
	if len(bytes.TrimSpace(schema)) == 0 {
		return ""
	}
	var alt struct {
		AnyOf []json.RawMessage `json:"anyOf"`
	}
	if json.Unmarshal(schema, &alt) == nil && len(alt.AnyOf) > 0 {
		var shapes []string
		for _, s := range alt.AnyOf {
			shapes = append(shapes, Shape(s))
		}
		return strings.Join(shapes, " | ")
	}
	o := parse(schema)
	switch {
	case o.typ == typeArray:
		return "[]"
	case len(o.props) == 0:
		return cmp.Or(o.typ, "any")
	}
	var parts []string
	for _, p := range o.props {
		part := p.name
		switch parse(p.schema).typ {
		case typeArray:
			part += "[]"
		case typeObject:
			part += "{}"
		default:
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
	props    []prop // in schema order
	required []string
}

// parse reads the parts of a schema that Line needs. A type list such as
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
			o.typ = typeObject
		}
	}
	return o
}

// ordered returns a JSON object's members in the order they appear.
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
