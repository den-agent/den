// Command agent-tool is the command for a tool source inside the sandbox.
// It is installed once and linked under each source's name, and it reads
// that name from argv[0]:
//
//	<source>                         list the source's tools
//	<source> help <tool>             show a tool's description and schemas
//	<source> <tool> '<json object>'  call a tool; the input can also come on stdin
//	<source> <tool> name=value ...   call a tool with top-level fields
//
// It reaches the tools only through the runtime's broker, on the unix
// socket $AGENT_TOOLS_SOCKET. The broker checks the input, makes the call
// outside the sandbox and checks the result, so agent-tool holds no
// secrets. A result is written to stdout as JSON. An error is written to
// stderr, with exit code 1.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/den-agent/harness/tools"
)

func main() {
	var stdin io.Reader
	// Input is read from stdin only when stdin is a pipe or a file. A
	// command run without input has /dev/null as stdin, which is a
	// character device like a terminal.
	if st, err := os.Stdin.Stat(); err == nil && st.Mode()&os.ModeCharDevice == 0 {
		stdin = os.Stdin
	}
	if err := run(filepath.Base(os.Args[0]), os.Args[1:], stdin, os.Stdout, client()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// client returns an HTTP client that connects to the broker's socket.
func client() *http.Client {
	sock := os.Getenv("AGENT_TOOLS_SOCKET")
	return &http.Client{
		Timeout: 10 * time.Minute,
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			if sock == "" {
				return nil, errors.New("AGENT_TOOLS_SOCKET is not set: this conversation has no tool sources")
			}
			return (&net.Dialer{}).DialContext(ctx, "unix", sock)
		}},
	}
}

func run(source string, args []string, stdin io.Reader, out io.Writer, c *http.Client) error {
	if source == "agent-tool" {
		return errors.New("agent-tool runs as the command of a tool source, under the source's name")
	}
	b := broker{c: c, source: source}
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || (args[0] == "help" && len(args) == 1) {
		list, err := b.tools()
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "Tools of %s (%s help <tool> shows one). ? marks an optional field, [] a list, {} an object, =a|b its values, =1..50 its range; → the shape of the result.\n", source, source)
		for _, t := range list {
			fmt.Fprintln(out, tools.Line(t))
		}
		return nil
	}
	if args[0] == "help" {
		if len(args) != 2 {
			return fmt.Errorf("usage: %s help <tool>", source)
		}
		t, err := b.tool(args[1])
		if err != nil {
			return err
		}
		help(out, source, t)
		return nil
	}
	input, err := b.input(args[0], args[1:], stdin)
	if err != nil {
		return err
	}
	result, err := b.call(args[0], input)
	if err != nil {
		return err
	}
	if len(result) > 0 {
		_, err = out.Write(append(result, '\n'))
	}
	return err
}

func help(out io.Writer, source string, t tools.Tool) {
	fmt.Fprintf(out, "%s %s: %s\n", source, t.Name, strings.TrimSpace(t.Summary))
	if t.Approval {
		fmt.Fprintln(out, "A change: it is not done when the command returns, but waits for a person's approval.")
	}
	if d := strings.TrimSpace(t.Description); d != "" {
		fmt.Fprintf(out, "\n%s\n", d)
	}
	fmt.Fprintf(out, "\nInput, one JSON object (JSON Schema):\n%s\n", indent(t.InputSchema))
	if len(t.OutputSchema) > 0 {
		fmt.Fprintf(out, "\nResult (JSON Schema):\n%s\n", indent(t.OutputSchema))
	}
}

func indent(raw json.RawMessage) string {
	var b bytes.Buffer
	if json.Indent(&b, raw, "", "  ") != nil {
		return string(raw)
	}
	return b.String()
}

