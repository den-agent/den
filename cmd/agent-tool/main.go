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
// socket $AGENT_TOOLS_SOCKET, and holds no secrets. A result is written to
// stdout as JSON; an error to stderr, with exit code 1; and a note on
// stderr when the result does not say what happened: ok, accepted and not
// finished, gone on in the background, where its files were saved. A call
// is the flow F-CALL-02 of docs/registry/calls.yaml.
//
// Linked as agent-run, agent-steer and agent-stop, it starts, steers and
// stops a subagent:
//
//	agent-run '<task>'   the task as its words; it can also come on stdin
//
// The broker runs the subagent outside the sandbox and answers with its id
// at once; the subagent's answer comes to the turn as a notice when it
// ends.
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

	"github.com/den-agent/den/source"
)

func main() {
	var stdin io.Reader
	// Input is read from stdin only when stdin is a pipe or a file. A
	// command run without input has /dev/null as stdin, which is a
	// character device like a terminal.
	if st, err := os.Stdin.Stat(); err == nil && st.Mode()&os.ModeCharDevice == 0 {
		stdin = os.Stdin
	}
	// No timeout: the broker ends a call (R-CALL-02).
	if err := run(filepath.Base(os.Args[0]), os.Args[1:], stdin, os.Stdout, os.Stderr, client()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// client returns an HTTP client that connects to the broker's socket. A
// turn with no sources has none: F-CALL-02 E1, F-CALL-08 E1.
func client() *http.Client {
	sock := os.Getenv("AGENT_TOOLS_SOCKET")
	return &http.Client{
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			if sock == "" { // F-CALL-02 E1, F-CALL-08 E1
				return nil, errors.New(msgNoSocket)
			}
			return (&net.Dialer{}).DialContext(ctx, "unix", sock)
		}},
	}
}

// run runs agent-tool as cmd, the name it was run under: a call to a
// source's tool (F-CALL-02, F-CALL-04), a source's tool list (F-CALL-08),
// or a subagent's command.
func run(cmd string, args []string, stdin io.Reader, out, notes io.Writer, c *http.Client) error {
	if cmd == "agent-tool" { // F-CALL-02 E1, F-CALL-08 E1
		return errors.New(msgNotASource)
	}
	switch cmd {
	case agentRun:
		return runSubagent(args, stdin, out, c)
	case agentSteer:
		return steerSubagent(args, stdin, notes, c)
	case agentStop:
		return stopSubagent(args, notes, c)
	default:
	}
	b := broker{c: c, source: cmd} // F-CALL-02 1.
	if len(args) == 0 || isHelp(args[0]) || (args[0] == "help" && len(args) == 1) {
		// F-CALL-08 1.
		list, err := b.tools()
		if err != nil {
			return err
		}
		_, err = io.WriteString(out, msgToolList(cmd, list)) // F-CALL-08 3.
		return err
	}
	if args[0] == "help" { // F-CALL-08 A1
		if len(args) != 2 {
			return fmt.Errorf(msgHelpUsage, cmd) // F-CALL-08 E3
		}
		t, err := b.tool(args[1])
		if err != nil {
			return err
		}
		_, err = io.WriteString(out, msgHelp(cmd, t))
		return err
	}
	// F-CALL-02 2.
	input, err := b.input(args[0], args[1:], stdin)
	if err != nil {
		return err
	}
	// F-CALL-02 3.
	result, pending, background, after, err := b.call(args[0], input)
	if err != nil {
		return err
	}
	if background != "" { // F-CALL-04 2.
		_, err = fmt.Fprintf(notes, msgBackground+"\n", background)
		return err
	}
	// F-CALL-02 8.
	if len(result) > 0 {
		if _, err = out.Write(append(result, '\n')); err != nil {
			return err
		}
	}
	switch {
	case pending: // F-CALL-02 A3
		_, err = fmt.Fprintf(notes, msgPending+"\n", b.source, args[0])
	case len(result) == 0: // F-CALL-02 A2
		_, err = fmt.Fprintf(notes, msgDone+"\n", b.source, args[0])
	default:
	}
	if err == nil && after[0] != "" { // F-CALL-02 A5
		_, err = fmt.Fprintln(notes, after[0])
	}
	if err == nil && after[1] != "" { // F-CALL-02 A4
		_, err = fmt.Fprintln(notes, after[1])
	}
	return err
}

