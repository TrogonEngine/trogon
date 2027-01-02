//go:build agentapi

package agentapi

// The opt-in HTTP transport (blueprint §10, "Transport"): bound to
// 127.0.0.1 only, and every request must carry the agent's token and pass
// the Origin and Host checks, which keep browser pages and DNS-rebinding
// attacks away from the server.
//
//   - A request with an Origin header, or with a Sec-Fetch-Site other
//     than none, came from a browser page: 403.
//   - The Host header must name the listener itself (127.0.0.1:<port> or
//     localhost:<port>); a rebound DNS name gets 403.
//   - Authorization: Bearer <token> with X-Agent-Id names the agent;
//     without them, 401.
//
// Each POST /rpc carries one JSON-RPC request and runs in a session of its
// own, closed when it is answered: leases and workspaces need the socket.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// ServeHTTP serves the API over HTTP on l, which must listen on
// 127.0.0.1, until the plugin shuts down. It may be called from Init
// onwards.
func (p *Plugin) ServeHTTP(l net.Listener) error {
	if p.group == nil {
		return fmt.Errorf("%w: agentapi: ServeHTTP before Init", core.ErrLifecycle)
	}
	addr, ok := l.Addr().(*net.TCPAddr)
	if !ok || !addr.IP.Equal(net.IPv4(127, 0, 0, 1)) {
		return fmt.Errorf("agentapi: HTTP must listen on 127.0.0.1, not %s", l.Addr())
	}
	srv := &http.Server{Handler: p.httpHandler(addr.Port), ReadHeaderTimeout: 5 * time.Second}
	if err := p.group.Go("http.close", func(ctx context.Context) error {
		<-ctx.Done()
		return srv.Close()
	}); err != nil {
		return err
	}
	return p.group.Go("http", func(context.Context) error {
		if err := srv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	})
}

// httpHandler is the HTTP transport's handler for a listener on port.
func (p *Plugin) httpHandler(port int) http.Handler {
	hosts := map[string]bool{fmt.Sprintf("127.0.0.1:%d", port): true, fmt.Sprintf("localhost:%d", port): true}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rpc" {
			http.Error(w, "not found: POST /rpc", http.StatusNotFound)
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "POST /rpc", http.StatusMethodNotAllowed)
			return
		}
		if o := r.Header.Get("Origin"); o != "" {
			p.log.Warn("agentapi: refused an HTTP request from a browser page", "origin", o)
			http.Error(w, "requests from web pages are refused", http.StatusForbidden)
			return
		}
		if s := r.Header.Get("Sec-Fetch-Site"); s != "" && s != "none" {
			http.Error(w, "requests from web pages are refused", http.StatusForbidden)
			return
		}
		if !hosts[strings.ToLower(r.Host)] {
			p.log.Warn("agentapi: refused an HTTP request for another host", "host", r.Host)
			http.Error(w, "wrong Host", http.StatusForbidden)
			return
		}
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		agentID := r.Header.Get("X-Agent-Id")
		if !ok || token == "" || agentID == "" {
			http.Error(w, "Authorization: Bearer <token> and X-Agent-Id are required", http.StatusUnauthorized)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, int64(p.limits.MaxRequestBytes)+1))
		if err != nil || len(body) > p.limits.MaxRequestBytes {
			http.Error(w, "request too large", http.StatusRequestEntityTooLarge)
			return
		}
		p.requestStarted()
		defer p.requestDone()
		c := &conn{p: p}
		s, err := p.open(agent.OpenParams{AgentID: agentID, Token: token})
		var resp *agent.Response
		if err != nil {
			c.logFailure(agent.MethodSessionOpen, err)
			resp = p.errorResponse(nil, agent.CodeServerError, err)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
		} else {
			c.sess = s
			p.opened(s)
			resp, ok = c.handle(r.Context(), bytes.TrimSpace(body))
			p.close(s)
			if !ok {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	})
}
