// Package source is the shape of the tools a caller gives a turn, and the
// text that describes them to the model.
//
// A turn names its tool sources, each with its tools. Each source becomes
// one command in the sandbox (agent-tool, from cmd/agent-tool, installed
// under the source's name), and its tools become that command's
// subcommands. The command talks to a broker outside the sandbox. The
// broker checks the input, hands the call to the caller, which runs it
// with its own rights, and checks the result (R-CALL-01).
//
// A tool has the same shape as an MCP tool.
package source

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// PathFormat is the format of a field that takes a file or a directory
// in the workspace (api.WorkspacePath, which this package cannot import).
const PathFormat = "workspace-path"

// toolName is what a tool's name may be: agent-tool takes it as a
// subcommand, and help is its own.
var toolName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]{0,63}$`)

// ValidName reports whether name can be a tool's name: letters, digits, _,
// . and -, starting with a letter, at most 64, and not help.
func ValidName(name string) bool { return toolName.MatchString(name) && name != "help" }

// The JSON Schema types den reads.
const (
	typeObject = "object"
	typeArray  = "array"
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
	// Background marks a tool whose result the model does not need to go
	// on, such as saving a note: a call returns at once, and its result
	// comes as a notice once the model has answered. The turn waits for
	// it, so the caller may take its time, such as to ask a person.
	Background bool `json:"background,omitempty"`
	// ReadOnly marks a tool that changes nothing, such as one that lists
	// or reads. A subagent the model starts with agent-run is offered only
	// these.
	ReadOnly bool `json:"readOnly,omitempty"`
}

// Line formats a tool as one line of a tool list. The line has its name,
// its fields (? marks an optional one), the shape of its result, and its
// summary.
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
	if t.Background {
		b.WriteString(" [background]")
	}
	b.WriteString(":")
	if s := strings.TrimSpace(t.Summary); s != "" {
		b.WriteString(" ")
		b.WriteString(s)
	}
	return b.String()
}

// maxValues is the most values of an enum a tool's line lists (R-CALL-14).
const maxValues = 8

// maxSafeInt is 2^53-1, JavaScript's Number.MAX_SAFE_INTEGER, which zod
// writes as an integer's bounds when none is given.
const maxSafeInt = 1<<53 - 1

// hint is what a tool's line shows of a field's schema beyond its name
// (R-CALL-14): [] for a list and {} for an object, then =a|b for the
// values it takes or =1..50 for its range. A field that takes a file or a
// directory in the workspace shows =path.
//
//	status=open|resolved  limit?=1..50  ids?[]  tags?[]=new|sale  name=path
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
		Format  string          `json:"format"`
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
	if v.Format == PathFormat && typ == "string" {
		return "=path"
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
	// A bound at or past the largest integer a float64 holds exactly is a
	// schema library's default for an integer, not a limit (R-CALL-14).
	if lo != nil && *lo <= -maxSafeInt {
		lo = nil
	}
	if hi != nil && *hi >= maxSafeInt {
		hi = nil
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
	Format   string // the schema's format, such as api.WorkspacePath
	Required bool
}

// FieldsOf returns the top-level properties of an object schema, in order.
func FieldsOf(schema json.RawMessage) []Field {
	o := parse(schema)
	out := make([]Field, 0, len(o.props))
	for _, p := range o.props {
		var f struct {
			Format string `json:"format"`
		}
		_ = json.Unmarshal(p.schema, &f)
		out = append(out, Field{Name: p.name, Type: parse(p.schema).typ, Format: f.Format, Required: slices.Contains(o.required, p.name)})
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