// What agent-tool says about a call's outcome when its result does not
// (R-CALL-03).
const (
	msgDone    = source.NoteDone
	msgPending = source.NotePending
	// msgBackground is what a call to a background tool says at once
	// (R-CALL-10).
	msgBackground = source.NoteBackground
	// msgEmptyStdin is the error for a call whose input was to come on
	// stdin, which held nothing.
	msgEmptyStdin = "%s %s got no input on stdin, so it was not called: the command before it in the pipe printed nothing"
)

// The names agent-tool runs under to start a subagent, add to its task
// while it runs, and end it.
const (
	agentRun   = "agent-run"
	agentSteer = "agent-steer"
	agentStop  = "agent-stop"
)

// isHelp says whether arg asks for help.
func isHelp(arg string) bool { return arg == "-h" || arg == "--help" }

// textArg returns the words of args, or stdin's text if there are none.
func textArg(args []string, stdin io.Reader) (string, error) {
	text := strings.TrimSpace(strings.Join(args, " "))
	if text == "" && stdin != nil {
		data, err := io.ReadAll(stdin)
		if err != nil {
			return "", fmt.Errorf(msgReadStdin+": %w", err)
		}
		text = strings.TrimSpace(string(data))
	}
	return text, nil
}

// runSubagent starts a subagent, a fork with --fork, with the task in
// args or on stdin, and prints its id: its answer comes to the turn as a
// notice.
func runSubagent(args []string, stdin io.Reader, out io.Writer, c *http.Client) error {
	fork := len(args) > 0 && args[0] == "--fork" // a subagent that reads the turn so far
	if fork {
		args = args[1:]
	}
	task, err := textArg(args, stdin)
	if err != nil {
		return err
	}
	if task == "" || isHelp(task) {
		return errors.New(msgSubagentUsage)
	}
	body, _ := json.Marshal(map[string]any{"task": task, "fork": fork})
	resp, err := c.Post("http://broker/v1/agents", "application/json", bytes.NewReader(body)) //nolint:noctx // the call lasts as long as the command
	if err != nil {
		if ue, ok := errors.AsType[*url.Error](err); ok {
			err = ue.Err
		}
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(resp.Body)
		return errors.New(strings.TrimSpace(string(data)))
	}
	var started struct {
		ID string `json:"id"`
	}
	if err = json.NewDecoder(resp.Body).Decode(&started); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, msgSubagentStarted+"\n", started.ID)
	return err
}

// steerSubagent adds the message in args, or on stdin, to the task of the
// subagent args[0] names.
func steerSubagent(args []string, stdin io.Reader, notes io.Writer, c *http.Client) error {
	if len(args) == 0 || isHelp(args[0]) {
		return errors.New(msgSteerUsage)
	}
	msg, err := textArg(args[1:], stdin)
	if err != nil {
		return err
	}
	if msg == "" {
		return errors.New(msgSteerUsage)
	}
	body, _ := json.Marshal(map[string]string{"message": msg})
	if _, _, err = (broker{c: c}).send(http.MethodPost, "http://broker/v1/agents/"+url.PathEscape(args[0])+"/steer", body); err != nil {
		return err
	}
	_, err = fmt.Fprintf(notes, msgSteered+"\n", args[0])
	return err
}

// stopSubagent ends the subagent args[0] names, and returns once it has.
func stopSubagent(args []string, notes io.Writer, c *http.Client) error {
	if len(args) != 1 || isHelp(args[0]) {
		return errors.New(msgStopUsage)
	}
	if _, _, err := (broker{c: c}).send(http.MethodPost, "http://broker/v1/agents/"+url.PathEscape(args[0])+"/stop", nil); err != nil {
		return err
	}
	_, err := fmt.Fprintf(notes, msgSubagentEnded+"\n", args[0])
	return err
}

