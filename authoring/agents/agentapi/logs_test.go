//go:build agentapi

package agentapi_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// lockedBuffer is a bytes.Buffer safe for the plugin's goroutines.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// lowToken is a session token of the kind detection by shape cannot
// catch: short and low in entropy. Only the plugin passing its tokens to
// the redact handler masks it.
const lowToken = "open-sesame-builder-0001"

// Secrets planted in log records.
const (
	plantedBearer = "Authorization: Bearer abcDEF123ghiJKL456mno"
	bearerCred    = "abcDEF123ghiJKL456mno"
	jwtHeader     = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9"
	jwtPayload    = "eyJzdWIiOiIxMjM0NTY3ODkwIiwibmFtZSI6IkpvaG4gRG9lIiwiaWF0IjoxNTE2MjM5MDIyfQ"
	jwtSignature  = "SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV_adQssw5c"
	plantedJWT    = jwtHeader + "." + jwtPayload + "." + jwtSignature
)

func builderTokens() []agentapi.Token {
	return []agentapi.Token{{AgentID: "builder", Token: lowToken, Scopes: allScopes()}}
}

// TestTokensNeverLogged (blueprint §15.9, "Secrets in logs"): a session
// whose requests echo its token back in errors (an unknown method named
// by it, an unknown parameter named by it, a world named by it, a refused
// session.open) never puts the token in the plugin's log, the audit log,
// or what logs.tail returns, while the records themselves are logged.
func TestTokensNeverLogged(t *testing.T) {
	var logs, audit lockedBuffer
	h := newHarness(t, agentapi.Config{Tokens: builderTokens(), Audit: &audit,
		Logger: slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))})
	c := h.connect()

	// Refused: the right token for another agent, and an unknown field
	// named by the token.
	c.fail(agent.MethodSessionOpen, agent.OpenParams{AgentID: "intruder", Token: lowToken}, core.CodeDenied)
	c.fail(agent.MethodSessionOpen, map[string]any{"agent_id": "builder", "token": lowToken, lowToken: 1}, core.CodeInvalid)
	// An unknown method named by the token, before and after the session.
	if resp := c.call(lowToken, struct{}{}); resp.Error == nil || resp.Error.Code != agent.CodeMethodNotFound {
		t.Fatalf("a method named by the token: %+v", resp)
	}
	c.ok(agent.MethodSessionOpen, agent.OpenParams{AgentID: "builder", Token: lowToken}, nil)
	c.fail(agent.MethodCmdBatch, map[string]any{"world": lowToken, "commands": []any{}}, core.CodeInvalid)
	c.fail(agent.MethodWorldTree, map[string]any{"world": "edit:" + lowToken}, core.CodeNotFound)
	c.fail(agent.MethodWorldList, map[string]any{"token": lowToken}, core.CodeInvalid)
	if resp := c.call("x."+lowToken, struct{}{}); resp.Error == nil {
		t.Fatal("an unknown method succeeded")
	}

	resp := c.call(agent.MethodLogsTail, agent.LogsParams{Level: "debug"})
	if resp.Error != nil {
		t.Fatalf("logs.tail: %v", resp.Error)
	}
	var tail agent.LogsResult
	if err := json.Unmarshal(resp.Result, &tail); err != nil {
		t.Fatal(err)
	}

	got := logs.String()
	if strings.Contains(got, lowToken) {
		t.Errorf("the plugin's log holds the token:\n%s", got)
	}
	// Seven calls failed and each was logged, its echo of the token
	// masked.
	if n := strings.Count(got, "agentapi: call failed"); n != 7 {
		t.Errorf("%d failed calls logged, want 7:\n%s", n, got)
	}
	if n := strings.Count(got, core.Redacted); n < 6 {
		t.Errorf("%d masked tokens in the log, want at least 6:\n%s", n, got)
	}
	if !strings.Contains(got, "level=WARN") || !strings.Contains(got, "unknown method") {
		t.Errorf("the refused session.open (warn) or the unknown method is not logged:\n%s", got)
	}
	if a := audit.String(); strings.Contains(a, lowToken) || !strings.Contains(a, `"method":"session.open"`) ||
		!strings.Contains(a, `"method":"logs.tail"`) {
		t.Errorf("audit log:\n%s", a)
	}
	// Without a ring from the host, logs.tail serves the plugin's own
	// messages at info and above: the refused session.open.
	if bytes.Contains(resp.Result, []byte(lowToken)) || len(tail.Records) != 1 ||
		tail.Records[0].Level != "WARN" || tail.Records[0].Message.Source != "log" {
		t.Errorf("logs.tail: %s", resp.Result)
	}
}

