package server

import (
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/netcode/online"
	"github.com/trogonengine/trogon/network/netcode/services/directory"
)

func TestListingLease(t *testing.T) {
	d, err := directory.New(1)
	if err != nil {
		t.Fatal(err)
	}
	match := online.Match{Build: 4, Rules: 7, Content: 10}
	key := netcode.GenerateKey().Public()
	addr := netip.MustParseAddrPort("127.0.0.1:7777")
	cfg := Listing{Directory: d, Name: "Match", Region: "north", Advertise: netip.MustParseAddrPort("127.0.0.1:0")}
	a, err := cfg.register(netip.MustParseAddrPort("[::]:7777"), key, match, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	filter := directory.Filter{Match: match, Region: "north"}
	want := directory.Server{Addr: addr, Name: cfg.Name, Region: cfg.Region, Key: key, Match: match, Capacity: 2}
	check := func(players int) {
		t.Helper()
		want.Players = players
		if got := d.List(filter); len(got) != 1 || got[0] != want {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	}
	check(0)
	update := func(now time.Duration, players int) {
		t.Helper()
		if err := a.refresh(now, players); err != nil {
			t.Fatal(err)
		}
		check(players)
	}
	update(time.Second, 2)
	if got := d.List(directory.Filter{Match: match, OpenOnly: true}); len(got) != 0 {
		t.Fatalf("full game listed: %+v", got)
	}
	update(2*time.Second, 1)
	for i := range 5 {
		if d.Advance(heartbeat) != 0 {
			t.Fatal("idle game expired despite heartbeat")
		}
		update(2*time.Second+time.Duration(i+1)*heartbeat, 1)
	}
	if d.Advance(directory.Lease) != 1 {
		t.Fatal("stalled game did not expire")
	}
	update(2*time.Minute, 1)
	d.Advance(directory.Lease)
	other := want
	other.Key = netcode.GenerateKey().Public()
	replacement, err := d.Register(other)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.refresh(3*time.Minute, 0); !errors.Is(err, directory.ErrDuplicate) {
		t.Fatalf("conflict: %v", err)
	}
	a.close()
	if got := d.List(filter); len(got) != 1 || got[0] != other {
		t.Fatal("interfered with replacement")
	}
	replacement.Close()
	update(4*time.Minute, 0)
	a.close()
	if len(d.List(filter)) != 0 {
		t.Fatal("game visible after shutdown")
	}
}

func TestListingAddress(t *testing.T) {
	d, _ := directory.New(1)
	key := netcode.GenerateKey().Public()
	bound := netip.MustParseAddrPort("0.0.0.0:5555")
	cfg := Listing{Name: "match"}
	if _, err := cfg.register(bound, key, online.Match{}, 1); err == nil {
		t.Fatal("accepted a nil directory")
	}
	cfg.Directory = d
	if _, err := cfg.register(bound, key, online.Match{}, 1); !errors.Is(err, directory.ErrServer) {
		t.Fatalf("wildcard address: %v", err)
	}
	cfg.Advertise = netip.MustParseAddrPort("[::1]:7777")
	a, err := cfg.register(bound, key, online.Match{}, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	if a.entry.Addr != cfg.Advertise {
		t.Fatalf("advertised %v", a.entry.Addr)
	}
}
