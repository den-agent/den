package source

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

const petstore30 = `
openapi: 3.0.3
info: {title: Pets, version: "1"}
paths:
  /pets/{petId}:
    parameters:
      - {name: petId, in: path, required: true, schema: {type: integer}}
    get:
      operationId: getPet
      description: Get one pet. It must exist.
      parameters:
        - {name: X-Trace, in: header, schema: {type: string}}
        - {name: fields, in: query, schema: {type: array, items: {type: string}}}
      responses:
        "404": {description: none}
        200:
          description: the pet
          content:
            application/json:
              schema: {$ref: "#/components/schemas/Pet"}
    patch:
      operationId: updatePet
      summary: Change a pet.
      x-den-approval: true
      requestBody:
        $ref: "#/components/requestBodies/PetChange"
      responses:
        "201":
          description: changed now
          content:
            application/json:
              schema: {$ref: "#/components/schemas/Pet"}
        "202":
          description: waiting
          content:
            application/problem+json:
              schema: {type: object, properties: {approval_id: {type: string}}}
  /pets/{petId}/photo:
    put:
      operationId: putPhoto
      requestBody:
        content:
          image/png: {schema: {type: string, format: binary}}
      responses: {"204": {description: done}}
components:
  requestBodies:
    PetChange:
      content:
        application/json:
          schema:
            type: object
            additionalProperties: false
            properties:
              name: {type: string}
              age: {type: integer, minimum: 0, exclusiveMinimum: true}
  schemas:
    Pet:
      type: object
      required: [id]
      properties:
        id: {type: integer}
        tag: {type: string, nullable: true}
        parent: {$ref: "#/components/schemas/Pet"}
`

func TestParseOpenAPI(t *testing.T) {
	ops, err := ParseOpenAPI([]byte(petstore30))
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(ops))
	for _, op := range ops {
		names = append(names, op.Name)
	}
	if strings.Join(names, " ") != "getPet updatePet" {
		t.Fatalf("operations %v (the photo upload is not JSON, so it is left out)", names)
	}
	get, patch := ops[0], ops[1]
	if get.Summary != "Get one pet." || get.Description != "" || len(get.Parameters) != 2 || get.Parameters[0].Name != "petId" || get.Parameters[1].Name != "fields" {
		t.Fatalf("getPet %+v", get)
	}
	if got := string(get.Output); got != `{"properties":{"id":{"type":"integer"},"parent":{},"tag":{"type":["string","null"]}},"required":["id"],"type":"object"}` {
		t.Fatalf("getPet output %s", got)
	}
	// Two success responses with different bodies: the result may be either.
	if !patch.Approval || patch.Method != http.MethodPatch || string(patch.Output) != `{"anyOf":[`+string(get.Output)+`,{"properties":{"approval_id":{"type":"string"}},"type":"object"}]}` {
		t.Fatalf("updatePet %+v", patch)
	}
	if got := string(patch.Body); got != `{"additionalProperties":false,"properties":{"age":{"exclusiveMinimum":0,"type":"integer"},"name":{"type":"string"}},"type":"object"}` {
		t.Fatalf("updatePet body %s", got)
	}
	for _, bad := range []string{`{"swagger": "2.0"}`, "openapi: 3.1.0\npaths: {/a: {get: {responses: {200: {content: {application/json: {schema: {$ref: '#/nope'}}}}}}}}"} {
		if _, err := ParseOpenAPI([]byte(bad)); err == nil {
			t.Errorf("parsed %s", bad)
		}
	}
}

// An OpenAPI document as an HTTP source, called end to end.
func TestOpenAPISource(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/openapi.yaml" {
			io.WriteString(w, petstore30)
			return
		}
		body, _ := io.ReadAll(r.Body)
		got = r.Method + " " + r.URL.RequestURI() + " " + string(body)
		io.WriteString(w, `{"id": 7}`)
	}))
	defer srv.Close()
	base, _ := url.Parse(srv.URL)
	h := &HTTP{Base: base, List: OpenAPISpec{Path: "/openapi.yaml", Include: []string{"updatePet", "getPet"}}}
	list, err := h.Tools(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || Line(list[0]) != "getPet petId fields?[] → {id, parent?, tag?}: Get one pet." || Line(list[1]) != "updatePet petId age?=1.. name? → {id, parent?, tag?} | {approval_id?}: [approval] Change a pet." {
		t.Fatalf("tools %q / %q", Line(list[0]), Line(list[1]))
	}
	if _, err := h.Call(context.Background(), "updatePet", json.RawMessage(`{"petId": 7, "name": "Rex"}`)); err != nil || got != `PATCH /pets/7 {"name":"Rex"}` {
		t.Fatalf("call %q %v", got, err)
	}
	if _, err := (&HTTP{Base: base, List: OpenAPISpec{Path: "/openapi.yaml", Include: []string{"nope"}}}).Tools(context.Background()); err == nil {
		t.Fatal("an unknown operation in Include was accepted")
	}
}