// TestLogsTail: logs.tail serves the host's ring, newest records last,
// with known tokens, bearer credentials and JWTs masked even when the
// logger that fed the ring knew none of them; it pages after a cursor,
// filters by level, honours the limit, the server's cap and the ring's
// bound, and reports what the ring dropped.
func TestLogsTail(t *testing.T) {
	ring := core.NewLogRing(8, 0, slog.LevelDebug)
	host := slog.New(ring.Handler()) // a logger that redacts nothing
	h := newHarness(t, agentapi.Config{Tokens: builderTokens(), Logs: ring,
		Limits: agent.Limits{MaxLogRecords: 4}})
	c := h.session("builder", lowToken)

	host.Info("asset loaded", "path", "levels/room.scene")
	host.Warn("upstream call failed", "request", plantedBearer)
	host.Error("session refused for "+lowToken, "jwt", plantedJWT)

	var res agent.LogsResult
	resp := c.call(agent.MethodLogsTail, agent.LogsParams{})
	if resp.Error != nil {
		t.Fatalf("logs.tail: %v", resp.Error)
	}
	for _, secret := range []string{lowToken, bearerCred, jwtHeader, jwtPayload, jwtSignature} {
		if bytes.Contains(resp.Result, []byte(secret)) {
			t.Errorf("logs.tail gave away %q: %s", secret, resp.Result)
		}
	}
	if err := json.Unmarshal(resp.Result, &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Records) != 3 || res.Truncated || res.NextCursor != "3" {
		t.Fatalf("tail: %s", resp.Result)
	}
	r0, r1, r2 := res.Records[0], res.Records[1], res.Records[2]
	if r0.Seq != 1 || r0.Level != "INFO" || r0.Message.Text != "asset loaded" || r0.Attrs.Text != "path=levels/room.scene" ||
		r0.Message.Source != "log" || r0.Time == "" {
		t.Errorf("record 1: %+v", r0)
	}
	if r1.Level != "WARN" || !strings.Contains(r1.Attrs.Text, "Authorization: "+core.Redacted) {
		t.Errorf("record 2: %+v", r1)
	}
	if r2.Message.Text != "session refused for "+core.Redacted || strings.Count(r2.Attrs.Text, core.Redacted) < 2 {
		t.Errorf("record 3: %+v", r2)
	}

	// Level filter and limit.
	res = agent.LogsResult{}
	c.ok(agent.MethodLogsTail, agent.LogsParams{Level: "warn"}, &res)
	if len(res.Records) != 2 || res.Records[0].Seq != 2 {
		t.Errorf("warn and above: %+v", res.Records)
	}
	res = agent.LogsResult{}
	c.ok(agent.MethodLogsTail, agent.LogsParams{Limit: 2}, &res)
	if len(res.Records) != 2 || !res.Truncated || res.Records[0].Seq != 2 || res.Records[1].Seq != 3 {
		t.Errorf("limit 2: %+v, truncated %v", res.Records, res.Truncated)
	}

	// Polling after a cursor returns only newer records, at most
	// MaxLogRecords a call, and goes on from next_cursor.
	cursor := "3"
	for i := range 5 {
		host.Info("tick", "i", i)
	}
	res = agent.LogsResult{}
	c.ok(agent.MethodLogsTail, agent.LogsParams{Cursor: cursor, Limit: 100}, &res)
	if len(res.Records) != 4 || !res.Truncated || res.Records[0].Seq != 4 || res.NextCursor != "7" || res.Missed != 0 {
		t.Fatalf("after 3: %d records, truncated %v, next %s, missed %d", len(res.Records), res.Truncated, res.NextCursor, res.Missed)
	}
	cursor = res.NextCursor
	res = agent.LogsResult{}
	c.ok(agent.MethodLogsTail, agent.LogsParams{Cursor: cursor}, &res)
	if len(res.Records) != 1 || res.Truncated || res.Records[0].Seq != 8 || res.NextCursor != "8" {
		t.Errorf("after 7: %+v, next %s", res.Records, res.NextCursor)
	}
	cursor = res.NextCursor
	res = agent.LogsResult{}
	c.ok(agent.MethodLogsTail, agent.LogsParams{Cursor: cursor}, &res)
	if len(res.Records) != 0 || res.NextCursor != "8" {
		t.Errorf("after 8, nothing new: %+v, next %s", res.Records, res.NextCursor)
	}

	// The ring keeps 8: a cursor left far behind learns what it missed.
	for i := range 20 {
		host.Debug(fmt.Sprintf("burst %d", i))
	}
	if ring.Len() != 8 {
		t.Errorf("the ring holds %d records, its bound is 8", ring.Len())
	}
	res = agent.LogsResult{}
	c.ok(agent.MethodLogsTail, agent.LogsParams{Cursor: "8"}, &res)
	if res.Missed != 12 || len(res.Records) != 4 || res.Records[0].Seq != 21 {
		t.Errorf("after 8 with 20 more: missed %d, %d records from %d", res.Missed, len(res.Records), res.Records[0].Seq)
	}

	c.fail(agent.MethodLogsTail, agent.LogsParams{Cursor: "x"}, core.CodeInvalid)
	c.fail(agent.MethodLogsTail, agent.LogsParams{Cursor: "999"}, core.CodeInvalid)
	c.fail(agent.MethodLogsTail, agent.LogsParams{Level: "loud"}, core.CodeInvalid)
	c.fail(agent.MethodLogsTail, agent.LogsParams{Limit: -1}, core.CodeInvalid)
	c.fail(agent.MethodLogsTail, map[string]any{"follow": true}, core.CodeInvalid)
}

