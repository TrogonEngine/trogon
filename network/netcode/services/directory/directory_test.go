package directory_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/netcode/online"
	"github.com/trogonengine/trogon/network/netcode/services/directory"
)

var match = online.Match{Build: 12, Rules: 5, Content: math.MaxUint64}

func game(port uint16) directory.Server {
	return directory.Server{
		Name: "Lanterns", Region: "São Paulo", Match: match,
		Addr: netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), port),
		Key:  netcode.PublicKey{1, byte(port)}, Players: 2, Capacity: 3,
	}
}

func newDirectory(t *testing.T, limit int) *directory.Directory {
	t.Helper()
	d, err := directory.New(limit)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func register(t *testing.T, d *directory.Directory, s directory.Server) *directory.Registration {
	t.Helper()
	r, err := d.Register(s)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestLeaseAndReplacement(t *testing.T) {
	d := newDirectory(t, 2)
	a, b := game(1), game(2)
	first, other := register(t, d, a), register(t, d, b)
	if d.Advance(-time.Minute) != 0 || d.Advance(directory.Lease-time.Nanosecond) != 0 {
		t.Fatal("premature expiry")
	}
	if err := first.Update(-1); err != directory.ErrServer {
		t.Fatal("accepted negative count", err)
	}
	if err := first.Update(a.Capacity + 1); err != directory.ErrServer {
		t.Fatal("over capacity", err)
	}
	if err := other.Update(0); err != nil {
		t.Fatal(err)
	}
	b.Players = 0
	if n := d.Advance(time.Nanosecond); n != 1 {
		t.Fatal("bad expiry count", n)
	}
	if got := d.List(directory.Filter{Match: match}); !slices.Equal(got, []directory.Server{b}) {
		t.Fatal("expected only renewed listing", got)
	}
	a.Name = "New game"
	replacement := register(t, d, a)
	if err := first.Update(0); err != directory.ErrExpired {
		t.Fatal("expired registration updated replacement", err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	if got := d.List(directory.Filter{Match: match}); len(got) != 2 || got[1] != a {
		t.Fatal("expired registration removed replacement", got)
	}
	if replacement.Close() != nil || replacement.Close() != nil || replacement.Update(0) != directory.ErrExpired {
		t.Fatal("closed listing still active or repeated close failed")
	}
	if d.Advance(math.MaxInt64) != 1 || len(d.List(directory.Filter{Match: match})) != 0 {
		t.Fatal("stale listing")
	}
}

func TestRegisterValidation(t *testing.T) {
	for _, size := range []int{0, directory.MaxServers + 1} {
		if _, err := directory.New(size); err != directory.ErrCapacity {
			t.Fatal("directory size", size, err)
		}
	}
	d := newDirectory(t, 1)
	for _, change := range []func(*directory.Server){
		func(s *directory.Server) { s.Addr = netip.AddrPort{} },
		func(s *directory.Server) { s.Addr = netip.MustParseAddrPort("127.0.0.1:0") },
		func(s *directory.Server) { s.Addr = netip.MustParseAddrPort("0.0.0.0:7777") },
		func(s *directory.Server) { s.Addr = netip.MustParseAddrPort("[ff00::1]:7777") },
		func(s *directory.Server) { s.Addr = netip.MustParseAddrPort("[::1%en0]:7777") },
		func(s *directory.Server) { s.Key = netcode.PublicKey{} },
		func(s *directory.Server) { s.Name = "" },
		func(s *directory.Server) { s.Name = "banner\ntext" },
		func(s *directory.Server) { s.Name = "   " },
		func(s *directory.Server) { s.Name = strings.Repeat("a", 97) },
		func(s *directory.Server) { s.Region = strings.Repeat("a", 65) },
		func(s *directory.Server) { s.Region = "\xff" },
		func(s *directory.Server) { s.Players = -1 },
		func(s *directory.Server) { s.Players = 4 },
		func(s *directory.Server) { s.Players, s.Capacity = 0, 0 },
		func(s *directory.Server) { s.Capacity = 256 },
		func(s *directory.Server) { s.Capacity = math.MaxInt },
	} {
		s := game(1)
		change(&s)
		if _, err := d.Register(s); err != directory.ErrServer {
			t.Fatalf("invalid server accepted %+v, %v", s, err)
		}
	}
	mapped := game(1)
	mapped.Addr = netip.MustParseAddrPort("[::ffff:127.0.0.1]:1")
	register(t, d, mapped)
	if _, err := d.Register(game(1)); err != directory.ErrDuplicate {
		t.Fatal("duplicate address accepted", err)
	}
	if _, err := d.Register(game(2)); err != directory.ErrCapacity {
		t.Fatal("directory limit bypassed", err)
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Cross the HTTP boundary without creating a socket or relying on wall time.
func browser(handler http.Handler) directory.Client {
	return directory.Client{
		URL: "https://games.example.org",
		HTTP: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
			if err := r.Context().Err(); err != nil {
				return nil, err
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			return w.Result(), nil
		})},
	}
}

func TestBrowse(t *testing.T) {
	d := newDirectory(t, 8)
	a, b, c, e := game(9), game(10), game(11), game(12)
	c.Name, c.Addr = "Atlas", netip.MustParseAddrPort("[::1]:11")
	e.Region = "London"
	reg := register(t, d, b)
	for _, s := range []directory.Server{c, e, a} {
		register(t, d, s)
	}
	for i := range 3 {
		s := game(uint16(20 + i))
		fields := []*uint64{&s.Match.Build, &s.Match.Rules, &s.Match.Content}
		*fields[i] = 0
		register(t, d, s)
	}
	client := browser(d)
	check := func(f directory.Filter, want ...directory.Server) {
		t.Helper()
		got, err := client.List(t.Context(), f)
		if err != nil || !slices.Equal(got, want) || !slices.Equal(d.List(f), want) {
			t.Fatalf("filter %+v: got %+v, %v, want %+v", f, got, err, want)
		}
	}
	check(directory.Filter{})
	filter := directory.Filter{Match: match}
	check(filter, e, c, a, b)
	filter.Region = a.Region
	check(filter, c, a, b)
	d.List(filter)[0].Name = "changed snapshot"
	if err := reg.Update(b.Capacity); err != nil {
		t.Fatal(err)
	}
	b.Players = b.Capacity
	check(filter, c, a, b)
	filter.OpenOnly = true
	check(filter, c, a)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := client.List(ctx, filter); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled request", err)
	}
}

func TestReadOnlyHandler(t *testing.T) {
	d := newDirectory(t, 1)
	register(t, d, game(1))
	const path = "/servers?build=12&rules=5&content=18446744073709551615"
	for _, c := range []struct {
		method, url string
		code        int
	}{
		{"GET", path, 200},
		{"GET", path + "&open=0", 200},
		{"GET", path + "&show=all", 400},
		{"GET", path + "&region=north&region=south", 400},
		{"GET", path + "&region=%ff", 400},
		{"GET", path + "&region=%xx", 400},
		{"GET", path + "&open=false", 400},
		{"GET", path + strings.Repeat("1", 512), 400},
		{"GET", path + "1", 400},
		{"GET", "/servers?build=12&rules=5", 400},
		{"POST", path, 405},
		{"DELETE", path, 405},
		{"PUT", "/register", 404},
	} {
		w := httptest.NewRecorder()
		d.ServeHTTP(w, httptest.NewRequest(c.method, c.url, nil))
		if w.Code != c.code || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%v: got %d", c, w.Code)
		}
		if c.code == 405 && w.Header().Get("Allow") != "GET" {
			t.Fatal("missing Allow header")
		}
	}
	if len(d.List(directory.Filter{Match: match})) != 1 {
		t.Fatal("modified directory")
	}
}

func TestRejectInvalidResponses(t *testing.T) {
	d := newDirectory(t, 1)
	s := game(1)
	register(t, d, s)
	w := httptest.NewRecorder()
	d.ServeHTTP(w, httptest.NewRequest("GET", "/servers?build=12&rules=5&content=18446744073709551615", nil))
	body := strings.TrimSpace(w.Body.String())
	if w.Code != 200 || len(body) <= 2 {
		t.Fatal("invalid fixture", w.Code, body)
	}
	filter := directory.Filter{Match: match, OpenOnly: true}
	for _, bad := range []string{
		"", "null", "[]{}", body[:len(body)-1], body + "null", body[:len(body)-1] + "," + body[1:],
		strings.Replace(body, s.Key.String(), "bad", 1),
		strings.Replace(body, s.Key.String(), strings.Repeat("x", 64), 1),
		strings.Replace(body, s.Addr.String(), "[::ffff:127.0.0.1]:1", 1),
		strings.Replace(body, `"players":2`, `"players":3`, 1),
		strings.Replace(body, `"players":2`, `"players":null`, 1),
		strings.Replace(body, `"players":2,`, "", 1),
		strings.Replace(body, `"build":"12"`, `"build":"10"`, 1),
		strings.Replace(body, `"capacity":3`, `"capacity":-1`, 1),
	} {
		client := browser(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, bad)
		}))
		if got, err := client.List(t.Context(), filter); err != directory.ErrResponse || got != nil {
			t.Fatalf("accepted %q: %v %v", bad, got, err)
		}
	}
}

