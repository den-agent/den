package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/den-agent/harness/runtime"
	"github.com/den-agent/harness/tools"
)

// sourcesFile is the file SOURCES_FILE names: the tool sources every turn
// gets, each an HTTP API.
//
//	sources:
//	  - name: shop                      # the command in the sandbox
//	    base: ${SHOP_URL}               # ${VAR} is read from the environment
//	    openapi: /openapi.json          # or openapi_file: /etc/den/shop.yaml, or catalog: /tools
//	    include: [listOrders, getOrder] # optional, with openapi or openapi_file
//	    timeout: 2m                     # per call; 2m when unset
//	    headers:
//	      Authorization: Bearer {token} # {token}, {conversation_id} and {turn_id} come from the turn
type sourcesFile struct {
	Sources []sourceConfig `yaml:"sources"`
}

type sourceConfig struct {
	Name        string            `yaml:"name"`
	Base        string            `yaml:"base"`
	OpenAPI     string            `yaml:"openapi"`
	OpenAPIFile string            `yaml:"openapi_file"`
	Catalog     string            `yaml:"catalog"`
	Include     []string          `yaml:"include"`
	Timeout     time.Duration     `yaml:"timeout"`
	Headers     map[string]string `yaml:"headers"`
}

var placeholder = regexp.MustCompile(`\{([a-z_]+)\}`)

// turnValues are the placeholders a header may use.
var turnValues = map[string]func(runtime.TurnRequest) string{
	"token":           func(t runtime.TurnRequest) string { return t.Token },
	"conversation_id": func(t runtime.TurnRequest) string { return t.ConversationID },
	"turn_id":         func(t runtime.TurnRequest) string { return t.TurnID },
}

// loadSources reads a sources file.
func loadSources(path string) ([]runtime.Source, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var missing []string
	data = []byte(os.Expand(string(data), func(name string) string {
		v, ok := os.LookupEnv(name)
		if !ok {
			missing = append(missing, name)
		}
		return v
	}))
	if len(missing) > 0 {
		return nil, fmt.Errorf("%s: unset variables: %s", path, strings.Join(missing, ", "))
	}
	var f sourcesFile
	dec := yaml.NewDecoder(strings.NewReader(string(data)))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var out []runtime.Source
	for _, c := range f.Sources {
		s, err := c.source()
		if err != nil {
			return nil, fmt.Errorf("%s: source %q: %w", path, c.Name, err)
		}
		out = append(out, s)
	}
	return out, nil
}

func (c sourceConfig) source() (runtime.Source, error) {
	base, err := url.Parse(c.Base)
	if err != nil || base.Scheme == "" || base.Host == "" {
		return runtime.Source{}, fmt.Errorf("base %q: want an absolute URL", c.Base)
	}
	given := 0
	for _, v := range []string{c.OpenAPI, c.OpenAPIFile, c.Catalog} {
		if v != "" {
			given++
		}
	}
	var list tools.Lister
	switch {
	case given != 1:
		return runtime.Source{}, errors.New("give one of openapi, openapi_file and catalog")
	case c.Catalog != "":
		if len(c.Include) > 0 {
			return runtime.Source{}, errors.New("include works with openapi and openapi_file only")
		}
		list = tools.Catalog(c.Catalog)
	default:
		list = tools.OpenAPISpec{Path: c.OpenAPI, File: c.OpenAPIFile, Include: c.Include}
	}
	token := false
	for name, value := range c.Headers {
		for _, m := range placeholder.FindAllStringSubmatch(value, -1) {
			if turnValues[m[1]] == nil {
				return runtime.Source{}, fmt.Errorf("header %s: unknown placeholder {%s}", name, m[1])
			}
			token = token || m[1] == "token"
		}
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	client := &http.Client{Timeout: timeout}
	return runtime.Source{Name: c.Name, Token: token, Open: func(t runtime.TurnRequest) tools.Source {
		h := http.Header{}
		for name, value := range c.Headers {
			h.Set(name, placeholder.ReplaceAllStringFunc(value, func(m string) string {
				return turnValues[m[1:len(m)-1]](t)
			}))
		}
		return &tools.HTTP{Client: client, Base: base, Header: h, List: list}
	}}, nil
}
