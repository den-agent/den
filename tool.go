package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/jsonschema-go/jsonschema"
)

// Tool is something the model can call. Run gets the turn's context, so a
// tool can read the caller's identity from it and check permissions itself.
//
// What the model reads back depends on what Run returns:
//   - a result: the result, or "(no output)" when it is empty; a result over
//     Config.MaxOutput is saved (see Config.SaveOutput)
//   - an error: its text, word for word, with secrets redacted (see Redact).
//     Go errors are short and carry their context, which is what the model
//     needs to decide what to do next. Wrap errors with what was being done
//     ("get order SN-1: pq: connection refused").
//   - a panic: "panic: <value>"; the stack goes to the tool_result event
//
// Input reaches Run already checked against Schema.
type Tool struct {
	Name        string
	Description string // the one place the model learns what the tool does
	Schema      []byte // JSON Schema of the input object; nil accepts any object
	Run         func(ctx context.Context, input string) (string, error)
	Guidelines  []string // rules across tools, listed under <rules> in the system prompt
}

// NewTool builds a Tool whose input is T, with T's schema from
// jsonschema.For: properties in field order, the json tag naming each,
// omitempty or omitzero making it optional, the jsonschema tag describing it,
// and no other properties allowed.
func NewTool[T any](name, description string, run func(ctx context.Context, in T) (string, error)) Tool {
	return NewToolWith(nil, name, description, run)
}

// NewToolWith is NewTool with options for jsonschema.For, such as
// TypeSchemas that give a Go type its schema (a uuid format, a domain enum).
// It panics if T has no schema, which is a bug in the tool's code.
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
				// Input already fits the schema, so this is rare (a number
				// too big for its field). The Go error names Go types; the
				// model gets the plain version.
				return "", errors.New(msgInvalidInput(name, msgOutOfRange))
			}
			return run(ctx, in)
		},
	}
}
