// Command shopnexus calls the ShopNexus API from inside the sandbox. It
// reaches the server only through the broker's unix socket
// ($SHOPNEXUS_SOCKET), which adds the turn's token; it holds no secret.
//
// The commands are the API operations this turn may call. The server lists
// them (GET /v1/console/agent/operations), so the CLI never needs a new
// build when the API changes:
//
//	shopnexus                         list the commands
//	shopnexus help <command>          its parameters and body
//	shopnexus <command> [name=value ...] [--body JSON|@file]
//
// A command prints the answer's JSON body. An error answer goes to stderr
// and exits 1.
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
	"sort"
	"strings"
	"text/tabwriter"
	"time"
)

// operationsPath is where the server lists the operations of a turn.
const operationsPath = "/v1/console/agent/operations"

// The console API wants this header on every call; a cross-site form
// cannot set it.
const csrfHeader, csrfValue = "X-Requested-With", "shopnexus-console"

// Operation is one API operation as the server lists it.
type Operation struct {
	Name        string          `json:"name"`
	Method      string          `json:"method"`
	Path        string          `json:"path"`
	Summary     string          `json:"summary"`
	Description string          `json:"description,omitempty"`
	Approval    bool            `json:"approval"` // a change: it waits for a staff member's approval
	Parameters  []Parameter     `json:"parameters"`
	Body        json.RawMessage `json:"body,omitempty"` // the request body's JSON Schema
}

type Parameter struct {
	Name        string          `json:"name"`
	In          string          `json:"in"` // path or query
	Required    bool            `json:"required"`
	Description string          `json:"description,omitempty"`
	Schema      json.RawMessage `json:"schema,omitempty"`
}

func main() {
	if err := run(os.Args[1:], os.Stdout, client()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// client talks HTTP to the broker's socket.
func client() *http.Client {
	sock := os.Getenv("SHOPNEXUS_SOCKET")
	return &http.Client{
		Timeout: 2 * time.Minute,
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			if sock == "" {
				return nil, errors.New("SHOPNEXUS_SOCKET is not set: the ShopNexus API is not available in this conversation")
			}
			return (&net.Dialer{}).DialContext(ctx, "unix", sock)
		}},
	}
}

func run(args []string, out io.Writer, c *http.Client) error {
	ops, err := operations(c)
	if err != nil {
		return err
	}
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		list(out, ops)
		return nil
	}
	if args[0] == "help" {
		if len(args) != 2 {
			return errors.New("usage: shopnexus help <command>")
		}
		op, err := find(ops, args[1])
		if err != nil {
			return err
		}
		help(out, op)
		return nil
	}
	op, err := find(ops, args[0])
	if err != nil {
		return err
	}
	return call(c, out, op, args[1:])
}

