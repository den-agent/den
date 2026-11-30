package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/den-agent/harness/agent"
	"github.com/den-agent/harness/source"
)

// Source is a tool source that every turn gets. It appears in the sandbox
// as one command, named Name, whose subcommands are the source's tools.
type Source struct {
	Name string
	// Token means the source needs the turn's token. A turn without a
	// token is refused.
	Token bool
	// Open creates the source for one turn. The source may use the turn's
	// token.
	Open func(turn TurnRequest) source.Source
}

// DefaultToolCommand is the path of agent-tool (cmd/agent-tool) inside the
// sandbox, as installed in the runtime's image.
const DefaultToolCommand = "/usr/local/bin/agent-tool"

// toolSocket is the name of the broker's socket in the sandbox's
// SocketDir. toolSocketEnv is the environment variable that tells
// agent-tool where to find it.
const (
	toolSocket    = "tools.sock"
	toolSocketEnv = "AGENT_TOOLS_SOCKET"
)

var sourceName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// systemPath is the part of the sandbox's PATH that comes before its own
// commands. It matches the host, since the sandbox mounts the host's /usr.
var systemPath = []string{"/usr/local/go/bin", "/usr/local/bin", "/usr/bin", "/bin"}

// checkSources rejects a source whose name is not a plain command name. It
// also rejects a name the sandbox already has as a command, since the
// system command would come first on PATH and the source could never be
// reached.
func checkSources(sources []Source) error {
	seen := map[string]bool{}
	for _, s := range sources {
		if !sourceName.MatchString(s.Name) || s.Name == "agent-tool" {
			return fmt.Errorf("server: source name %q: want lowercase letters, digits and -", s.Name)
		}
		if seen[s.Name] {
			return fmt.Errorf("server: two sources named %q", s.Name)
		}
		seen[s.Name] = true
		if s.Open == nil {
			return fmt.Errorf("server: source %q has no Open", s.Name)
		}
		for _, dir := range systemPath {
			if _, err := os.Stat(filepath.Join(dir, s.Name)); err == nil {
				return fmt.Errorf("server: source name %q is a command the sandbox has (%s)", s.Name, dir)
			}
		}
	}
	return nil
}

// opened is a source opened for one turn, with its tools listed once.
type opened struct {
	name    string
	source  source.Source
	tools   []source.Tool
	inputs  map[string]*agent.Schema
	outputs map[string]*agent.Schema
}

// openSources opens each source for the turn and lists its tools.
func (s *Server) openSources(ctx context.Context, req TurnRequest) ([]*opened, error) {
	var out []*opened
	for _, src := range s.cfg.Sources {
		o := &opened{name: src.Name, source: src.Open(req), inputs: map[string]*agent.Schema{}, outputs: map[string]*agent.Schema{}}
		lctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		list, err := o.source.Tools(lctx)
		cancel()
		if err != nil {
			return nil, fmt.Errorf("tools %s: %s", src.Name, agent.Redact(err.Error()))
		}
		for _, t := range list {
			if len(t.InputSchema) > 0 {
				sch, err := agent.CompileSchema(t.Name, t.InputSchema)
				if err != nil {
					return nil, fmt.Errorf("tools %s: %s: input schema: %w", src.Name, t.Name, err)
				}
				o.inputs[t.Name] = sch
			}
			if len(t.OutputSchema) > 0 {
				sch, err := agent.CompileSchema(t.Name, t.OutputSchema)
				if err != nil {
					return nil, fmt.Errorf("tools %s: %s: output schema: %w", src.Name, t.Name, err)
				}
				o.outputs[t.Name] = sch
			}
		}
		o.tools = list
		out = append(out, o)
	}
	return out, nil
}

func (o *opened) find(name string) (source.Tool, bool) {
	for _, t := range o.tools {
		if t.Name == name {
			return t, true
		}
	}
	return source.Tool{}, false
}

