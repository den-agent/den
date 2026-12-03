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
// stderr, with exit code 1. A call that returns nothing writes "ok" to
// stderr, and one the source accepted but has not finished writes
// "accepted, not finished yet", so that stdout stays JSON for jq and the
// model still sees what happened (experiment 0009). A call to a
// background tool writes only that it was accepted, on stderr: its
// result comes later (experiment 0020). Where the files that came with a
// result were saved is written to stderr after it.
//
// Linked as agent-run, it starts a subagent with a fresh context
// (experiment 0054):
//
//	agent-run '<task>'   the task as its words; it can also come on stdin
//
// The broker runs the subagent outside the sandbox and answers with its last
// text, which goes to stdout.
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

	"github.com/den-agent/harness/source"
)

func main() {
	var stdin io.Reader
	// Input is read from stdin only when stdin is a pipe or a file. A
	// command run without input has /dev/null as stdin, which is a
	// character device like a terminal.
	if st, err := os.Stdin.Stat(); err == nil && st.Mode()&os.ModeCharDevice == 0 {
		stdin = os.Stdin
	}
	cmd := filepath.Base(os.Args[0])
	timeout := 10 * time.Minute
	if cmd == agentRun {
		timeout = 0 // a subagent runs as long as its work takes; a job if it outlasts bash's timeout
	}
	if err := run(cmd, os.Args[1:], stdin, os.Stdout, os.Stderr, client(timeout)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// client returns an HTTP client that connects to the broker's socket.
func client(timeout time.Duration) *http.Client {
	sock := os.Getenv("AGENT_TOOLS_SOCKET")
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			if sock == "" {
				return nil, errors.New(msgNoSocket)
			}
			return (&net.Dialer{}).DialContext(ctx, "unix", sock)
		}},
	}
}

func run(cmd string, args []string, stdin io.Reader, out, notes io.Writer, c *http.Client) error {
	if cmd == "agent-tool" {
		return errors.New(msgNotASource)
	}
	switch cmd {
	case agentRun:
		return runSubagent(args, stdin, notes, out, c)
	case agentSteer:
		return steerSubagent(args, stdin, notes, c)
	case agentStop:
		return stopSubagent(args, notes, c)
	default:
	}
	b := broker{c: c, source: cmd}
	if len(args) == 0 || isHelp(args[0]) || (args[0] == "help" && len(args) == 1) {
		list, err := b.tools()
		if err != nil {
			return err
		}
		_, err = io.WriteString(out, msgToolList(cmd, list))
		return err
	}
	if args[0] == "help" {
		if len(args) != 2 {
			return fmt.Errorf(msgHelpUsage, cmd)
		}
		t, err := b.tool(args[1])
		if err != nil {
			return err
		}
		_, err = io.WriteString(out, msgHelp(cmd, t))
		return err
	}
	input, err := b.input(args[0], args[1:], stdin)
	if err != nil {
		return err
	}
	result, pending, background, attached, err := b.call(args[0], input)
	if err != nil {
		return err
	}
	if background != "" {
		_, err = fmt.Fprintf(notes, msgBackground+"\n", background)
		return err
	}
	if len(result) > 0 {
		if _, err = out.Write(append(result, '\n')); err != nil {
			return err
		}
	}
	switch {
	case pending:
		_, err = fmt.Fprintf(notes, msgPending+"\n", b.source, args[0])
	case len(result) == 0:
		_, err = fmt.Fprintf(notes, msgDone+"\n", b.source, args[0])
	default:
	}
	if err == nil && attached != "" {
		_, err = fmt.Fprintln(notes, attached)
	}
	return err
}

