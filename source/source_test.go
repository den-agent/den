package source

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// R-CALL-14.
func TestShape(t *testing.T) {
	for schema, want := range map[string]string{
		``:                   "",
		`{"type": "array"}`:  "[]",
		`{"type": "string"}`: "string",
		`{"type": "object", "required": ["a"], "properties": {"a": {"type": "object"}, "b": {"type": "integer"}}}`: "{a{}, b?}",
		// Nested fields, a list of objects, a nullable object, a list of lists.
		`{"type":"object","required":["items"],"properties":{"items":{"type":"array","items":{"type":"object","required":["id","doc"],"properties":{"id":{"type":"string"},"doc":{"anyOf":[{"type":"object","required":["code"],"properties":{"code":{"type":"string"},"tags":{"type":"array","items":{"type":"string"}}}},{"type":"null"}]},"rows":{"type":"array","items":{"type":"array","items":{"type":"object","properties":{"v":{}}}}}}}}}}`: "{items[]{id, doc{code, tags[]?}, rows[][]{v?}?}}",
		// Objects a field may be are merged: ? where one lacks the field.
		`{"type":"object","properties":{"status":{"oneOf":[{"type":"object","required":["kind","pages"],"properties":{"kind":{"const":"ready"},"pages":{"type":"integer"}}},{"type":"object","required":["kind","reason"],"properties":{"kind":{"const":"failed"},"reason":{"type":"string"}}}]}}}`: "{status{kind, pages?, reason?}?}",
		// A top-level list shows its items' fields, to three levels of braces.
		`{"type":"array","items":{"type":"object","properties":{"a":{"type":"object","properties":{"b":{"type":"object","properties":{"c":{"type":"object","properties":{"d":{}}}}}}}}}}`: "[]{a{b{}?}?}",
	} {
		if got := Shape(json.RawMessage(schema)); got != want {
			t.Errorf("Shape(%s) = %q, want %q", schema, got, want)
		}
	}
}

// R-CALL-14: a shape past maxShape shows one level fewer.
func TestShapeLong(t *testing.T) {
	props := make([]string, 0, 60)
	for i := range 60 {
		props = append(props, fmt.Sprintf(`"field%02d":{"type":"string"}`, i))
	}
	schema := `{"type":"object","properties":{"rows":{"type":"array","items":{"type":"object","properties":{` + strings.Join(props, ",") + `}}},"next":{"type":"string"}}}`
	if got, want := Shape(json.RawMessage(schema)), "{rows[]?, next?}"; got != want {
		t.Errorf("Shape = %q, want %q", got, want)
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