// toolBroker serves agent-tool on a unix socket:
//
//	GET  /v1/sources/{source}               returns {"tools": [...]}
//	POST /v1/sources/{source}/tools/{tool}  takes the input, returns the result
//
// It checks the input against the tool's input schema, calls the source
// outside the sandbox, and checks the result against the output schema. An
// error is returned as text/plain, which agent-tool prints for the model.
// A pending result has the header Agent-Pending: true.
func toolBroker(path string, sources []*opened, log *slog.Logger) (func(), error) {
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	byName := map[string]*opened{}
	for _, o := range sources {
		byName[o.name] = o
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/sources/{source}", func(w http.ResponseWriter, r *http.Request) {
		o := byName[r.PathValue("source")]
		if o == nil {
			http.Error(w, msgNoSource(r.PathValue("source")), http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"tools": o.tools})
	})
	mux.HandleFunc("POST /v1/sources/{source}/tools/{tool}", func(w http.ResponseWriter, r *http.Request) {
		o := byName[r.PathValue("source")]
		if o == nil {
			http.Error(w, msgNoSource(r.PathValue("source")), http.StatusNotFound)
			return
		}
		name := r.PathValue("tool")
		t, ok := o.find(name)
		if !ok {
			http.Error(w, msgNoTool(o.name, name), http.StatusNotFound)
			return
		}
		input, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8<<20))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		in := strings.TrimSpace(string(input))
		if in == "" {
			in = "{}"
		}
		if problem := o.inputs[name].CheckInput(name, in); problem != "" {
			http.Error(w, problem, http.StatusBadRequest)
			return
		}
		start := time.Now()
		result, err := o.source.Call(r.Context(), name, json.RawMessage(in))
		took := time.Since(start).Round(time.Millisecond).String()
		if err != nil {
			msg := agent.Redact(err.Error())
			attrs := []any{"source", o.name, "tool", name, "error", msg, "took", took}
			if se := (*source.StatusError)(nil); errors.As(err, &se) {
				attrs = append(attrs, "status", se.Code)
			}
			log.Info("tool", attrs...)
			http.Error(w, msg, http.StatusBadGateway)
			return
		}
		// A pending result, or an empty one (a 204), has no body to check.
		if sch := o.outputs[t.Name]; sch != nil && !result.Pending && strings.TrimSpace(string(result.JSON)) != "" {
			if problem := sch.CheckValue(string(result.JSON)); problem != "" {
				log.Warn("tool", "source", o.name, "tool", name, "output_schema", problem, "took", took)
				http.Error(w, msgBadOutput(o.name, name, problem), http.StatusBadGateway)
				return
			}
		}
		log.Info("tool", "source", o.name, "tool", name, "pending", result.Pending, "took", took)
		w.Header().Set("Content-Type", "application/json")
		if result.Pending {
			w.Header().Set("Agent-Pending", "true")
		}
		w.Write(result.JSON)
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Warn("tool broker", "error", err)
		}
	}()
	return func() { srv.Close() }, nil
}

// toolsSection returns the system prompt's section about the turn's tools,
// which comes after the harness section. It depends only on the sources'
// tools, so it is the same on every turn of a conversation as long as the
// tools do not change.
func toolsSection(sources []*opened) string {
	if len(sources) == 0 {
		return ""
	}
	var names []string
	approval := false
	for _, o := range sources {
		names = append(names, "`"+o.name+"`")
		for _, t := range o.tools {
			approval = approval || t.Approval
		}
	}
	cmd, tool, field := example(sources)
	var b strings.Builder
	p := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	p("<tools>")
	p("These commands call tools that run outside the sandbox: %s. Each tool is a subcommand: `%s %s`.", strings.Join(names, ", "), cmd, tool)
	p("- Give a tool its input as one JSON object, as an argument (`%s %s '{\"%s\": \"...\"}'`) or on stdin, or give its top-level fields as name=value (`%s %s %s=...`), never as --flags. Lists and objects go in JSON.", cmd, tool, field, cmd, tool, field)
	p("- The result is JSON on stdout: filter it with `jq` in the same call. An error goes to stderr, with exit code 1.")
	p("- Each tool below lists its fields: ? marks an optional one, [] a list, {} an object, =a|b the values it takes, =1..50 its range. After → comes the shape of its result. `%s help %s` shows a tool's description and full schemas.", cmd, tool)
	if approval {
		p("- A tool marked [approval] changes something. It is not done when it returns: it becomes a request that a person approves or rejects, and later reads do not show it until then. So it works best to gather what you need first and ask for the changes together near the end, rather than alternating reads and changes. Tell the user which requests wait for their approval.")
	}
	for _, o := range sources {
		p("")
		p("%s", o.name)
		for _, t := range o.tools {
			p("- %s", source.Line(t))
		}
	}
	b.WriteString("</tools>")
	return b.String()
}

// example picks a source, its first tool that has a required field, and
// that field, for the examples in the tools section.
func example(sources []*opened) (cmd, tool, field string) {
	cmd, tool, field = sources[0].name, "<tool>", "field"
	for _, o := range sources {
		for _, t := range o.tools {
			for _, f := range source.FieldsOf(t.InputSchema) {
				if f.Required {
					return o.name, t.Name, f.Name
				}
			}
		}
	}
	if len(sources[0].tools) > 0 {
		tool = sources[0].tools[0].Name
	}
	return cmd, tool, field
}

// Messages the broker shows the model, through agent-tool.

func msgNoSource(name string) string {
	return fmt.Sprintf("no tool source %q in this conversation", name)
}

func msgNoTool(source, tool string) string {
	return fmt.Sprintf("%s has no tool %q; run %s to list its tools", source, tool, source)
}

func msgBadOutput(source, tool, problem string) string {
	return fmt.Sprintf("%s %s answered with a result that breaks its output schema, a fault in the tool rather than in your call: %s", source, tool, problem)
}
