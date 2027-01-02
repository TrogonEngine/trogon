// Package agent is the contract of the engine's agent API (blueprint §10):
// the wire protocol that plugins/agentapi serves and cmd/mcp-bridge
// speaks, the method table, scopes, limits, world names and the request
// and response shapes. The editor (M5) and tests use the same types.
//
// # Transport
//
// JSON-RPC 2.0, one message per line (newline-delimited JSON), over
// stdio, a Unix socket with 0600 permissions, or (later) a Windows named
// pipe. HTTP is not served. MCP's stdio transport uses the same framing,
// so the bridge passes JSON through without re-framing.
//
// # Errors
//
// A failed call returns a JSON-RPC error whose data carries one of the
// stable codes of core's error policy ([core.ErrorCode]: conflict, busy,
// invalid, denied, quota, not_found, restarting, internal) and, for busy
// and quota, how long to wait. Programs branch on data.code, never on the
// message.
//
// # Metadata
//
// Every result and every error's data carries [Meta]: the revision of the
// world the call named, the schema epoch and the server epoch.
package agent

import (
	"encoding/json"
	"strings"

	"github.com/trogonengine/trogon/foundation/core"
)

// APIVersion is the agent API version, MAJOR.MINOR.PATCH. Within one major
// version changes are additive only (blueprint §15.9). Version 0 is the
// headless API of M2.
const APIVersion = "0.1.0"

// Capability is the plugin capability of an agent API server.
const Capability core.Capability = "agent.api"

// JSONRPCVersion is the "jsonrpc" member of every message.
const JSONRPCVersion = "2.0"

// JSON-RPC error codes. Engine errors use CodeServerError and put the
// stable code in [ErrorData.Code].
const (
	CodeParseError     = -32700
	CodeInvalidRequest = -32600
	CodeMethodNotFound = -32601
	CodeInvalidParams  = -32602
	CodeServerError    = -32000
)

// Request is a JSON-RPC request. A request without an ID is a
// notification; the server defines none, so it ignores them.
type Request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// Response is a JSON-RPC response: Result or Error.
type Response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *Error          `json:"error,omitempty"`
}

// Error is a JSON-RPC error object.
type Error struct {
	Code    int        `json:"code"`
	Message string     `json:"message"`
	Data    *ErrorData `json:"data,omitempty"`
}

// Error returns the stable code and the message.
func (e *Error) Error() string {
	if e.Data != nil {
		return string(e.Data.Code) + ": " + e.Message
	}
	return e.Message
}

// ErrorData is the data of every error the server returns.
type ErrorData struct {
	// Code is the stable error code; it tells the agent what to do next.
	Code core.ErrorCode `json:"code"`
	// RetryAfterMS is how long to wait before retrying, for busy and
	// quota; 0 otherwise.
	RetryAfterMS int64 `json:"retry_after_ms,omitempty"`
	// Details lists every problem found, for a batch that failed
	// validation (all errors at once, conventions E4).
	Details []string `json:"details,omitempty"`
	Meta
}

// Meta is carried by every result and every error (blueprint §10:
// "Every response carries {revision, schema_epoch, server_epoch}").
type Meta struct {
	// Revision is the revision of the world the call named, or 0 for a
	// call that named none.
	Revision uint64 `json:"revision"`
	// SchemaEpoch changes whenever the component schemas change: the
	// registry hash, 16 hex digits.
	SchemaEpoch string `json:"schema_epoch"`
	// ServerEpoch identifies one run of the server. A different value
	// means the engine restarted: sessions, cursors and leases are gone.
	ServerEpoch string `json:"server_epoch"`
}

// Stamp sets the schema and server epochs and keeps the revision. Every
// result type embeds Meta, so a server stamps any result through it.
func (m *Meta) Stamp(schemaEpoch, serverEpoch string) {
	m.SchemaEpoch, m.ServerEpoch = schemaEpoch, serverEpoch
}

// Scope is a permission a session holds (blueprint §10): read, sim,
// capture, files, build, or edit:<scene>. The scope edit:* holds every
// edit:<scene>; it is meant for a single trusted agent, such as a headless
// run building a level.
type Scope string

// The scopes.
const (
	ScopeRead    Scope = "read"
	ScopeSim     Scope = "sim"
	ScopeCapture Scope = "capture"
	ScopeFiles   Scope = "files"
	ScopeBuild   Scope = "build"
	ScopeEditAll Scope = "edit:*"
)

// EditScope returns the scope that allows writes to the edit world of
// document doc.
func EditScope(doc string) Scope { return Scope(editPrefix + doc) }

// Valid reports whether s is a known scope.
func (s Scope) Valid() bool {
	switch s {
	case ScopeRead, ScopeSim, ScopeCapture, ScopeFiles, ScopeBuild, ScopeEditAll:
		return true
	}
	doc, ok := strings.CutPrefix(string(s), editPrefix)
	return ok && validDoc(doc)
}

// Holds reports whether a session with scopes has need.
func Holds(scopes []Scope, need Scope) bool {
	for _, s := range scopes {
		if s == need || (s == ScopeEditAll && strings.HasPrefix(string(need), editPrefix)) {
			return true
		}
	}
	return false
}

// WorldKind is what a world name names (blueprint §10, "Every call names
// its world").
type WorldKind uint8

// The world kinds.
const (
	// WorldEdit is "edit:<document>": the edit world of a document. It does
	// not tick; sim.* is refused on it.
	WorldEdit WorldKind = iota + 1
	// WorldWorkspace is "ws:<id>": an agent's own play world, where it may
	// simulate. It belongs to the session that created it.
	WorldWorkspace
	// WorldPIE is "pie": Play-in-Editor's clone. Batches sent to it are
	// ephemeral.
	WorldPIE
)

const (
	editPrefix      = "edit:"
	workspacePrefix = "ws:"
	pieName         = "pie"
	maxWorldName    = 128
)

// ParseWorld returns the kind of a world name and its document or
// workspace ID, and false for a malformed name. There is no implicit
// world: an empty name is malformed.
func ParseWorld(name string) (kind WorldKind, id string, ok bool) {
	if len(name) > maxWorldName {
		return 0, "", false
	}
	if name == pieName {
		return WorldPIE, "", true
	}
	if doc, found := strings.CutPrefix(name, editPrefix); found && validDoc(doc) {
		return WorldEdit, doc, true
	}
	if ws, found := strings.CutPrefix(name, workspacePrefix); found && validDoc(ws) {
		return WorldWorkspace, ws, true
	}
	return 0, "", false
}

// validDoc reports whether s is a document or workspace ID: 1 to 100
// characters of letters, digits, '-', '_', '.' and '/', not starting with
// '.' or '/'.
func validDoc(s string) bool {
	if s == "" || len(s) > 100 || s[0] == '.' || s[0] == '/' {
		return false
	}
	for i := range len(s) {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9',
			c == '-', c == '_', c == '.', c == '/':
		default:
			return false
		}
	}
	return true
}
