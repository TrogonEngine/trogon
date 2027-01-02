//go:build !js

package websocket

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/network/netcode"
)

// host is a server that sends every command back.
type host struct {
	*testing.T
	ws    *Server
	http  *httptest.Server
	udp   *netcode.UDP
	end   *netcode.Endpoint
	key   netcode.PrivateKey
	start time.Time
	peers map[*netcode.Peer]uint64
	gone  int

	guests []*guest
}

func newHost(t *testing.T, c Config) *host {
	t.Helper()
	udp, err := netcode.ListenUDP("127.0.0.1:0")
	if err != nil {
		t.Skip(err)
	}
	h := &host{T: t, ws: NewServer(udp, c), udp: udp, key: netcode.GenerateKey(), start: time.Now(), peers: map[*netcode.Peer]uint64{}}
	h.http = httptest.NewServer(h.ws)
	h.end, err = netcode.NewEndpoint(h.ws, netcode.Config{Key: h.key, Protocol: "echo", Authorize: func(netcode.PublicKey) bool { return true }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		h.end.Close()
		if err := h.ws.Close(); err != nil {
			t.Error(err)
		}
		h.http.Close()
		_ = udp.Close()
	})
	return h
}

func (h *host) url() string { return "ws" + strings.TrimPrefix(h.http.URL, "http") }

func (h *host) turn() {
	now := time.Since(h.start)
	h.end.Poll(now)
	for ev, ok := h.end.NextEvent(); ok; ev, ok = h.end.NextEvent() {
		if ev.Kind == netcode.EventClosed {
			delete(h.peers, ev.Peer)
			h.gone++
		} else {
			h.peers[ev.Peer] = 0
		}
	}
	for p, tick := range h.peers {
		for _, b, ok := p.RecvCommand(); ok; _, b, ok = p.RecvCommand() {
			if err := p.SendCommand(tick, b); err != nil {
				h.Error(err)
			}
			tick++
		}
		h.peers[p] = tick
	}
	h.end.Flush(now)
	for _, g := range h.guests {
		g.end.Poll(now)
		g.end.Flush(now)
	}
}

func (h *host) until(what string, ok func() bool) {
	h.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if h.turn(); ok() {
			return
		}
	}
	h.Fatalf("not in 5 seconds: %s", what)
}

// Players over WebSocket and over UDP play on one endpoint.
func TestSession(t *testing.T) {
	h := newHost(t, Config{})
	c, err := Dial(h.url() + "/play?room=1")
	if err != nil {
		t.Fatal(err)
	}
	udp, err := netcode.ListenUDP("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	type player struct {
		end  *netcode.Endpoint
		peer *netcode.Peer
		got  int
	}
	players := make([]*player, 0, 2)
	for _, way := range []struct {
		netcode.Transport
		to netip.AddrPort
	}{{c, ServerAddr()}, {udp, h.udp.Addr()}} {
		p := &player{}
		if p.end, err = netcode.NewEndpoint(way, netcode.Config{Key: netcode.GenerateKey(), Protocol: "echo"}); err != nil {
			t.Fatal(err)
		}
		if p.peer, err = p.end.Dial(0, way.to, h.key.Public()); err != nil {
			t.Fatal(err)
		}
		players = append(players, p)
	}
	const commands = 200
	sent := uint64(0)
	h.until("both players get their commands back", func() bool {
		now, done := time.Since(h.start), true
		for _, p := range players {
			p.end.Poll(now)
			for _, b, ok := p.peer.RecvCommand(); ok; _, b, ok = p.peer.RecvCommand() {
				if want := fmt.Sprint("command ", p.got); string(b) != want {
					t.Fatalf("got %q, want %q", b, want)
				}
				p.got++
			}
			done = done && p.got == commands
		}
		if sent < commands && len(h.peers) == 2 {
			for _, p := range players {
				if err := p.peer.SendCommand(sent, fmt.Append(nil, "command ", sent)); err != nil {
					t.Fatal(err)
				}
			}
			sent++
		}
		for _, p := range players {
			p.end.Flush(now)
		}
		return done
	})
	if !c.Open() || c.Err() != nil || h.ws.Conns() != 1 {
		t.Errorf("open %v, error %v, %d connections", c.Open(), c.Err(), h.ws.Conns())
	}

	// The last words of a player reach the server.
	players[0].end.Close()
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	h.until("the server hears that the player left", func() bool { return h.gone == 1 && h.ws.Conns() == 0 })
	if !errors.Is(c.Err(), ErrClosed) || c.Send(0, ServerAddr(), []byte{1}) == nil {
		t.Errorf("after Close the error is %v", c.Err())
	}
}

