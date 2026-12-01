package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/den-agent/harness/server"
	"github.com/den-agent/harness/source"
)

func TestLoadSources(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sources.yaml")
	t.Setenv("SHOP_URL", "http://server:8080")
	os.WriteFile(path, []byte(`sources:
  - name: shop
    base: ${SHOP_URL}
    catalog: /v1/tools
    headers:
      Authorization: Bearer {token}
      X-Conversation: "{conversation_id}"
  - name: pets
    base: https://pets.example
    openapi_file: /etc/den/pets.yaml
    include: [getPet]
`), 0o644)
	sources, err := loadSources(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != 2 || !sources[0].Token || sources[1].Token {
		t.Fatalf("sources %+v", sources)
	}
	h, _ := sources[0].Open(server.TurnRequest{Token: "tk", ConversationID: "c-1"}).(*source.HTTP)
	if h.Header.Get("Authorization") != "Bearer tk" || h.Header.Get("X-Conversation") != "c-1" || h.Base.String() != "http://server:8080" || h.List != source.Catalog("/v1/tools") {
		t.Fatalf("shop %+v", h)
	}
	pets, _ := sources[1].Open(server.TurnRequest{}).(*source.HTTP)
	if p, _ := pets.List.(source.OpenAPISpec); p.File != "/etc/den/pets.yaml" || p.Include[0] != "getPet" {
		t.Fatalf("pets %+v", p)
	}

	for want, body := range map[string]string{
		"unset variables: NOPE":     "sources: [{name: a, base: '${NOPE}', catalog: /t}]",
		"give one of":               "sources: [{name: a, base: 'http://x', catalog: /t, openapi: /o}]",
		"unknown placeholder {tok}": "sources: [{name: a, base: 'http://x', catalog: /t, headers: {A: '{tok}'}}]",
		"absolute URL":              "sources: [{name: a, base: '/x', catalog: /t}]",
		"field nope not found":      "sources: [{name: a, base: 'http://x', catalog: /t, nope: 1}]",
		"include works":             "sources: [{name: a, base: 'http://x', catalog: /t, include: [x]}]",
	} {
		os.WriteFile(path, []byte(body), 0o644)
		if _, err := loadSources(path); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}
