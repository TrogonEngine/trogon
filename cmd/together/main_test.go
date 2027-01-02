package main

import (
	"math"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/network/netcode"
)

// A guest learns from its invitation what it needs, and a damaged one is
// refused.
func TestInvitation(t *testing.T) {
	game := seat{seed: 1 << 63, key: netcode.GenerateKey(), secret: netcode.GenerateSecret()}
	one, two := netcode.GenerateKey(), netcode.GenerateKey()
	game.keys = []netcode.PublicKey{game.key.Public(), one.Public(), two.Public()}
	text := invitation("127.0.0.1:7777", game, 2, two)
	got, err := parseInvitation(" " + text + "\n")
	if err != nil {
		t.Fatal(err)
	}
	if got.player != 2 || got.seed != game.seed || got.host != netip.MustParseAddrPort("127.0.0.1:7777") ||
		got.key.Public() != two.Public() || !got.secret.Equal(game.secret) || !slices.Equal(got.keys, game.keys) {
		t.Errorf("got %+v", got)
	}

	address, code, _ := strings.Cut(text, "/")
	for name, bad := range map[string]string{
		"empty":           "",
		"no code":         address,
		"cut short":       text[:len(text)-5],
		"one player":      address + "/" + code[:len(code)/2],
		"not base64":      text + "!",
		"no port":         "127.0.0.1/" + code,
		"no address":      "/" + code,
		"another's key":   invitation(address, game, 1, two),
		"the host itself": invitation(address, game, 0, game.key),
		"no such player":  invitation(address, game, 3, two),
	} {
		if got, err := parseInvitation(bad); err == nil {
			t.Errorf("%s: got %+v", name, got)
		}
	}
}

func TestLinkOptions(t *testing.T) {
	for _, tt := range []struct {
		delay time.Duration
		loss  float64
		valid bool
	}{
		{0, 0, true},
		{time.Millisecond, 5, true},
		{0, 100, true},
		{-time.Millisecond, 0, false},
		{0, -1, false},
		{0, 101, false},
		{0, math.NaN(), false},
		{0, math.Inf(1), false},
	} {
		line, err := withLink(nil, tt.delay, tt.loss)
		if (err == nil) != tt.valid {
			t.Errorf("delay %v, loss %v: %v", tt.delay, tt.loss, err)
		}
		if err == nil && (line == nil) != (tt.delay == 0 && tt.loss == 0) {
			t.Errorf("delay %v, loss %v: wrong transport", tt.delay, tt.loss)
		}
	}
}

// Who quits over a worse line than the real one still tells the others.
func TestLeaveOverSlowLink(t *testing.T) {
	for _, delay := range []time.Duration{0, 30 * time.Millisecond} {
		network, err := netcode.NewNetwork(1, netcode.Link{})
		if err != nil {
			t.Fatal(err)
		}
		at := func(port uint16) netip.AddrPort { return netip.AddrPortFrom(netip.MustParseAddr("10.0.0.1"), port) }
		line, err := withLink(network.Port(at(1)), delay, 1e-9)
		if err != nil {
			t.Fatal(err)
		}
		end, err := netcode.NewEndpoint(line, netcode.Config{Key: netcode.GenerateKey()})
		if err != nil {
			t.Fatal(err)
		}
		other, err := netcode.NewEndpoint(network.Port(at(2)), netcode.Config{Key: netcode.GenerateKey(), Authorize: func(netcode.PublicKey) bool { return true }})
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		now := func() time.Duration { return time.Since(start) }
		peer, err := end.Dial(0, at(2), other.PublicKey())
		if err != nil {
			t.Fatal(err)
		}
		for !peer.Connected() {
			if now() > 5*time.Second {
				t.Fatal("no connection")
			}
			for _, e := range []*netcode.Endpoint{end, other} {
				e.Poll(now())
				e.Flush(now())
			}
			time.Sleep(time.Millisecond)
		}
		leave(end, line, delay, now)
		other.Poll(now())
		var last netcode.Event
		for e, ok := other.NextEvent(); ok; e, ok = other.NextEvent() {
			last = e
		}
		if last.Kind != netcode.EventClosed || last.Err != netcode.ErrPeerLeft {
			t.Errorf("delay %v: the other side sees %v, %v", delay, last.Kind, last.Err)
		}
	}
}
