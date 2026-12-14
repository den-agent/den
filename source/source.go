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
	typeAny    = "any" // TypeScript's type for a schema that says nothing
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

// Line formats a tool as one line of a tool list: its name, its input and
// its result as TypeScript types, and its summary (R-CALL-14). Models read
// TypeScript types without a legend, at every level of nesting.
//
//	listOrders {status?: "open" | "paid", limit?: number} → {orders: {id: string}[]}: List orders.
func Line(t Tool) string { return LineTo(t, MaxTypeDepth, MaxTypeDepth) }

// LineTo is Line with its input and its result to so many levels of
// braces, 1 for their top-level fields alone; a result at 0 is not shown.
func LineTo(t Tool, inputDepth, resultDepth int) string {
	var b strings.Builder
	b.WriteString(t.Name)
	if len(parse(t.InputSchema).props) > 0 {
		b.WriteString(" ")
		b.WriteString(TypeTo(t.InputSchema, inputDepth))
	}
	if resultDepth > 0 {
		if s := TypeTo(t.OutputSchema, resultDepth); s != "" {
			b.WriteString(" → ")
			b.WriteString(s)
		}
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

// MaxTypeDepth is how many levels of braces a type shows at most, and
// maxType the most bytes it may take: past them it shows one level fewer,
// down to the top level alone (R-CALL-14).
const (
	MaxTypeDepth = 3
	maxType      = 1024
)

// maxValues is the most values of an enum a type lists; past them it
// shows the values' type (R-CALL-14).
const maxValues = 8

// maxSafeInt is 2^53-1, JavaScript's Number.MAX_SAFE_INTEGER, which zod
// writes as an integer's bounds when none is given.
const maxSafeInt = 1<<53 - 1

// Type returns a schema as a TypeScript type, to MaxTypeDepth levels of
// braces, or "" if there is no schema.
//
//	{questions: {prompt: string, suggestedAnswers?: {answer: string}[]}[]}
//	{type: "page_id", page_id: string} | {type: "workspace"}
func Type(schema json.RawMessage) string { return TypeTo(schema, MaxTypeDepth) }

// TypeTo is Type to at most depth levels of braces.
func TypeTo(schema json.RawMessage, depth int) string {
	if len(bytes.TrimSpace(schema)) == 0 {
		return ""
	}
	for ; depth > 1; depth-- {
		if s := typeAt(schema, depth); len(s) <= maxType {
			return s
		}
	}
	return typeAt(schema, 1)
}

// schemaParts are the parts of a schema that its type reads.
type schemaParts struct {
	Type                 json.RawMessage   `json:"type"`
	Enum                 []json.RawMessage `json:"enum"`
	Const                json.RawMessage   `json:"const"`
	AnyOf                []json.RawMessage `json:"anyOf"`
	OneOf                []json.RawMessage `json:"oneOf"`
	AllOf                []json.RawMessage `json:"allOf"`
	Items                json.RawMessage   `json:"items"`
	Properties           json.RawMessage   `json:"properties"`
	AdditionalProperties json.RawMessage   `json:"additionalProperties"`
	Format               string            `json:"format"`
	Minimum              *float64          `json:"minimum"`
	Maximum              *float64          `json:"maximum"`
	ExMin                *float64          `json:"exclusiveMinimum"`
	ExMax                *float64          `json:"exclusiveMaximum"`
}

// typeAt is a schema as a TypeScript type. An object below depth levels
// of braces is `object`; a list takes no level of its own. A string that
// names a file or a directory in the workspace is `path`, and a number's
// bounds follow it as a comment.
func typeAt(schema json.RawMessage, depth int) string {
	var s schemaParts
	if !isObject(schema) || json.Unmarshal(schema, &s) != nil {
		return typeAny
	}
	if alts := slices.Concat(s.AnyOf, s.OneOf); len(alts) > 0 {
		types := make([]string, 0, len(alts))
		for _, a := range alts {
			types = append(types, typeAt(a, depth))
		}
		return union(types)
	}
	if len(s.AllOf) > 0 {
		types := make([]string, 0, len(s.AllOf))
		for _, a := range s.AllOf {
			types = append(types, grouped(typeAt(a, depth)))
		}
		return strings.Join(types, " & ")
	}
	values := s.Enum
	if len(s.Const) > 0 {
		values = []json.RawMessage{s.Const}
	}
	if len(values) > 0 && len(values) <= maxValues {
		types := make([]string, 0, len(values))
		for _, v := range values {
			types = append(types, literal(v))
		}
		return union(types)
	}
	typs := typesOf(s)
	if len(typs) == 0 {
		return typeAny
	}
	types := make([]string, 0, len(typs))
	for _, typ := range typs {
		types = append(types, typeNamed(schema, s, typ, depth))
	}
	return union(types)
}

// typesOf returns the JSON Schema types a schema takes: its type or type
// list, else what its keywords imply.
func typesOf(s schemaParts) []string {
	var one string
	var many []string
	switch {
	case json.Unmarshal(s.Type, &one) == nil:
		return []string{one}
	case json.Unmarshal(s.Type, &many) == nil:
		return many
	case isObject(s.Properties):
		return []string{typeObject}
	case len(s.Items) > 0:
		return []string{typeArray}
	}
	return nil
}

// typeNamed is a schema as the TypeScript type for one of its JSON Schema
// types.
func typeNamed(schema json.RawMessage, s schemaParts, typ string, depth int) string {
	switch typ {
	case "string":
		if s.Format == PathFormat {
			return "path"
		}
		return "string"
	case "integer", "number":
		if r := rangeOf(s, typ); r != "" {
			return "number /* " + r + " */"
		}
		return "number"
	case typeArray:
		items := typeAny
		if isObject(s.Items) {
			items = typeAt(s.Items, depth)
		}
		return grouped(items) + "[]"
	case typeObject:
		return objectType(schema, s, depth)
	case "boolean", "null":
		return typ
	}
	return typeAny
}

// objectType is an object's fields in braces, or a record of what its
// extra fields take when it names none.
func objectType(schema json.RawMessage, s schemaParts, depth int) string {
	o := parse(schema)
	if len(o.props) == 0 {
		value := typeAny
		var extra map[string]json.RawMessage
		if json.Unmarshal(s.AdditionalProperties, &extra) == nil && len(extra) > 0 {
			value = typeAt(s.AdditionalProperties, depth)
		}
		return "Record<string, " + value + ">"
	}
	if depth <= 0 {
		return "object"
	}
	fields := make([]string, 0, len(o.props))
	for _, p := range o.props {
		optional := "?"
		if slices.Contains(o.required, p.name) {
			optional = ""
		}
		fields = append(fields, fieldName(p.name)+optional+": "+typeAt(p.schema, depth-1))
	}
	return "{" + strings.Join(fields, ", ") + "}"
}

// identifier is a field name TypeScript takes unquoted.
var identifier = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*$`)

// fieldName is a field's name, quoted where TypeScript needs it quoted.
func fieldName(name string) string {
	if identifier.MatchString(name) {
		return name
	}
	return literal(mustJSON(name))
}

// literal is a JSON value as a TypeScript literal: its JSON, with no
// escaping of HTML.
func literal(raw json.RawMessage) string {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return typeAny
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return strings.TrimSuffix(b.String(), "\n")
}

func mustJSON(v any) json.RawMessage {
	data, _ := json.Marshal(v)
	return data
}

// union is types joined as a union, each once.
func union(types []string) string {
	seen := map[string]bool{}
	out := types[:0:0]
	for _, t := range types {
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return strings.Join(out, " | ")
}

// grouped is a type in parentheses when it is a union or an intersection,
// so [] or & binds to all of it.
func grouped(t string) string {
	nest, quoted := 0, false
	for i := 0; i < len(t); i++ {
		c := t[i]
		switch {
		case quoted:
			switch c {
			case '\\':
				i++
			case '"':
				quoted = false
			default:
			}
		case c == '"':
			quoted = true
		case c == '{' || c == '(' || c == '<':
			nest++
		case c == '}' || c == ')' || c == '>':
			nest--
		case nest == 0 && (c == '|' || c == '&') && i > 0 && t[i-1] == ' ':
			return "(" + t + ")"
		default:
		}
	}
	return t
}

// rangeOf is a number's bounds as lo..hi, either side empty when open, or
// "" when it has none.
func rangeOf(s schemaParts, typ string) string {
	lo, hi := s.Minimum, s.Maximum
	if typ == "integer" { // an exclusive bound of an integer is the next integer
		if s.ExMin != nil {
			n := *s.ExMin + 1
			lo = &n
		}
		if s.ExMax != nil {
			n := *s.ExMax - 1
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
	return num(lo) + ".." + num(hi)
}

// isObject reports whether raw is a JSON object.
func isObject(raw json.RawMessage) bool {
	t := bytes.TrimSpace(raw)
	return len(t) > 0 && t[0] == '{'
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