// What agent-run, agent-steer and agent-stop say.
const (
	msgSubagentUsage   = "usage: agent-run '<task>', or the task on stdin"
	msgSubagentStarted = "%s started: its answer comes to you when it ends"
	msgSteerUsage      = "usage: agent-steer <id> '<message>', or the message on stdin"
	msgSteered         = "agent-steer: %s reads it before its next step"
	msgStopUsage       = "usage: agent-stop <id>"
	msgSubagentEnded   = "agent-stop: %s ended"
)

// What agent-tool says about how it was run and how the input was given.
const (
	msgNoSocket     = "AGENT_TOOLS_SOCKET is not set: this conversation has no tool sources"
	msgNotASource   = "agent-tool runs as the command of a tool source, under the source's name"
	msgHelpUsage    = "usage: %s help <tool>"
	msgReadStdin    = "read the input from stdin"
	msgListTools    = "list the tools"
	msgNoOption     = "%s %s takes no option %q: give the input as one JSON object, or its fields as name=value"
	msgBothForms    = "give the input either as one JSON object or as name=value fields, not both"
	msgNotNameValue = "%q is not name=value: give the input as one JSON object, or its fields as name=value"
	msgFieldTwice   = "field %s is given twice"
	msgNoTool       = "%s has no tool %q; run %s to list its tools"
)

func msgFieldAsJSON(name, typ string) string {
	return fmt.Sprintf("field %s is a %s: give it as JSON (%s='[...]'), or give the whole input as one JSON object", name, map[string]string{"array": "list", "object": "JSON object"}[typ], name)
}

// msgToolList is what a source's command prints with no arguments: a line
// for each tool.
func msgToolList(cmd string, list []source.Tool) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Tools of %s (%s help <tool> shows one), each as name {input} → result in TypeScript types; a comment after a number gives its range, and path is a file or a directory in /workspace.\n", cmd, cmd)
	for _, t := range list {
		fmt.Fprintln(&sb, source.Line(t))
	}
	return sb.String()
}

// msgHelp is what help <tool> prints.
func msgHelp(cmd string, t source.Tool) string {
	var out strings.Builder
	fmt.Fprintf(&out, "%s %s: %s\n", cmd, t.Name, strings.TrimSpace(t.Summary))
	if d := strings.TrimSpace(t.Description); d != "" {
		fmt.Fprintf(&out, "\n%s\n", d)
	}
	fmt.Fprintf(&out, "\nInput, one JSON object (JSON Schema):\n%s\n", indent(t.InputSchema))
	if len(t.OutputSchema) > 0 {
		fmt.Fprintf(&out, "\nResult (JSON Schema):\n%s\n", indent(t.OutputSchema))
	}
	return out.String()
}

func indent(raw json.RawMessage) string {
	var b bytes.Buffer
	if json.Indent(&b, raw, "", "  ") != nil {
		return string(raw)
	}
	return b.String()
}

// broker is a client for the runtime's broker, scoped to one source.
type broker struct {
	c      *http.Client
	source string
}

