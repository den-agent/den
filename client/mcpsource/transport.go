package mcpsource

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os/exec"
	"regexp"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/den-agent/harness/plugin"
	"github.com/den-agent/harness/telemetry"
)

// Run is how the caller runs a stdio server: the program and its
// arguments, and its environment as KEY=value. The server is a third
// party's program, and it gets the user's credentials: run it apart from
// the caller's own process, such as in a container or a sandbox of its
// own, with only the network it needs.
type Run func(ctx context.Context, argv, env []string) *exec.Cmd

// Options says how Transport reaches a server.
type Options struct {
	// Vars fills each ${VAR} in the server's command, URL, environment
	// and headers: the user's settings and secrets, and
	// CLAUDE_PLUGIN_ROOT, the directory of the plugin's files. A
	// ${VAR:-default} that Vars does not fill takes its default; another
	// it does not fill fails Transport.
	Vars func(name string) (string, bool)
	// Run runs a stdio server. nil means the server cannot be run: there
	// is no default, since the caller's own process is no place for it.
	Run Run
	// HTTP sends an http or sse server's requests, its headers added.
	// nil means a client with no timeout, since a call may stream.
	HTTP *http.Client
}

// ErrNoRun means a stdio server was named with no Options.Run.
var ErrNoRun = errors.New("mcp: a stdio server needs Options.Run, which says where it runs")

// Transport returns the transport that reaches s, with its ${VAR}s filled
// by o.Vars: F-CLIENT-07. The server's environment is only what s gives
// it (R-CLIENT-03).
func Transport(ctx context.Context, s plugin.MCPServer, o Options) (mcp.Transport, error) {
	fill := func(text string) (string, error) { return expand(text, o.Vars) }
	// 1.
	switch s.Transport {
	case "stdio":
		if o.Run == nil {
			return nil, ErrNoRun // E1
		}
		if len(s.Command) == 0 {
			return nil, fmt.Errorf("mcp %s: no command", s.Name) // E2
		}
		// 2.
		argv := make([]string, len(s.Command))
		for i, a := range s.Command {
			v, err := fill(a)
			if err != nil {
				return nil, fmt.Errorf("mcp %s: command: %w", s.Name, err)
			}
			argv[i] = v
		}
		env := make([]string, 0, len(s.Env))
		for _, k := range sortedKeys(s.Env) {
			v, err := fill(s.Env[k])
			if err != nil {
				return nil, fmt.Errorf("mcp %s: env %s: %w", s.Name, k, err)
			}
			env = append(env, k+"="+v)
		}
		return &mcp.CommandTransport{Command: o.Run(ctx, argv, env)}, nil // 3.
	case "http", "sse":
		url, err := fill(s.URL) // 2.
		if err != nil {
			return nil, fmt.Errorf("mcp %s: url: %w", s.Name, err)
		}
		headers := http.Header{}
		for _, k := range sortedKeys(s.Headers) {
			v, err := fill(s.Headers[k])
			if err != nil {
				return nil, fmt.Errorf("mcp %s: header %s: %w", s.Name, k, err)
			}
			headers.Set(k, v)
		}
		hc := &http.Client{}
		if o.HTTP != nil {
			c := *o.HTTP
			hc = &c
		}
		hc.Transport = withHeaders{headers: headers, base: telemetry.Transport(hc.Transport)} // 3.
		if s.Transport == "sse" {                                                             // A1
			return &mcp.SSEClientTransport{Endpoint: url, HTTPClient: hc}, nil
		}
		return &mcp.StreamableClientTransport{Endpoint: url, HTTPClient: hc}, nil
	default:
		return nil, fmt.Errorf("mcp %s: transport %q is unknown", s.Name, s.Transport) // E3
	}
}

// withHeaders adds a server's headers to each request.
type withHeaders struct {
	headers http.Header
	base    http.RoundTripper
}

func (w withHeaders) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	maps.Copy(r.Header, w.headers)
	return w.base.RoundTrip(r)
}

// varRef is a ${VAR} or ${VAR:-default}.
var varRef = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_.]*)(:-([^}]*))?\}`)

// expand fills text's ${VAR}s: F-CLIENT-07's step 2. The error names the
// variable, never a value.
func expand(text string, vars func(string) (string, bool)) (string, error) {
	var missing []string
	out := varRef.ReplaceAllStringFunc(text, func(ref string) string {
		m := varRef.FindStringSubmatch(ref)
		if vars != nil {
			if v, ok := vars(m[1]); ok {
				return v
			}
		}
		if m[2] != "" {
			return m[3]
		}
		missing = append(missing, m[1])
		return ref
	})
	if len(missing) > 0 {
		return "", fmt.Errorf("no value for %s", strings.Join(missing, ", ")) // E4
	}
	return out, nil
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
