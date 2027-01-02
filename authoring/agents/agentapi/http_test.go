//go:build agentapi

package agentapi_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"testing"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// TestBrowserOriginRefused: the opt-in HTTP transport answers a local
// client with its token, and refuses a browser page (Origin,
// Sec-Fetch-Site), a rebound DNS name (Host), a request without a token
// and a listener off 127.0.0.1 (blueprint §10, "Transport"; M5).
func TestBrowserOriginRefused(t *testing.T) {
	h := newHarness(t, agentapi.Config{})
	if l, err := net.Listen("tcp", "0.0.0.0:0"); err == nil {
		if err := h.p.ServeHTTP(l); err == nil {
			t.Error("served HTTP on every interface")
		}
		_ = l.Close()
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip("no loopback TCP:", err)
	}
	if err := h.p.ServeHTTP(l); err != nil {
		t.Fatal(err)
	}
	url := fmt.Sprintf("http://%s/rpc", l.Addr())
	body, _ := json.Marshal(agent.Request{JSONRPC: "2.0", ID: json.RawMessage("1"), Method: agent.MethodWorldList, Params: json.RawMessage("{}")})
	post := func(edit func(*http.Request)) (*http.Response, agent.Response) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+tokenA)
		req.Header.Set("X-Agent-Id", "a")
		if edit != nil {
			edit(req)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var r agent.Response
		_ = json.NewDecoder(resp.Body).Decode(&r)
		return resp, r
	}
	if resp, r := post(nil); resp.StatusCode != http.StatusOK || r.Error != nil {
		t.Fatalf("a local client: %s %+v", resp.Status, r.Error)
	}
	for name, edit := range map[string]func(*http.Request){
		"browser origin": func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") },
		"null origin":    func(r *http.Request) { r.Header.Set("Origin", "null") },
		"cross-site":     func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") },
		"DNS rebinding":  func(r *http.Request) { r.Host = "evil.example:" + fmt.Sprint(l.Addr().(*net.TCPAddr).Port) },
		"no token":       func(r *http.Request) { r.Header.Del("Authorization") },
		"wrong token":    func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+tokenB) },
	} {
		resp, r := post(edit)
		if resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s: %s %s", name, resp.Status, r.Result)
		}
	}
}
