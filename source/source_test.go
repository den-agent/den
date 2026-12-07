package source

import (
	"encoding/json"
	"testing"
)

// R-CALL-14.
func TestShape(t *testing.T) {
	for schema, want := range map[string]string{
		``:                   "",
		`{"type": "array"}`:  "[]",
		`{"type": "string"}`: "string",
		`{"type": "object", "required": ["a"], "properties": {"a": {"type": "object"}, "b": {"type": "integer"}}}`: "{a{}, b?}",
	} {
		if got := Shape(json.RawMessage(schema)); got != want {
			t.Errorf("Shape(%s) = %q, want %q", schema, got, want)
		}
	}
}

// R-CALL-14.
func TestHint(t *testing.T) {
	for schema, want := range map[string]string{
		`{"type":"string","enum":["open","resolved"]}`:                     "=open|resolved",
		`{"type":["string","null"],"enum":["a",null]}`:                     "=a",
		`{"type":"integer","minimum":1,"maximum":50}`:                      "=1..50",
		`{"type":"integer","exclusiveMinimum":0}`:                          "=1..",
		`{"type":"number","maximum":0.5}`:                                  "=..0.5",
		`{"type":"array","items":{"type":"string","enum":["new","sale"]}}`: "[]=new|sale",
		`{"type":"object","properties":{"a":{}}}`:                          "{}",
		`{"const":"x"}`: "=x",
		`{"type":"string","enum":["a","b","c","d","e","f","g","h","i"]}`:            "",
		`{"type":"string","minLength":1}`:                                           "",
		`{"type":"integer","minimum":1,"maximum":9007199254740991}`:                 "=1..",
		`{"type":"integer","minimum":-9007199254740991,"maximum":9007199254740991}`: "",
		`{"type":"integer","exclusiveMinimum":0,"maximum":9007199254740991}`:        "=1..",
	} {
		if got := hint(json.RawMessage(schema)); got != want {
			t.Errorf("%s: got %q, want %q", schema, got, want)
		}
	}
}
