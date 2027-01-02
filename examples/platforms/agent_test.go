//go:build agentapi && unix

package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio/audioscan"
	"github.com/trogonengine/trogon/testing/playtest"
)

// An agent starts the game's host, listens to a scenario and measures a file
// over the socket the MCP bridge uses.
func TestAgentListens(t *testing.T) {
	dir, err := os.MkdirTemp("", "ears") // a socket path must be short
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	socket, tokens := filepath.Join(dir, "s"), filepath.Join(dir, "tokens.json")
	const token = "token-for-this-test-only"
	if err := os.WriteFile(tokens, fmt.Appendf(nil, `{"tokens":[{"agent_id":"a","token":%q,"scopes":["read","files"]}]}`, token), 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- host([]string{"-agent-lite", "-agent-socket", socket, "-token-file", tokens, "-agent-asset-root", "../../audio/mixer/testdata", "-scenarios", "testdata/scenarios"})
	}()
	var conn net.Conn
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if conn, err = net.Dial("unix", socket); err == nil {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("the host stopped: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal(err)
		}
	}
	defer func() {
		conn.Close()
		self, err := os.FindProcess(os.Getpid())
		if err != nil {
			t.Fatal(err)
		}
		if err := self.Signal(os.Interrupt); err != nil { // how a person stops it
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	in := bufio.NewReader(conn)
	call := func(method string, params, result any) {
		t.Helper()
		req := map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params}
		if err := json.NewEncoder(conn).Encode(req); err != nil {
			t.Fatal(err)
		}
		line, err := in.ReadBytes('\n')
		if err != nil {
			t.Fatal(err)
		}
		var resp struct {
			Result json.RawMessage `json:"result"`
			Error  json.RawMessage `json:"error"`
		}
		if err := json.Unmarshal(line, &resp); err != nil || resp.Error != nil {
			t.Fatalf("%s: %s, %v", method, line, err)
		}
		if err := json.Unmarshal(resp.Result, result); err != nil {
			t.Fatal(err)
		}
	}
	call(agent.MethodSessionOpen, agent.OpenParams{AgentID: "a", Token: token, APIVersion: agent.APIVersion}, &struct{}{})
	var heard struct {
		Case   playtest.Case    `json:"case"`
		Passed bool             `json:"passed"`
		Audio  audioscan.Report `json:"audio"`
	}
	call(agent.MethodAudioListen, map[string]any{"name": "arrivals", "from": 25, "to": 80}, &heard)
	if !heard.Passed || heard.Case.Tick != 200 || heard.Audio.From != 25 || len(heard.Audio.EventSounds) != 2 || heard.Audio.EventSounds[0].Verdict != audioscan.Heard {
		t.Errorf("%+v", heard)
	}
	var clip struct {
		Clip audioscan.Facts `json:"clip"`
	}
	call(agent.MethodAudioClip, map[string]any{"path": "tone.ogg"}, &clip)
	if clip.Clip.ToneHz == 0 || clip.Clip.Seconds == 0 {
		t.Errorf("%+v", clip)
	}
}