// input builds the JSON object a call sends. It comes from the single JSON
// argument, the name=value arguments, or stdin, and is {} if there is
// none.
func (b broker) input(tool string, args []string, stdin io.Reader) ([]byte, error) {
	if len(args) == 1 && strings.HasPrefix(strings.TrimSpace(args[0]), "{") {
		return []byte(args[0]), nil
	}
	if len(args) == 0 {
		if stdin == nil {
			return []byte("{}"), nil
		}
		data, err := io.ReadAll(stdin)
		if err != nil {
			return nil, fmt.Errorf("read the input from stdin: %w", err)
		}
		if len(bytes.TrimSpace(data)) == 0 {
			return []byte("{}"), nil
		}
		return data, nil
	}
	for _, a := range args {
		name, _, ok := strings.Cut(a, "=")
		switch {
		case strings.HasPrefix(a, "-"):
			return nil, fmt.Errorf("%s %s takes no option %q: give the input as one JSON object, or its fields as name=value", b.source, tool, a)
		case strings.HasPrefix(strings.TrimSpace(a), "{"):
			return nil, fmt.Errorf("give the input either as one JSON object or as name=value fields, not both")
		case !ok || name == "":
			return nil, fmt.Errorf("%q is not name=value: give the input as one JSON object, or its fields as name=value", a)
		}
	}
	t, err := b.tool(tool)
	if err != nil {
		return nil, err
	}
	types := map[string]string{}
	for _, f := range tools.FieldsOf(t.InputSchema) {
		types[f.Name] = f.Type
	}
	var buf bytes.Buffer
	buf.WriteByte('{')
	seen := map[string]bool{}
	for i, a := range args {
		name, value, _ := strings.Cut(a, "=")
		if seen[name] {
			return nil, fmt.Errorf("field %s is given twice", name)
		}
		seen[name] = true
		v, err := coerce(name, value, types[name])
		if err != nil {
			return nil, err
		}
		if i > 0 {
			buf.WriteByte(',')
		}
		k, _ := json.Marshal(name)
		buf.Write(k)
		buf.WriteByte(':')
		buf.Write(v)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// coerce converts the value of a name=value field to JSON of the type its
// schema gives. A value that does not fit that type is sent as a string.
// The broker's check then reports the problem in the same words it uses
// for any tool call's input.
func coerce(name, value, typ string) ([]byte, error) {
	switch typ {
	case "integer", "number":
		if _, err := strconv.ParseFloat(value, 64); err == nil && json.Valid([]byte(value)) {
			return []byte(value), nil
		}
	case "boolean":
		if value == "true" || value == "false" {
			return []byte(value), nil
		}
	case "array", "object":
		var v any
		if json.Unmarshal([]byte(value), &v) != nil {
			return nil, fmt.Errorf("field %s is a %s: give it as JSON (%s='[...]'), or give the whole input as one JSON object", name, map[string]string{"array": "list", "object": "JSON object"}[typ], name)
		}
		return []byte(value), nil
	}
	return json.Marshal(value)
}

// broker is a client for the runtime's broker, scoped to one source.
type broker struct {
	c      *http.Client
	source string
}

func (b broker) url(parts ...string) string {
	u := "http://broker/v1/sources/" + url.PathEscape(b.source)
	if len(parts) > 0 {
		u += "/tools/" + url.PathEscape(parts[0])
	}
	return u
}

func (b broker) tools() ([]tools.Tool, error) {
	data, err := b.do(http.MethodGet, b.url(), nil)
	if err != nil {
		return nil, err
	}
	var v struct {
		Tools []tools.Tool `json:"tools"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return nil, fmt.Errorf("list the tools: %w", err)
	}
	return v.Tools, nil
}

func (b broker) tool(name string) (tools.Tool, error) {
	list, err := b.tools()
	if err != nil {
		return tools.Tool{}, err
	}
	for _, t := range list {
		if t.Name == name {
			return t, nil
		}
	}
	return tools.Tool{}, fmt.Errorf("%s has no tool %q; run %s to list its tools", b.source, name, b.source)
}

func (b broker) call(tool string, input []byte) ([]byte, error) {
	return b.do(http.MethodPost, b.url(tool), input)
}

func (b broker) do(method, u string, body []byte) ([]byte, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, u, rd)
	if err != nil {
		return nil, err
	}
	resp, err := b.c.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New(strings.TrimSpace(string(data)))
	}
	return bytes.TrimRight(data, "\n"), nil
}
