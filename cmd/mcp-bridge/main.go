// Command mcp-bridge connects an agent to a running engine (blueprint §10,
// Agent Ergonomics). It speaks MCP over stdio to the agent and the agent
// API protocol (contracts/agent) over the engine's local socket. The
// agent's tooling launches the bridge, not the engine, so the engine
// outlives the agent and the agent outlives an engine relaunch: after a
// lost connection the next call reconnects and opens a new session.
//
//	mcp-bridge -socket /path/agent.sock -agent builder -token-file ~/.god3/builder.token
//
// The token never appears on the command line or in logs: -token-file
// names a file (0600 on Unix) holding either the token alone or the
// engine's token file ({"tokens": [{"agent_id", "token", "scopes"}]}),
// from which the entry of -agent is used. Flags fall back to the
// environment variables GOD3_AGENT_SOCKET, GOD3_AGENT_ID and
// GOD3_AGENT_TOKEN_FILE.
//
// The tools are the API's method groups (help, session, schema, world,
// cmd, viewport, sim, assets, logs); each takes "op" (the method within
// the group) and the method's parameters. A capture comes back as an MCP
// image. Errors come back as tool errors whose text is JSON with the
// stable code.
package main

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/trogonengine/trogon/contracts/agent"
	"github.com/trogonengine/trogon/core"
)

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "mcp-bridge:", err)
		os.Exit(1)
	}
}

// MCP protocol versions the bridge answers with; the newest is the
// default.
func protocolVersions() []string { return []string{"2025-06-18", "2025-03-26", "2024-11-05"} }

// maxLine caps one MCP message from the agent.
const maxLine = 64 << 20

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("mcp-bridge", flag.ContinueOnError)
	fs.SetOutput(stderr)
	socket := fs.String("socket", os.Getenv("GOD3_AGENT_SOCKET"), "the engine's agent API socket")
	agentID := fs.String("agent", os.Getenv("GOD3_AGENT_ID"), "agent ID")
	tokenFile := fs.String("token-file", os.Getenv("GOD3_AGENT_TOKEN_FILE"), "file holding the agent's token (0600)")
	timeout := fs.Duration("timeout", 2*time.Minute, "longest wait for one engine call")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *socket == "" || *agentID == "" || *tokenFile == "" {
		return errors.New("-socket, -agent and -token-file are required")
	}
	token, err := readToken(*tokenFile, *agentID)
	if err != nil {
		return err
	}
	b := &bridge{
		eng: &engine{socket: *socket, agentID: *agentID, token: token, timeout: *timeout},
		out: bufio.NewWriter(stdout),
		log: newLogger(stderr, token),
	}
	defer b.eng.close()
	sc := bufio.NewScanner(stdin)
	sc.Buffer(make([]byte, 0, 64<<10), maxLine)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		if err := b.handle(line); err != nil {
			return err
		}
	}
	return sc.Err()
}

// newLogger returns the bridge's logger on w: the token, and anything
// shaped like a secret, is masked in every message before it is written
// (blueprint §10, §15.9: tokens are never logged).
func newLogger(w io.Writer, token string) *slog.Logger {
	return slog.New(core.NewRedactHandler(slog.NewTextHandler(w, nil), token))
}

// readToken reads the agent's token from a file only its owner may read.
func readToken(path, agentID string) (string, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("token file %s has mode %v; it must be 0600", path, fi.Mode().Perm())
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '{' {
		var f struct {
			Tokens []struct {
				AgentID string `json:"agent_id"`
				Token   string `json:"token"`
			} `json:"tokens"`
		}
		if err := json.Unmarshal(b, &f); err != nil {
			return "", fmt.Errorf("token file %s: malformed JSON", path)
		}
		for _, t := range f.Tokens {
			if t.AgentID == agentID {
				return t.Token, nil
			}
		}
		return "", fmt.Errorf("token file %s has no token for agent %q", path, agentID)
	}
	return string(b), nil
}

// bridge answers the agent's MCP messages.
type bridge struct {
	eng *engine
	out *bufio.Writer
	log *slog.Logger
}

// rpcMessage is an incoming MCP message.
type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

