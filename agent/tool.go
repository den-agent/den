package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/jsonschema-go/jsonschema"
)

// Tool is something the model can call. Run receives the turn's context,
// so a tool can read the caller's identity from it and check permissions
// itself.
//
// What the model sees depends on what Run does:
//   - returns a result: the result, or "ok" if it is empty, so a tool
//     must never return an empty result for a failure. A tool that can
//     print a lot keeps its output short itself, as the sandbox's bash does.
//   - returns an error: the error text as is, with secrets redacted (see
//     Redact). Go errors are short and carry their context, which is what
//     the model needs to decide what to do next. Wrap errors with what was
//     being done ("get order SN-1: pq: connection refused").
//   - panics: "panic: <value>". The stack trace goes to the tool_result
//     event.
//
// Run only receives input that has already been checked against Schema.
type Tool struct {
	Name        string
	Description string // the only place the model learns what the tool does
	Schema      []byte // JSON Schema of the input object; nil accepts any object
	Run         func(ctx context.Context, input string) (string, error)
	// Prepare, if set, repairs a call's input before it is checked against
	// Schema, for slips that models are known to make, such as a list sent
	// as a JSON string. It returns input unchanged when there is nothing
	// to repair.
	Prepare func(input string) string
	// Checked sends the tool's results through Config.Check before the
	// model reads them, such as a command's output from the sandbox.
	Checked bool
}

// NewTool builds a Tool whose input is decoded into T. The schema comes
// from jsonschema.For: properties follow field order, the json tag names
// each one, omitempty or omitzero makes it optional, the jsonschema tag
// describes it, and no other properties are allowed.
func NewTool[T any](name, description string, run func(ctx context.Context, in T) (string, error)) Tool {
	return NewToolWith(nil, name, description, run)
}

// NewToolWith is like NewTool but passes opts to jsonschema.For, for
// example TypeSchemas that give a Go type its own schema (a uuid format, a
// domain enum). It panics if no schema can be built for T, which is a bug
// in the tool's code.
func NewToolWith[T any](opts *jsonschema.ForOptions, name, description string, run func(ctx context.Context, in T) (string, error)) Tool {
	s, err := jsonschema.For[T](opts)
	if err != nil {
		panic(fmt.Sprintf("agent: schema of tool %s: %v", name, err))
	}
	schema, err := json.Marshal(s)
	if err != nil {
		panic(fmt.Sprintf("agent: schema of tool %s: %v", name, err))
	}
	return Tool{
		Name:        name,
		Description: description,
		Schema:      schema,
		Run: func(ctx context.Context, input string) (string, error) {
			var in T
			if err := json.Unmarshal([]byte(input), &in); err != nil {
				// The input already matches the schema, so this is rare
				// (for example a number too big for its field). The Go
				// error mentions Go types, so the model gets a plain
				// message instead.
				return "", errors.New(msgInvalidInput(name, msgOutOfRange))
			}
			return run(ctx, in)
		},
	}
}