func TestRefused(t *testing.T) {
	h := newHost(t, Config{Origins: []string{"https://play.example.com"}, MaxConns: 1})
	ask := func(change func(*http.Request)) int {
		r, err := http.NewRequest(http.MethodGet, h.http.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range map[string]string{
			"Connection": "keep-alive, Upgrade", "Upgrade": "WebSocket", "Sec-WebSocket-Version": "13", "Sec-WebSocket-Key": "dGhlIHNhbXBsZSBub25jZQ==",
		} {
			r.Header.Set(k, v)
		}
		change(r)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		response, err := http.DefaultTransport.RoundTrip(r.WithContext(ctx))
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode == 101 && response.Header.Get("Sec-WebSocket-Accept") != "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=" { // from RFC 6455
			t.Error("a wrong key was accepted")
		}
		return response.StatusCode
	}
	origin := func(o string) func(*http.Request) { return func(r *http.Request) { r.Header.Set("Origin", o) } }
	for name, c := range map[string]struct {
		change func(*http.Request)
		want   int
	}{
		"a page":            {func(r *http.Request) { r.Header.Del("Upgrade") }, 426},
		"POST":              {func(r *http.Request) { r.Method = http.MethodPost }, 426},
		"old version":       {func(r *http.Request) { r.Header.Set("Sec-WebSocket-Version", "8") }, 400},
		"short key":         {func(r *http.Request) { r.Header.Set("Sec-WebSocket-Key", "AAAA") }, 400},
		"another page":      {origin("https://example.com"), 403},
		"a similar page":    {origin("https://play.example.com.evil.test"), 403},
		"a page of no host": {origin("null"), 403},
		"the page":          {origin("https://play.example.com"), 101},
		"its own page":      {origin(h.http.URL), 101},
		"no browser":        {func(*http.Request) {}, 101},
	} {
		if got := ask(c.change); got != c.want {
			t.Errorf("%s: status %d, want %d", name, got, c.want)
		}
		h.until("the connection ends", func() bool { h.ws.mu.Lock(); defer h.ws.mu.Unlock(); return len(h.ws.conns) == 0 })
	}

	c := h.join()
	defer c.Close()
	h.until("the only place is taken", func() bool { return c.peer.Connected() && len(h.peers) == 1 })
	if got := ask(func(*http.Request) {}); got != 503 {
		t.Errorf("a full server answers %d", got)
	}
	for _, bad := range []string{"http://localhost", "ws://", "localhost:80", "ws://a/#b", "://"} {
		if _, err := Dial(bad); err == nil {
			t.Errorf("Dial took %q", bad)
		}
	}
	none, err := Dial("ws://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	h.until("an error tells that nobody is there", func() bool { return none.Err() != nil })
	_ = none.Close()
}

// guest is a player over WebSocket.
type guest struct {
	*Client
	end  *netcode.Endpoint
	peer *netcode.Peer
}

// join starts a session and keeps it up in every turn of the host.
func (h *host) join() *guest {
	h.Helper()
	c, err := Dial(h.url())
	if err != nil {
		h.Fatal(err)
	}
	g := &guest{Client: c}
	if g.end, err = netcode.NewEndpoint(c, netcode.Config{Key: netcode.GenerateKey(), Protocol: "echo"}); err != nil {
		h.Fatal(err)
	}
	if g.peer, err = g.end.Dial(time.Since(h.start), ServerAddr(), h.key.Public()); err != nil {
		h.Fatal(err)
	}
	h.guests = append(h.guests, g)
	return g
}

// Connections without a session keep no player out.
func TestFullOfIdlers(t *testing.T) {
	h := newHost(t, Config{MaxConns: 4})
	idlers := make([]*Client, 0, 4)
	for range 4 {
		c, err := Dial(h.url())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		h.until("a connection opens", c.Open)
		idlers = append(idlers, c)
	}
	for i := range 4 {
		g := h.join()
		defer g.Close()
		h.until("a player gets a session", func() bool { return g.peer.Connected() && len(h.peers) == i+1 })
	}
	for _, c := range idlers {
		h.until("the idle connection ends", func() bool { return c.Err() != nil })
	}
	if n := h.ws.Conns(); n != 4 {
		t.Errorf("%d connections, want 4", n)
	}
}

// Of the connections without a session, one from the address that has the most
// has to leave first.
func TestDismiss(t *testing.T) {
	s := NewServer(nil, Config{MaxConns: 5})
	defer s.Close()
	links := map[string]*link{}
	add := func(name, remote string) *link {
		at, out, ok := s.reserve(remote)
		if !ok {
			t.Fatalf("no place for %s", name)
		}
		l := &link{conn: quiet{}, wake: make(chan struct{}, 1), ends: time.Now().Add(joinLimit)}
		links[name], s.conns[at].link = l, l
		return out
	}
	add("player", "192.0.2.1:1")
	links["player"].keep(time.Now())
	add("joining", "192.0.2.2:1")
	add("first", "[2001:db8::1]:1")
	add("second", "[2001:db8::2]:1")
	add("other", "192.0.2.3:1")
	for i, want := range []string{"first", "joining", "second"} {
		if out := add(fmt.Sprint("new ", i), fmt.Sprintf("192.0.2.%d:1", 10+i)); out != links[want] {
			t.Errorf("place %d is not that of %q", i, want)
		}
	}
	for _, p := range s.conns {
		p.link.keep(time.Now())
	}
	if _, out, ok := s.reserve("192.0.2.9:1"); ok || out != nil {
		t.Error("a player with a session had to leave")
	}
}

// A connection that never gets a session ends, whatever it sends.
func TestNoSession(t *testing.T) {
	h := newHost(t, Config{})
	h.ws.limit = time.Second
	g := h.join()
	defer g.Close()
	h.until("a player gets a session", g.peer.Connected)
	c, err := Dial(h.url())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	h.until("a connection opens", c.Open)
	h.until("the connection without a session ends", func() bool {
		c.mu.Lock()
		l := c.link
		c.mu.Unlock()
		_ = l.send(opPing, nil)
		return c.Err() != nil
	})
	if g.Err() != nil || !g.peer.Connected() {
		t.Errorf("the player lost the connection: %v", g.Err())
	}
}

// A session that starts late keeps the connection, also if the player is then
// quiet until after the time to get one.
func TestLateSession(t *testing.T) {
	h := newHost(t, Config{})
	h.ws.limit = 300 * time.Millisecond
	c, err := Dial(h.url())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	h.until("a connection opens", func() bool { return c.Open() && h.ws.Conns() == 1 })
	var l *link
	h.ws.mu.Lock()
	for _, p := range h.ws.conns {
		l = p.link
	}
	h.ws.mu.Unlock()
	time.Sleep(50 * time.Millisecond) // it reads by now
	l.keep(time.Now())
	time.Sleep(2 * h.ws.limit)
	if c.Err() != nil || h.ws.Conns() != 1 {
		t.Errorf("the connection ended: %v", c.Err())
	}
}

// raw reads frames that come from the network as given.
func raw(b []byte, client bool) (got []string, answer []byte, err error) {
	l := newLink(quiet{}, bufio.NewReader(bytes.NewReader(b)), client)
	err = l.read(func(b []byte) { got = append(got, string(b)) })
	return got, l.out, err
}

type quiet struct{ net.Conn }

func (quiet) SetReadDeadline(time.Time) error { return nil }

func TestFrames(t *testing.T) {
	frame := func(first byte, b string) []byte { f := appendFrame(nil, 0, []byte(b), true); f[0] = first; return f }
	big := strings.Repeat("x", netcode.MaxDatagram)
	in := bytes.Join([][]byte{
		frame(0x82, "one"), frame(0x02, "tw"), frame(0x89, "ping"), frame(0x80, "o"), frame(0x82, ""), frame(0x82, big), frame(0x8a, ""), frame(0x88, ""),
	}, nil)
	got, answer, err := raw(in, false)
	if !errors.Is(err, io.EOF) || len(got) != 4 || got[0] != "one" || got[1] != "two" || got[2] != "" || got[3] != big {
		t.Errorf("%d messages and %v", len(got), err)
	}
	if string(answer) != "\x8a\x04ping" {
		t.Errorf("the answer to a ping is %q", answer)
	}
	for name, b := range map[string][]byte{
		"text":                 frame(0x81, "hello"),
		"too large":            frame(0x82, big+"x"),
		"too large in parts":   append(frame(0x02, big), frame(0x80, "x")...),
		"no start":             frame(0x80, "x"),
		"two starts":           append(frame(0x02, "x"), frame(0x82, "x")...),
		"reserved bit":         frame(0xc2, "x"),
		"unknown code":         frame(0x83, "x"),
		"long ping":            frame(0x89, strings.Repeat("x", 126)),
		"ping in parts":        frame(0x09, "x"),
		"no mask":              appendFrame(nil, opBinary, []byte("x"), false),
		"a length of 64 bits ": {0x82, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff},
	} {
		if _, _, err := raw(b, false); !errors.Is(err, errProtocol) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, _, err := raw(frame(0x82, "x"), true); !errors.Is(err, errProtocol) {
		t.Error("a client takes masked frames")
	}
}

func FuzzRead(f *testing.F) {
	f.Add(appendFrame(nil, opBinary, []byte("hello"), true), false)
	f.Add([]byte{0x02, 0x81, 0, 0, 0, 0, 1, 0x80, 0xfe, 4, 0xcf, 0, 0, 0, 0}, false)
	f.Fuzz(func(t *testing.T, b []byte, client bool) {
		got, _, err := raw(b, client)
		if err == nil {
			t.Error("no error at the end")
		}
		for _, m := range got {
			if len(m) > netcode.MaxDatagram {
				t.Errorf("a message of %d bytes", len(m))
			}
		}
	})
}

// What cannot be sent is dropped, and nothing waits for it.
func TestSlow(t *testing.T) {
	l, b := newLink(nil, nil, false), make([]byte, netcode.MaxDatagram)
	n := 0
	for ; l.send(opBinary, b) == nil; n++ {
	}
	if len(l.out) > maxWaiting+4 || n < 50 {
		t.Errorf("%d datagrams of %d bytes wait", n, len(l.out))
	}
	var q inbox
	for i := range inboxSize + 3 {
		q.put(address(uint64(i)), b[:1])
	}
	for i := range inboxSize {
		if _, from, ok := q.take(b); !ok || from != address(uint64(i)) {
			t.Fatalf("datagram %d is from %v", i, from)
		}
	}
	if _, _, ok := q.take(b); ok || q.lost() != 3 {
		t.Errorf("%d dropped", q.lost())
	}
}

// TestBrowserClient builds the client for the browser and runs it under Node,
// against a server here. It takes a compiler, so -short leaves it out.
func TestBrowserClient(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil || testing.Short() {
		t.Skip("needs Node and time")
	}
	if exec.Command(node, "-e", "new WebSocket('ws://127.0.0.1:1').onerror=()=>{}").Run() != nil {
		t.Skip("this Node has no WebSocket")
	}
	h := newHost(t, Config{})
	file := filepath.Join(t.TempDir(), "client.wasm")
	build := exec.Command("go", "test", "-c", "-o", file, ".")
	build.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm", "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	run := exec.Command(filepath.Join(runtime.GOROOT(), "lib", "wasm", "go_js_wasm_exec"), file, "-test.v", "-test.run=TestBrowser$")
	// The JS runtime has one thread, even when the host sets GOMAXPROCS higher.
	run.Env = append(os.Environ(), "GOMAXPROCS=1", "WEBSOCKET_TEST_URL="+h.url(), "WEBSOCKET_TEST_KEY="+h.key.Public().String())
	var out bytes.Buffer
	run.Stdout, run.Stderr = &out, &out
	if err := run.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- run.Wait() }()
	for timeout := time.After(30 * time.Second); ; time.Sleep(time.Millisecond) {
		h.turn()
		select {
		case err := <-done:
			if err != nil || !strings.Contains(out.String(), "--- PASS: TestBrowser") {
				t.Fatalf("%v\n%s", err, &out)
			}
			h.until("the server hears that the player left", func() bool { return h.gone == 1 })
			return
		case <-timeout:
			_ = run.Process.Kill()
			t.Fatalf("no end\n%s", &out)
		default:
		}
	}
}