func (b *bridge) handle(line []byte) error {
	var m rpcMessage
	if err := json.Unmarshal(line, &m); err != nil {
		return b.reply(rpcResponse{ID: json.RawMessage("null"), Error: &rpcError{Code: agent.CodeParseError, Message: "malformed JSON"}})
	}
	if len(m.ID) == 0 {
		return nil // a notification: initialized, cancelled
	}
	switch m.Method {
	case "initialize":
		return b.reply(rpcResponse{ID: m.ID, Result: b.initialize(m.Params)})
	case "ping":
		return b.reply(rpcResponse{ID: m.ID, Result: struct{}{}})
	case "tools/list":
		return b.reply(rpcResponse{ID: m.ID, Result: map[string]any{"tools": tools()}})
	case "tools/call":
		res, rerr := b.callTool(m.Params)
		if rerr != nil {
			return b.reply(rpcResponse{ID: m.ID, Error: rerr})
		}
		return b.reply(rpcResponse{ID: m.ID, Result: res})
	}
	return b.reply(rpcResponse{ID: m.ID, Error: &rpcError{Code: agent.CodeMethodNotFound, Message: "unknown method " + strconv.Quote(m.Method)}})
}

func (b *bridge) reply(r rpcResponse) error {
	r.JSONRPC = agent.JSONRPCVersion
	out, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if _, err := b.out.Write(append(out, '\n')); err != nil {
		return err
	}
	return b.out.Flush()
}

func (b *bridge) initialize(params json.RawMessage) any {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	_ = json.Unmarshal(params, &p)
	version := protocolVersions()[0]
	if slices.Contains(protocolVersions(), p.ProtocolVersion) {
		version = p.ProtocolVersion
	}
	return map[string]any{
		"protocolVersion": version,
		"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
		"serverInfo":      map[string]any{"name": "god3-mcp-bridge", "version": agent.APIVersion},
		"instructions":    "god3 engine agent API. Call the help tool with op \"guide\" first. Every call names its world.",
	}
}

// bridged reports whether the agent may call a method through the
// bridge: the bridge opens and closes the session itself.
func bridged(m agent.MethodInfo) bool {
	return m.Name != agent.MethodSessionOpen && m.Name != agent.MethodSessionClose
}

// tool is one MCP tool: one method group.
type tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// tools returns the grouped tool list, built from the method table.
func tools() []tool {
	var out []tool
	index := map[string]int{}
	for _, m := range agent.Methods() {
		if !bridged(m) {
			continue
		}
		i, ok := index[m.Group()]
		if !ok {
			i = len(out)
			index[m.Group()] = i
			out = append(out, tool{Name: m.Group(), InputSchema: map[string]any{
				"type":                 "object",
				"required":             []string{"op"},
				"additionalProperties": true,
			}})
		}
		t := &out[i]
		if t.Description != "" {
			t.Description += "\n"
		}
		t.Description += m.Op() + ": " + m.Doc
		props, _ := t.InputSchema["properties"].(map[string]any)
		if props == nil {
			props = map[string]any{
				"op":    map[string]any{"type": "string", "enum": []string{}},
				"world": map[string]any{"type": "string", "description": "edit:<doc>, ws:<id> or pie"},
			}
			t.InputSchema["properties"] = props
		}
		op := props["op"].(map[string]any)
		op["enum"] = append(op["enum"].([]string), m.Op())
	}
	for i := range out {
		out[i].Description += "\nOther parameters are the method's; see help op guide and schema op commands."
	}
	return out
}

type content struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
}

type toolResult struct {
	Content []content `json:"content"`
	IsError bool      `json:"isError,omitempty"`
}

// callTool forwards a tool call to the engine.
func (b *bridge) callTool(params json.RawMessage) (*toolResult, *rpcError) {
	var p struct {
		Name      string                     `json:"name"`
		Arguments map[string]json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, &rpcError{Code: agent.CodeInvalidParams, Message: "malformed tools/call parameters"}
	}
	var op string
	if raw, ok := p.Arguments["op"]; ok {
		if err := json.Unmarshal(raw, &op); err != nil {
			return nil, &rpcError{Code: agent.CodeInvalidParams, Message: "op must be a string"}
		}
	}
	delete(p.Arguments, "op")
	m, ok := agent.Method(p.Name + "." + op)
	if !ok || !bridged(m) {
		return nil, &rpcError{Code: agent.CodeInvalidParams, Message: fmt.Sprintf("unknown tool %q with op %q; see tools/list", p.Name, op)}
	}
	if p.Arguments == nil {
		p.Arguments = map[string]json.RawMessage{}
	}
	args, _ := json.Marshal(p.Arguments)
	result, aerr, err := b.eng.call(m.Name, args)
	if err != nil {
		b.log.Warn("mcp-bridge: engine connection failed", "err", err)
		return errorResult(core.CodeRestarting, "the engine is not reachable ("+err.Error()+"); the next call reconnects", 1000, nil), nil
	}
	if aerr != nil {
		code, retry, details := core.CodeInternal, int64(0), []string(nil)
		if aerr.Data != nil {
			code, retry, details = aerr.Data.Code, aerr.Data.RetryAfterMS, aerr.Data.Details
		}
		return errorResult(code, aerr.Message, retry, details), nil
	}
	if m.Name == agent.MethodViewportCapture {
		return captureResult(result), nil
	}
	return &toolResult{Content: []content{{Type: "text", Text: string(result)}}}, nil
}