func TestClientErrors(t *testing.T) {
	for _, raw := range []string{"", "localhost", "file:///tmp/list", "https://host?param=value", "https://user@host", "https://host#frag"} {
		client := directory.Client{URL: raw}
		if _, err := client.List(t.Context(), directory.Filter{}); err == nil {
			t.Fatal("invalid URL accepted", raw)
		}
	}
	client := browser(http.NotFoundHandler())
	if _, err := client.List(t.Context(), directory.Filter{}); err == nil {
		t.Fatal("expected HTTP error")
	}
	if _, err := client.List(t.Context(), directory.Filter{Region: " "}); err != directory.ErrFilter {
		t.Fatal("invalid filter", err)
	}
	for _, typ := range []string{"application/json", "text/html"} {
		client := browser(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", typ)
			if typ == "application/json" {
				w.Header().Set("Content-Length", "100000000")
			}
			_, _ = io.WriteString(w, "[]")
		}))
		if _, err := client.List(t.Context(), directory.Filter{}); err != directory.ErrResponse {
			t.Fatal("invalid response headers", typ, err)
		}
	}
}

func TestConcurrentBrowsing(t *testing.T) {
	d := newDirectory(t, 10)
	client := browser(d)
	var wg sync.WaitGroup
	for i := range 10 {
		wg.Go(func() {
			s := game(uint16(i + 1))
			s.Name = fmt.Sprintf("Game %02d", i)
			r, err := d.Register(s)
			if err != nil {
				t.Error(err)
				return
			}
			defer r.Close()
			for j := range 10 {
				if err := r.Update(j % 4); err != nil {
					t.Error(err)
				}
				d.Advance(time.Millisecond)
				if _, err := client.List(t.Context(), directory.Filter{Match: match}); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	if n := len(d.List(directory.Filter{Match: match})); n != 0 {
		t.Fatal("leaked registrations", n)
	}
}