func operations(c *http.Client) ([]Operation, error) {
	req, err := http.NewRequest(http.MethodGet, "http://shopnexus"+operationsPath, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set(csrfHeader, csrfValue)
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("list the commands: %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	var v struct {
		Operations []Operation `json:"operations"`
	}
	if err := json.Unmarshal(body, &v); err != nil {
		return nil, fmt.Errorf("list the commands: %w", err)
	}
	sort.Slice(v.Operations, func(i, j int) bool { return v.Operations[i].Name < v.Operations[j].Name })
	return v.Operations, nil
}

func find(ops []Operation, name string) (Operation, error) {
	for _, op := range ops {
		if op.Name == name {
			return op, nil
		}
	}
	return Operation{}, fmt.Errorf("no command %q in this conversation; run shopnexus to list them", name)
}

func list(out io.Writer, ops []Operation) {
	fmt.Fprintln(out, "Commands (shopnexus help <command> shows its parameters). [approval] marks a change that waits for a staff member's approval.")
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	for _, op := range ops {
		mark := ""
		if op.Approval {
			mark = "[approval] "
		}
		fmt.Fprintf(w, "  %s\t%s%s\n", op.Name, mark, op.Summary)
	}
	w.Flush()
}

func help(out io.Writer, op Operation) {
	fmt.Fprintf(out, "%s: %s\n", op.Name, op.Summary)
	if op.Approval {
		fmt.Fprintln(out, "A change: it is not done when the command returns, but waits for a staff member's approval.")
	}
	fmt.Fprintf(out, "%s %s\n", op.Method, op.Path)
	if op.Description != "" {
		fmt.Fprintf(out, "\n%s\n", strings.TrimSpace(op.Description))
	}
	if len(op.Parameters) > 0 {
		fmt.Fprintln(out, "\nParameters, as name=value:")
		for _, p := range op.Parameters {
			req := ""
			if p.Required {
				req = ", required"
			}
			fmt.Fprintf(out, "  %s (%s%s) %s %s\n", p.Name, p.In, req, compact(p.Schema), p.Description)
		}
	}
	if len(op.Body) > 0 {
		fmt.Fprintf(out, "\nBody (--body '<json>' or --body @file), JSON Schema:\n%s\n", indent(op.Body))
	}
	fmt.Fprintf(out, "\nExample: shopnexus %s%s\n", op.Name, example(op))
}

func example(op Operation) string {
	var b strings.Builder
	for _, p := range op.Parameters {
		if p.Required {
			fmt.Fprintf(&b, " %s=...", p.Name)
		}
	}
	if len(op.Body) > 0 {
		b.WriteString(" --body '{...}'")
	}
	return b.String()
}

func compact(raw json.RawMessage) string {
	var b bytes.Buffer
	if json.Compact(&b, raw) != nil {
		return ""
	}
	return b.String()
}

func indent(raw json.RawMessage) string {
	var b bytes.Buffer
	if json.Indent(&b, raw, "", "  ") != nil {
		return string(raw)
	}
	return b.String()
}

// call sends op with its arguments: name=value for each parameter, and
// --body for the body.
func call(c *http.Client, out io.Writer, op Operation, args []string) error {
	params := map[string]Parameter{}
	for _, p := range op.Parameters {
		params[p.Name] = p
	}
	path, query := op.Path, url.Values{}
	var body []byte
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--body" || strings.HasPrefix(a, "--body=") {
			v, ok := strings.CutPrefix(a, "--body=")
			if !ok {
				if i+1 == len(args) {
					return errors.New("--body needs a value: '<json>' or @file")
				}
				i++
				v = args[i]
			}
			b, err := readBody(v)
			if err != nil {
				return err
			}
			body = b
			continue
		}
		name, value, ok := strings.Cut(a, "=")
		if !ok {
			return fmt.Errorf("argument %q: want name=value or --body; see shopnexus help %s", a, op.Name)
		}
		p, known := params[name]
		if !known {
			return fmt.Errorf("%s has no parameter %q; see shopnexus help %s", op.Name, name, op.Name)
		}
		if p.In == "path" {
			path = strings.ReplaceAll(path, "{"+name+"}", url.PathEscape(value))
		} else {
			query.Add(name, value)
		}
	}
	var missing []string
	for _, p := range op.Parameters {
		if p.Required && (p.In == "path" && strings.Contains(path, "{"+p.Name+"}") || p.In == "query" && !query.Has(p.Name)) {
			missing = append(missing, p.Name)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%s needs %s; see shopnexus help %s", op.Name, strings.Join(missing, ", "), op.Name)
	}
	if len(op.Body) > 0 && body == nil && op.Method != http.MethodGet {
		body = []byte("{}")
	}
	u := "http://shopnexus" + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequest(op.Method, u, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set(csrfHeader, csrfValue)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		return fmt.Errorf("%s: %s", resp.Status, strings.TrimSpace(string(data)))
	}
	if len(bytes.TrimSpace(data)) == 0 {
		fmt.Fprintln(out, `{"ok":true}`)
		return nil
	}
	_, err = out.Write(append(bytes.TrimRight(data, "\n"), '\n'))
	return err
}

func readBody(v string) ([]byte, error) {
	if file, ok := strings.CutPrefix(v, "@"); ok {
		b, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		v = string(b)
	}
	if !json.Valid([]byte(v)) {
		return nil, errors.New("--body is not valid JSON")
	}
	return []byte(v), nil
}
