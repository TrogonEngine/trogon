//go:build !js

package websocket

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/netcode"
)

// DefaultMaxConns is Config.MaxConns when it is 0.
const DefaultMaxConns = 256

// Config describes a [Server].
type Config struct {
	// Origins are the pages that may connect, such as
	// "https://play.example.com". A page from the same host always may, and
	// "*" allows all. Programs that are no browser name no page and may
	// connect too: who may play is for the endpoint's Authorize to say.
	Origins []string
	// MaxConns limits the connections, also of those who have no session.
	MaxConns int
}

// Server takes WebSocket connections and is the transport of an endpoint.
type Server struct {
	under   netcode.Transport
	config  Config
	inbox   inbox
	turn    bool
	tasks   *core.TaskGroup
	mu      sync.Mutex
	next    uint64
	closed  bool
	taken   int // connections, those being opened included
	streams map[netip.AddrPort]*link
}

// NewServer returns a Server. Datagrams for other addresses than those of its
// connections go through under, which may be nil.
func NewServer(under netcode.Transport, config Config) *Server {
	if config.MaxConns <= 0 {
		config.MaxConns = DefaultMaxConns
	}
	return &Server{
		under: under, config: config, streams: map[netip.AddrPort]*link{},
		tasks: core.NewTaskGroup(context.Background(), "netcode.websocket", nil),
	}
}

// ServeHTTP opens a connection and returns when it ends.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	key := r.Header.Get("Sec-WebSocket-Key")
	switch nonce, err := base64.StdEncoding.DecodeString(key); {
	case r.Method != http.MethodGet || !hasToken(r.Header, "Connection", "upgrade") || !hasToken(r.Header, "Upgrade", "websocket"):
		w.Header().Set("Upgrade", "websocket")
		http.Error(w, "this address is for WebSocket", http.StatusUpgradeRequired)
		return
	case r.Header.Get("Sec-WebSocket-Version") != "13" || err != nil || len(nonce) != 16:
		w.Header().Set("Sec-WebSocket-Version", "13")
		http.Error(w, "bad WebSocket request", http.StatusBadRequest)
		return
	case !s.allowed(r):
		http.Error(w, "this page may not connect", http.StatusForbidden)
		return
	}
	at, ok := s.reserve()
	if !ok {
		http.Error(w, "the server is full", http.StatusServiceUnavailable)
		return
	}
	defer s.release(at)
	conn, buffered, err := http.NewResponseController(w).Hijack()
	if err != nil {
		http.Error(w, "WebSocket needs HTTP/1.1", http.StatusHTTPVersionNotSupported)
		return
	}
	_ = conn.SetDeadline(time.Time{})
	l := newLink(conn, buffered.Reader, false)
	l.out = append(l.out, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: "+acceptKey(key)+"\r\n\r\n"...)
	l.signal()
	if !s.open(at, l) {
		_ = conn.Close()
		return
	}
	defer l.finish()
	_ = l.read(func(b []byte) { s.inbox.put(at, b) })
}

func hasToken(h http.Header, name, token string) bool {
	for _, v := range h.Values(name) {
		for part := range strings.SplitSeq(v, ",") {
			if strings.EqualFold(strings.TrimSpace(part), token) {
				return true
			}
		}
	}
	return false
}

func (s *Server) allowed(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" || slices.Contains(s.config.Origins, "*") || slices.Contains(s.config.Origins, origin) {
		return true
	}
	u, err := url.Parse(origin)
	return err == nil && u.Host != "" && strings.EqualFold(u.Host, r.Host)
}

func (s *Server) reserve() (netip.AddrPort, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.taken == s.config.MaxConns {
		return netip.AddrPort{}, false
	}
	s.taken++
	s.next++ // never used twice, so nothing reaches the next player
	return address(s.next), true
}

func (s *Server) release(at netip.AddrPort) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.taken--
	delete(s.streams, at)
}

func (s *Server) open(at netip.AddrPort, l *link) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.tasks.Go("write", func(context.Context) error { l.write(); return nil }) != nil {
		return false
	}
	s.streams[at] = l
	return true
}

// Send implements [netcode.Transport].
func (s *Server) Send(now time.Duration, to netip.AddrPort, b []byte) error {
	if !isConnection(to) {
		if s.under == nil {
			return ErrClosed
		}
		return s.under.Send(now, to, b)
	}
	s.mu.Lock()
	l := s.streams[to]
	s.mu.Unlock()
	if l == nil {
		return ErrClosed
	}
	return l.send(opBinary, b)
}

// Receive implements [netcode.Transport].
func (s *Server) Receive(now time.Duration, b []byte) (int, netip.AddrPort, bool) {
	// The two take turns, so that neither kind of player crowds out the other.
	for range 2 {
		if s.turn = !s.turn; s.turn {
			if n, from, ok := s.inbox.take(b); ok {
				return n, from, true
			}
		} else if s.under != nil {
			if n, from, ok := s.under.Receive(now, b); ok && !isConnection(from) {
				return n, from, true
			}
		}
	}
	return 0, netip.AddrPort{}, false
}

// Conns returns how many connections are open.
func (s *Server) Conns() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.streams)
}

// Dropped returns how many datagrams were dropped because too many waited.
func (s *Server) Dropped() uint64 { return s.inbox.lost() }

// Close sends what waits and closes all connections, but not the transport
// under it. Close the endpoint first, so that the players are told.
func (s *Server) Close() error {
	s.mu.Lock()
	s.closed = true
	for _, l := range s.streams {
		l.finish()
	}
	s.mu.Unlock()
	return s.tasks.Shutdown(2 * writeLimit)
}
