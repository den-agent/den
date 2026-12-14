package source

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// R-CALL-14.
func TestType(t *testing.T) {
	for schema, want := range map[string]string{
		``:                   "",
		`{"type": "array"}`:  "any[]",
		`{"type": "string"}`: "string",
		`{"type": "object", "required": ["a"], "properties": {"a": {"type": "object"}, "b": {"type": "integer"}}}`: "{a: Record<string, any>, b?: number}",
		// Nested fields, a list of objects, a nullable object, a list of lists.
		`{"type":"object","required":["items"],"properties":{"items":{"type":"array","items":{"type":"object","required":["id","doc"],"properties":{"id":{"type":"string"},"doc":{"anyOf":[{"type":"object","required":["code"],"properties":{"code":{"type":"string"},"tags":{"type":"array","items":{"type":"string"}}}},{"type":"null"}]},"rows":{"type":"array","items":{"type":"array","items":{"type":"object","properties":{"v":{}}}}}}}}}}`: "{items: {id: string, doc: {code: string, tags?: string[]} | null, rows?: {v?: any}[][]}[]}",
		// A union keeps each shape, so a discriminator keeps its values.
		`{"type":"object","properties":{"status":{"oneOf":[{"type":"object","required":["kind","pages"],"properties":{"kind":{"const":"ready"},"pages":{"type":"integer"}}},{"type":"object","required":["kind","reason"],"properties":{"kind":{"const":"failed"},"reason":{"type":"string"}}}]}}}`: `{status?: {kind: "ready", pages: number} | {kind: "failed", reason: string}}`,
		// Three levels of braces; deeper objects are object.
		`{"type":"array","items":{"type":"object","properties":{"a":{"type":"object","properties":{"b":{"type":"object","properties":{"c":{"type":"object","properties":{"d":{}}}}}}}}}}`: "{a?: {b?: {c?: object}}}[]",
		// A record names what its values take; a list of a union is grouped.
		`{"type":"object","properties":{"m":{"type":"object","additionalProperties":{"type":"number"}},"u":{"type":"array","items":{"anyOf":[{"type":"string"},{"type":"number"}]}},"my-key":{"type":"boolean"}}}`: `{m?: Record<string, number>, u?: (string | number)[], "my-key"?: boolean}`,
	} {
		if got := Type(json.RawMessage(schema)); got != want {
			t.Errorf("Type(%s) = %q, want %q", schema, got, want)
		}
	}
}

// R-CALL-14: a type past maxType shows one level fewer.
func TestTypeLong(t *testing.T) {
	props := make([]string, 0, 60)
	for i := range 60 {
		props = append(props, fmt.Sprintf(`"field%02d":{"type":"string"}`, i))
	}
	schema := `{"type":"object","properties":{"rows":{"type":"array","items":{"type":"object","properties":{` + strings.Join(props, ",") + `}}},"next":{"type":"string"}}}`
	if got, want := Type(json.RawMessage(schema)), "{rows?: object[], next?: string}"; got != want {
		t.Errorf("Type = %q, want %q", got, want)
	}
}

// R-CALL-14: what a scalar field shows.
func TestScalarTypes(t *testing.T) {
	for schema, want := range map[string]string{
		`{"type":"string","enum":["open","resolved"]}`:                     `"open" | "resolved"`,
		`{"type":["string","null"],"enum":["a",null]}`:                     `"a" | null`,
		`{"type":"integer","minimum":1,"maximum":50}`:                      "number /* 1..50 */",
		`{"type":"integer","exclusiveMinimum":0}`:                          "number /* 1.. */",
		`{"type":"number","maximum":0.5}`:                                  "number /* ..0.5 */",
		`{"type":"array","items":{"type":"string","enum":["new","sale"]}}`: `("new" | "sale")[]`,
		`{"const":"x"}`: `"x"`,
		`{"type":"string","enum":["a","b","c","d","e","f","g","h","i"]}`:            "string",
		`{"type":"string","minLength":1}`:                                           "string",
		`{"type":"string","format":"workspace-path"}`:                               "path",
		`{"type":["string","null"]}`:                                                "string | null",
		`{"type":"integer","minimum":1,"maximum":9007199254740991}`:                 "number /* 1.. */",
		`{"type":"integer","minimum":-9007199254740991,"maximum":9007199254740991}`: "number",
		`{"type":"integer","exclusiveMinimum":0,"maximum":9007199254740991}`:        "number /* 1.. */",
		`{}`: "any",
	} {
		if got := Type(json.RawMessage(schema)); got != want {
			t.Errorf("%s: got %q, want %q", schema, got, want)
		}
	}
}

// R-CALL-14: a tool with no fields shows no input.
func TestLine(t *testing.T) {
	list := Tool{
		Name: "listOrders", Summary: "List orders.",
		InputSchema:  json.RawMessage(`{"type":"object","properties":{"status":{"type":"string","enum":["open","paid"]},"limit":{"type":"integer","minimum":1,"maximum":50}}}`),
		OutputSchema: json.RawMessage(`{"type":"object","required":["orders"],"properties":{"orders":{"type":"array","items":{"type":"string"}}}}`),
	}
	if got, want := Line(list), `listOrders {status?: "open" | "paid", limit?: number /* 1..50 */} → {orders: string[]}: List orders.`; got != want {
		t.Errorf("Line = %q, want %q", got, want)
	}
	if got, want := LineTo(list, MaxTypeDepth, 0), `listOrders {status?: "open" | "paid", limit?: number /* 1..50 */}: List orders.`; got != want {
		t.Errorf("LineTo with no result = %q, want %q", got, want)
	}
	ping := Tool{Name: "ping", Summary: "Ping.", InputSchema: json.RawMessage(`{"type":"object","properties":{}}`), Background: true}
	if got, want := Line(ping), "ping [background]: Ping."; got != want {
		t.Errorf("Line = %q, want %q", got, want)
	}
}
