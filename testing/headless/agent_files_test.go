//go:build agentapi

package headless

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// serveAgent starts a host and returns a call of an open session with it.
func serveAgent(t *testing.T, o Options, cfg agentHostConfig) func(method, params string, out any) {
	t.Helper()
	cfg.TokenFile = filepath.Join(t.TempDir(), "tokens.json")
	if err := os.WriteFile(cfg.TokenFile, []byte(`{"tokens":[{"agent_id":"a","token":"0123456789abcdef","scopes":["read","edit:*","sim","files"]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	h, err := startAgentHost(o, cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- h.run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	server, conn := net.Pipe()
	t.Cleanup(func() { _ = conn.Close() })
	if err := h.api.ServeConn(server); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewReader(conn)
	call := func(method, params string, out any) {
		t.Helper()
		_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
		if _, err := fmt.Fprintf(conn, `{"jsonrpc":"2.0","id":1,"method":%q,"params":%s}`+"\n", method, params); err != nil {
			t.Fatal(err)
		}
		line, err := lines.ReadBytes('\n')
		if err != nil {
			t.Fatal(err)
		}
		var r agent.Response
		if err := json.Unmarshal(line, &r); err != nil || r.Error != nil {
			t.Fatalf("%s: %s, %v", method, line, err)
		}
		if err := json.Unmarshal(r.Result, out); err != nil {
			t.Fatal(err)
		}
	}
	call(agent.MethodSessionOpen, `{"agent_id":"a","token":"0123456789abcdef"}`, &struct{}{})
	return call
}

// An agent waits on a real host for a file that something else writes.
func TestAgentSeesFileChanges(t *testing.T) {
	dir := t.TempDir()
	call := serveAgent(t, Options{Backend: gfx.BackendNull, Width: 64, Height: 36}, agentHostConfig{Lite: true, AssetRoot: dir, FileHistory: filepath.Join(dir, ".trogon", "history")})
	var res agent.FilesChangesResult
	call(agent.MethodFilesChanges, `{}`, &res)
	if len(res.Changes) != 0 {
		t.Fatalf("%+v", res)
	}
	path := filepath.Join(dir, "scenes", "room.scene")
	// Save in one step, as editors do, so that no half-written file is seen.
	save := func(data string) error {
		if err := os.WriteFile(path+".tmp", []byte(data), 0o600); err != nil {
			return err
		}
		return os.Rename(path+".tmp", path)
	}
	for _, step := range []struct {
		change string
		do     func() error
	}{
		{agent.FileAdded, func() error {
			if err := os.Mkdir(filepath.Dir(path), 0o700); err != nil {
				return err
			}
			return save("room")
		}},
		{agent.FileEdited, func() error { return save("a longer room") }},
		{agent.FileDeleted, func() error { return os.RemoveAll(filepath.Dir(path)) }},
	} {
		wrote := make(chan error, 1)
		time.AfterFunc(20*time.Millisecond, func() { wrote <- step.do() })
		call(agent.MethodFilesChanges, fmt.Sprintf(`{"cursor":%q,"wait_ms":20000}`, res.NextCursor), &res)
		if err := <-wrote; err != nil {
			t.Fatal(err)
		}
		if len(res.Changes) != 1 || res.Changes[0].Path != "scenes/room.scene" || res.Changes[0].Change != step.change {
			t.Fatalf("%s: %+v", step.change, res)
		}
	}
	var history agent.FilesHistoryResult
	call(agent.MethodFilesHistory, `{}`, &history)
	if n := len(history.Changes); n < 3 || history.Changes[0].Change != agent.FileDeleted || history.Changes[n-1].Change != agent.FileAdded {
		t.Errorf("%+v", history)
	}
	var restored agent.FilesRestoreResult
	call(agent.MethodFilesRestore, fmt.Sprintf(`{"version":%q,"before":true,"all":true}`, history.Changes[0].Version), &restored)
	if b, err := os.ReadFile(path); err != nil || string(b) != "a longer room" {
		t.Errorf("restored %q, %v: %+v", b, err, restored)
	}
}
