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
func Line(t Tool) string { return LineTo(t, MaxShapeDepth) }

// LineTo is Line with the result's shape to depth levels of braces, 1 for
// its top-level fields alone.
func LineTo(t Tool, depth int) string {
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
	if s := ShapeTo(t.OutputSchema, depth); s != "" {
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

// MaxShapeDepth is how many levels of braces a result's shape shows at
// most, and maxShape the most bytes it may take: past them it shows one
// level fewer, down to the top level alone (R-CALL-14).
const (
	MaxShapeDepth = 3
	maxShape      = 600
)

// Shape returns a short outline of a result schema. It lists an object's
// fields, with [] after an array field, {} after an object field, and ?
// after an optional field. The fields of an object, or of a list's
// objects, follow in braces, to maxShapeDepth levels. It returns "" if
// there is no schema.
//
//	{orders[]{id, total, lines[]{sku, qty}}, next_cursor?}
//
// A result that may take one of several shapes (anyOf) shows each, with |
// between them. Where a field's own fields are shown, the shapes it may
// take are merged: null is left out, and objects show every field any of
// them has, ? on a field that one of them lacks.
func Shape(schema json.RawMessage) string { return ShapeTo(schema, MaxShapeDepth) }

// ShapeTo is Shape to at most depth levels of braces.
func ShapeTo(schema json.RawMessage, depth int) string {
	if len(bytes.TrimSpace(schema)) == 0 {
		return ""
	}
	for ; depth > 1; depth-- {
		if s := shapeAt(schema, depth); len(s) <= maxShape {
			return s
		}
	}
	return shapeAt(schema, 1)
}

// shapeAt is Shape with depth levels of fields.
func shapeAt(schema json.RawMessage, depth int) string {
	var alt struct {
		AnyOf []json.RawMessage `json:"anyOf"`
	}
	if json.Unmarshal(schema, &alt) == nil && len(alt.AnyOf) > 0 {
		shapes := make([]string, 0, len(alt.AnyOf))
		for _, s := range alt.AnyOf {
			shapes = append(shapes, shapeAt(s, depth))
		}
		return strings.Join(shapes, " | ")
	}
	o := parse(schema)
	switch {
	case o.typ == typeArray:
		return "[]" + items(o.items, depth-1)
	case len(o.props) == 0:
		return cmp.Or(o.typ, "any")
	}
	return fields(o, depth-1)
}

// fields is an object's fields in braces; depth is how many levels of
// their own fields they show.
func fields(o object, depth int) string {
	parts := make([]string, 0, len(o.props))
	for _, p := range o.props {
		part := p.name
		f := parse(p.schema)
		if depth > 0 {
			f = merged(p.schema)
		}
		switch f.typ {
		case typeArray:
			part += "[]" + items(f.items, depth)
		case typeObject:
			if depth > 0 && len(f.props) > 0 {
				part += fields(f, depth-1)
			} else {
				part += "{}"
			}
		default:
		}
		if !slices.Contains(o.required, p.name) {
			part += "?"
		}
		parts = append(parts, part)
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

// items is what follows a list's [] for the schema of its items: their
// fields while depth is above 0, [] for a list of lists.
func items(schema json.RawMessage, depth int) string {
	if depth <= 0 {
		return ""
	}
	f := merged(schema)
	switch {
	case f.typ == typeArray:
		return "[]" + items(f.items, depth)
	case f.typ == typeObject && len(f.props) > 0:
		return fields(f, depth-1)
	}
	return ""
}

// merged reads a schema that may take one of several shapes (anyOf or
// oneOf) as one: null is left out, one shape left is that shape, objects
// become one object with every field of any of them (required only where
// all require it), and lists one list of their items' merged shapes.
// Shapes of different types merge to a field with no type.
func merged(schema json.RawMessage) object {
	var alt struct {
		AnyOf []json.RawMessage `json:"anyOf"`
		OneOf []json.RawMessage `json:"oneOf"`
	}
	if json.Unmarshal(schema, &alt) != nil {
		return object{}
	}
	var shapes []object
	for _, s := range append(alt.AnyOf, alt.OneOf...) {
		if o := merged(s); o.typ != "null" {
			shapes = append(shapes, o)
		}
	}
	if len(shapes) == 0 {
		return parse(schema)
	}
	if len(shapes) == 1 {
		return shapes[0]
	}
	out := object{typ: shapes[0].typ}
	for _, o := range shapes[1:] {
		if o.typ != out.typ {
			return object{}
		}
	}
	switch out.typ {
	case typeArray:
		var each []json.RawMessage
		for _, o := range shapes {
			if len(o.items) > 0 {
				each = append(each, o.items)
			}
		}
		out.items = anyOf(each)
	case typeObject:
		var names []string
		byName := map[string][]json.RawMessage{}
		for _, o := range shapes {
			for _, p := range o.props {
				if _, ok := byName[p.name]; !ok {
					names = append(names, p.name)
				}
				byName[p.name] = append(byName[p.name], p.schema)
			}
		}
		for _, name := range names {
			out.props = append(out.props, prop{name, anyOf(byName[name])})
			if !slices.ContainsFunc(shapes, func(o object) bool { return !slices.Contains(o.required, name) }) {
				out.required = append(out.required, name)
			}
		}
	default: // a scalar: its type is the shape
	}
	return out
}

// anyOf is a schema that takes any of schemas: the one schema when there
// is one.
func anyOf(schemas []json.RawMessage) json.RawMessage {
	if len(schemas) == 1 {
		return schemas[0]
	}
	data, _ := json.Marshal(map[string][]json.RawMessage{"anyOf": schemas})
	return data
}

type prop struct {
	name   string
	schema json.RawMessage
}

type object struct {
	typ      string
	props    []prop // in schema order
	required []string
	items    json.RawMessage // a list's items
}

// parse reads the parts of a schema that Line needs. A type list such as
// ["string","null"] counts as its first type that is not null.
func parse(schema json.RawMessage) object {
	var raw struct {
		Type       json.RawMessage `json:"type"`
		Properties json.RawMessage `json:"properties"`
		Required   []string        `json:"required"`
		Items      json.RawMessage `json:"items"`
	}
	if json.Unmarshal(schema, &raw) != nil {
		return object{}
	}
	o := object{required: raw.Required, items: raw.Items}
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