// input builds the JSON object a call sends, F-CALL-02's step 2: from the
// single JSON argument, the name=value arguments, or stdin, and {} if
// there is none. Stdin that is a pipe or a file but holds nothing is an
// error (R-CALL-04).
func (b broker) input(tool string, args []string, stdin io.Reader) ([]byte, error) {
	// 2.
	if len(args) == 1 && strings.HasPrefix(strings.TrimSpace(args[0]), "{") { //nolint:gosec // len(args) is 1
		return []byte(args[0]), nil //nolint:gosec // as above
	}
	if len(args) == 0 {
		if stdin == nil {
			return []byte("{}"), nil
		}
		data, err := io.ReadAll(stdin)
		if err != nil {
			return nil, fmt.Errorf(msgReadStdin+": %w", err) // E2
		}
		if len(bytes.TrimSpace(data)) == 0 {
			return nil, fmt.Errorf(msgEmptyStdin, b.source, tool) // E2 · R-CALL-04
		}
		return data, nil
	}
	for _, a := range args {
		name, _, ok := strings.Cut(a, "=")
		switch { // E2
		case strings.HasPrefix(a, "-"):
			return nil, fmt.Errorf(msgNoOption, b.source, tool, a)
		case strings.HasPrefix(strings.TrimSpace(a), "{"):
			return nil, errors.New(msgBothForms)
		case !ok || name == "":
			return nil, fmt.Errorf(msgNotNameValue, a)
		}
	}
	t, err := b.tool(tool)
	if err != nil {
		return nil, err
	}
	types := map[string]string{}
	for _, f := range source.FieldsOf(t.InputSchema) {
		types[f.Name] = f.Type
	}
	var buf bytes.Buffer
	buf.WriteByte('{')
	seen := map[string]bool{}
	for i, a := range args {
		name, value, _ := strings.Cut(a, "=")
		if seen[name] {
			return nil, fmt.Errorf(msgFieldTwice, name) // E2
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
// schema gives; a value that does not fit is sent as a string (R-CALL-05).
// A list or an object that is not JSON is an error.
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
			return nil, errors.New(msgFieldAsJSON(name, typ))
		}
		return []byte(value), nil
	default:
	}
	return json.Marshal(value)
}

func (b broker) url(parts ...string) string {
	u := "http://broker/v1/sources/" + url.PathEscape(b.source)
	if len(parts) > 0 {
		u += "/tools/" + url.PathEscape(parts[0])
	}
	return u
}

func (b broker) tools() ([]source.Tool, error) {
	data, _, err := b.send(http.MethodGet, b.url(), nil)
	if err != nil {
		return nil, err
	}
	var v struct {
		Tools []source.Tool `json:"tools"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return nil, fmt.Errorf(msgListTools+": %w", err)
	}
	return v.Tools, nil
}

// tool returns the source's tool named name: F-CALL-02 and F-CALL-08 E3
// when it has none.
func (b broker) tool(name string) (source.Tool, error) {
	list, err := b.tools()
	if err != nil {
		return source.Tool{}, err
	}
	for _, t := range list {
		if t.Name == name {
			return t, nil
		}
	}
	return source.Tool{}, fmt.Errorf(msgNoTool, b.source, name, b.source) // E3
}

// call makes a call. after is what to print after the result, on
// stderr: the values it hid, then where its attachments are.
func (b broker) call(tool string, input []byte) (result []byte, pending bool, background string, after [2]string, err error) {
	data, h, err := b.send(http.MethodPost, b.url(tool), input)
	if err != nil {
		return nil, false, "", after, err
	}
	after[0], _ = url.PathUnescape(h.Get("Agent-Hidden"))
	after[1], _ = url.PathUnescape(h.Get("Agent-Attached"))
	return data, h.Get("Agent-Pending") == "true", h.Get("Agent-Background"), after, nil
}

func (b broker) send(method, u string, body []byte) ([]byte, http.Header, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, u, rd) //nolint:gosec,noctx // u is the broker's; the call lasts as long as the command
	if err != nil {
		return nil, nil, err
	}
	// A relative path in a field that takes a file is from here (F-CALL-05).
	if wd, werr := os.Getwd(); werr == nil {
		req.Header.Set("Agent-Cwd", wd)
	}
	// The tool call whose command this is (R-CALL-16).
	if id := os.Getenv("AGENT_TOOL_CALL"); id != "" {
		req.Header.Set("Agent-Tool-Call", id)
	}
	resp, err := b.c.Do(req) //nolint:gosec // as above
	if err != nil {
		if ue, ok := errors.AsType[*url.Error](err); ok {
			err = ue.Err
		}
		return nil, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, nil, errors.New(strings.TrimSpace(string(data)))
	}
	return bytes.TrimRight(data, "\n"), resp.Header, nil
}