// What agent-tool says about a call's outcome when its result does not.
// Each names the source and the tool, so a note that comes through a pipe
// reads as the tool's, not as another command's (experiment 0025).
const (
	msgDone    = "%s %s: ok, no result"
	msgPending = "%s %s: accepted, not finished yet"
	// msgBackground is what a call to a background tool says at once
	// (experiment 0020).
	msgBackground = "went on in the background as %s, not finished yet: its result comes after you answer. Do not wait for it, and in your answer, say it is under way, not done; once its result comes, say in a line what it did"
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

// subagentAnswer is the second line of the broker's answer to POST
// /v1/agents; the first gives the subagent's id.
type subagentAnswer struct {
	ID     string `json:"id,omitempty"`
	Answer string `json:"answer"`
	Stop   string `json:"stop,omitempty"`
	Error  string `json:"error,omitempty"`
}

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

// runSubagent starts a subagent, a fork with --fork, with the task in args, or on stdin, says its
// id on stderr once it has started, and prints its answer. A subagent that
// ended without answering is an error; one that answered but stopped
// short says so on stderr.
func runSubagent(args []string, stdin io.Reader, notes, out io.Writer, c *http.Client) error {
	fork := len(args) > 0 && args[0] == "--fork" // a subagent that reads the turn so far (experiment 0062)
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
	dec := json.NewDecoder(resp.Body)
	var started, a subagentAnswer
	if err = dec.Decode(&started); err != nil {
		return err
	}
	if _, err = fmt.Fprintf(notes, msgSubagentStarted+"\n", started.ID); err != nil {
		return err
	}
	if err = dec.Decode(&a); err != nil {
		return fmt.Errorf(msgSubagentNoAnswer, err)
	}
	why := a.Error
	if why == "" && a.Stop != "" && a.Stop != "done" {
		why = a.Stop
	}
	if strings.TrimSpace(a.Answer) == "" {
		return fmt.Errorf(msgSubagentNoAnswer, why)
	}
	if _, err = fmt.Fprintln(out, strings.TrimSpace(a.Answer)); err != nil {
		return err
	}
	if why != "" {
		_, err = fmt.Fprintf(notes, msgSubagentStopped+"\n", why)
	}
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
	msgSubagentUsage    = "usage: agent-run '<task>', or the task on stdin"
	msgSubagentStarted  = "agent-run: %s started"
	msgSubagentNoAnswer = "the subagent ended without an answer: %s"
	msgSubagentStopped  = "the subagent stopped before it finished: %s"
	msgSteerUsage       = "usage: agent-steer <id> '<message>', or the message on stdin"
	msgSteered          = "agent-steer: %s reads it before its next step"
	msgStopUsage        = "usage: agent-stop <id>"
	msgSubagentEnded    = "agent-stop: %s ended"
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
	fmt.Fprintf(&sb, "Tools of %s (%s help <tool> shows one). ? marks an optional field, [] a list, {} an object, =a|b its values, =1..50 its range; → the shape of the result.\n", cmd, cmd)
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

// input builds the JSON object a call sends. It comes from the single JSON
// argument, the name=value arguments, or stdin, and is {} if there is
// none. Stdin that is a pipe or a file but holds nothing is an error, not
// {}: it is what the command before this one in a pipe printed, and
// nothing means that command failed or found nothing, so the call must
// not go out with an empty input.
func (b broker) input(tool string, args []string, stdin io.Reader) ([]byte, error) {
	if len(args) == 1 && strings.HasPrefix(strings.TrimSpace(args[0]), "{") { //nolint:gosec // len(args) is 1
		return []byte(args[0]), nil //nolint:gosec // as above
	}
	if len(args) == 0 {
		if stdin == nil {
			return []byte("{}"), nil
		}
		data, err := io.ReadAll(stdin)
		if err != nil {
			return nil, fmt.Errorf(msgReadStdin+": %w", err)
		}
		if len(bytes.TrimSpace(data)) == 0 {
			return nil, fmt.Errorf(msgEmptyStdin, b.source, tool)
		}
		return data, nil
	}
	for _, a := range args {
		name, _, ok := strings.Cut(a, "=")
		switch {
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
			return nil, fmt.Errorf(msgFieldTwice, name)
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
	return source.Tool{}, fmt.Errorf(msgNoTool, b.source, name, b.source)
}

// call makes a call. attached says where the result's attachments are.
func (b broker) call(tool string, input []byte) (result []byte, pending bool, background, attached string, err error) {
	data, h, err := b.send(http.MethodPost, b.url(tool), input)
	if err != nil {
		return nil, false, "", "", err
	}
	attached, _ = url.PathUnescape(h.Get("Agent-Attached"))
	return data, h.Get("Agent-Pending") == "true", h.Get("Agent-Background"), attached, nil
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
	// A relative path in a field that takes a file is from here.
	if wd, werr := os.Getwd(); werr == nil {
		req.Header.Set("Agent-Cwd", wd)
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