func errorResult(code core.ErrorCode, msg string, retry int64, details []string) *toolResult {
	b, _ := json.Marshal(struct {
		Code         core.ErrorCode `json:"code"`
		Message      string         `json:"message"`
		RetryAfterMS int64          `json:"retry_after_ms,omitempty"`
		Details      []string       `json:"details,omitempty"`
	}{code, msg, retry, details})
	return &toolResult{IsError: true, Content: []content{{Type: "text", Text: string(b)}}}
}

// captureResult turns a capture into an MCP image and the remaining
// fields as text.
func captureResult(result json.RawMessage) *toolResult {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(result, &fields); err != nil {
		return &toolResult{Content: []content{{Type: "text", Text: string(result)}}}
	}
	var png []byte
	_ = json.Unmarshal(fields["png"], &png)
	delete(fields, "png")
	text, _ := json.Marshal(fields)
	return &toolResult{Content: []content{
		{Type: "image", Data: base64.StdEncoding.EncodeToString(png), MimeType: "image/png"},
		{Type: "text", Text: string(text)},
	}}
}

// engine is the connection to the engine's agent API, opened on first use
// and again after it breaks.
type engine struct {
	socket, agentID, token string
	timeout                time.Duration

	conn net.Conn
	r    *bufio.Reader
	id   int
}

func (e *engine) close() {
	if e.conn != nil {
		_ = e.conn.Close()
		e.conn = nil
	}
}

// connect dials the socket and opens the session. A refused session
// (a bad token: denied) is returned as the engine's error.
func (e *engine) connect() (*agent.Error, error) {
	conn, err := net.DialTimeout("unix", e.socket, 5*time.Second)
	if err != nil {
		return nil, err
	}
	e.conn, e.r = conn, bufio.NewReaderSize(conn, 1<<20)
	params, _ := json.Marshal(agent.OpenParams{AgentID: e.agentID, Token: e.token, APIVersion: agent.APIVersion})
	_, aerr, err := e.roundTrip(agent.MethodSessionOpen, params)
	if err != nil || aerr != nil {
		e.close()
	}
	return aerr, err
}

// call sends one request, connecting first if needed. A broken
// connection is dropped, so the next call reconnects; the request is not
// retried here, because only the agent knows whether it is safe to repeat
// (it is, with an idempotency key).
func (e *engine) call(method string, params json.RawMessage) (json.RawMessage, *agent.Error, error) {
	if e.conn == nil {
		if aerr, err := e.connect(); err != nil || aerr != nil {
			return nil, aerr, err
		}
	}
	return e.roundTrip(method, params)
}

func (e *engine) roundTrip(method string, params json.RawMessage) (json.RawMessage, *agent.Error, error) {
	e.id++
	id := json.RawMessage(strconv.Itoa(e.id))
	req, _ := json.Marshal(agent.Request{JSONRPC: agent.JSONRPCVersion, ID: id, Method: method, Params: params})
	_ = e.conn.SetDeadline(time.Now().Add(e.timeout))
	if _, err := e.conn.Write(append(req, '\n')); err != nil {
		e.close()
		return nil, nil, err
	}
	line, err := e.r.ReadBytes('\n')
	if err != nil {
		e.close()
		return nil, nil, err
	}
	var resp agent.Response
	if err := json.Unmarshal(line, &resp); err != nil {
		e.close()
		return nil, nil, fmt.Errorf("malformed response from the engine")
	}
	if !bytes.Equal(resp.ID, id) && !strings.EqualFold(string(resp.ID), "null") {
		e.close()
		return nil, nil, fmt.Errorf("response out of order")
	}
	return resp.Result, resp.Error, nil
}