// TestLogsTailByteCap: records over the response cap are left out, not
// refused: a tail keeps the newest, a page after a cursor the oldest.
func TestLogsTailByteCap(t *testing.T) {
	ring := core.NewLogRing(0, 0, slog.LevelDebug)
	host := slog.New(ring.Handler())
	// 4096 bytes of the cap are the envelope's; room for about 3 records.
	h := newHarness(t, agentapi.Config{Logs: ring, Limits: agent.Limits{MaxResponseBytes: 4096 + 7000}})
	c := h.session("a", tokenA)
	for i := range 10 {
		host.Info(fmt.Sprintf("%d %s", i, strings.Repeat("y", 1900)))
	}
	var res agent.LogsResult
	res = agent.LogsResult{}
	c.ok(agent.MethodLogsTail, agent.LogsParams{}, &res)
	if n := len(res.Records); n < 2 || n > 4 || !res.Truncated || res.Records[n-1].Seq != 10 || res.NextCursor != "10" {
		t.Errorf("tail under the cap: %d records, truncated %v, next %s", n, res.Truncated, res.NextCursor)
	}
	res = agent.LogsResult{}
	c.ok(agent.MethodLogsTail, agent.LogsParams{Cursor: "0"}, &res)
	n := len(res.Records)
	if n < 2 || n > 4 || !res.Truncated || res.Records[0].Seq != 1 || res.NextCursor != fmt.Sprint(n) {
		t.Errorf("page under the cap: %d records, truncated %v, next %s", n, res.Truncated, res.NextCursor)
	}
}
