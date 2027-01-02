package main

import (
	"context"
	"errors"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/netcode/online"
	"github.com/trogonengine/trogon/network/netcode/rollback"
	"github.com/trogonengine/trogon/network/netcode/server"
	"github.com/trogonengine/trogon/network/netcode/services/directory"
	"github.com/trogonengine/trogon/network/netcode/services/lobby"
)

// A waiting room becomes a dedicated match. Stop both ends and reconnect
// with fresh worlds, using only the saved file and the original roster.
func TestLobbyRestart(t *testing.T) {
	if testing.Short() {
		t.Skip("real-time UDP restart")
	}
	dir, err := lobby.New(2)
	if err != nil {
		t.Fatal(err)
	}
	owner, friend, host := netcode.GenerateKey(), netcode.GenerateKey(), netcode.GenerateKey()
	queue := lobby.Queue{Match: Match, Region: "local", MinPlayers: 2, MaxPlayers: 2}
	r, err := dir.FindOrCreate(owner.Public(), queue)
	if err != nil {
		t.Fatal(err)
	}
	if joined, err := dir.FindOrCreate(friend.Public(), queue); err != nil || joined.ID != r.ID {
		t.Fatal("matchmaking", err)
	}
	for _, key := range []netcode.PublicKey{owner.Public(), friend.Public()} {
		if _, err := dir.SetReady(r.ID, key, true); err != nil {
			t.Fatal(err)
		}
	}
	roster, err := dir.Start(r.ID, owner.Public(), host.Public())
	if err != nil {
		t.Fatal(err)
	}
	save := filepath.Join(t.TempDir(), "match.json")
	serveMatch(t, save, host, owner, roster, false)
	serveMatch(t, save, host, owner, roster, true)
}

func serveMatch(t *testing.T, path string, host, player netcode.PrivateKey, roster lobby.Roster, restart bool) {
	socket, err := netcode.ListenUDP("127.0.0.1:0")
	if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) {
		t.Skipf("loopback denied: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	type startup struct {
		address   netip.AddrPort
		tick, sum uint64
	}
	ready := make(chan startup, 1)
	done := make(chan error, 1)
	games, err := directory.New(1)
	if err != nil {
		t.Fatal(err)
	}
	web := httptest.NewServer(games)
	defer web.Close()
	browser := directory.Client{URL: web.URL, HTTP: web.Client()}
	filter := directory.Filter{Match: roster.Match, Region: "local"}
	var sim *tally
	cfg := server.Config{
		Key: host, Protocol: Protocol, Players: roster.Keys[1:], Listen: "127.0.0.1:0", SaveFile: path,
		Listing: &server.Listing{Directory: games, Name: "Tally", Region: "local"}, MaxPlayers: 1,
		Game: func(slots int) (*core.App, *rollback.Session, error) {
			a, s, p, err := NewGame(slots, 0)
			sim = p
			return a, s, err
		},
		Online: func(c *online.Config) { c.Match = roster.Match; sim.snapshots(c) },
		Ready:  func(addr netip.AddrPort) { ready <- startup{addr, sim.s.Tick(), sim.sum} },
	}
	go func() { done <- server.Run(ctx, cfg); close(done) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
		if servers := games.List(filter); len(servers) != 0 {
			t.Error("stopped server still listed")
		}
	}()
	var info startup
	select {
	case info = <-ready:
	case err := <-done:
		t.Fatal("startup", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if restart && (info.tick == 0 || info.sum == 0) || !restart && (info.tick != 0 || info.sum != 0) {
		t.Fatalf("unexpected initial state %+v", info)
	}
	app, s, p, err := NewGame(len(roster.Keys), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	end, err := netcode.NewEndpoint(socket, netcode.Config{Key: player, Protocol: Protocol})
	if err != nil {
		t.Fatal(err)
	}
	servers, err := browser.List(ctx, filter)
	if err != nil || len(servers) != 1 || servers[0].Key != roster.Keys[0] || servers[0].Addr != info.address ||
		servers[0].Capacity != 1 || servers[0].Players != 0 {
		t.Fatalf("directory at startup: %+v, %v", servers, err)
	}
	client := online.Config{Session: s, Endpoint: end, Local: 1, Keys: roster.Keys, Host: servers[0].Addr, Match: roster.Match}
	p.snapshots(&client)
	var loaded uint64
	load := client.LoadSnapshot
	client.LoadSnapshot = func(data []byte) error {
		if err := load(data); err != nil {
			return err
		}
		loaded = p.sum
		return nil
	}
	game, err := online.New(client)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := app.SetTickDriver(game.Driver(func() time.Duration { return time.Since(start) }, func() []byte { return []byte{7} })); err != nil {
		t.Fatal(err)
	}
	frame := time.NewTicker(time.Second / 60)
	defer frame.Stop()
	for {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case err := <-done:
			t.Fatal("server stopped", err)
		case <-frame.C:
			app.Clock().RequestTicks(1)
			if err := app.FrameUpdate(0); err != nil {
				t.Fatal(err)
			}
			// The client only confirms ticks after receiving them from
			// the server. Wait past one full checkpoint interval.
			if s.Confirmed() > info.tick+60 {
				if !game.Connected(0) || restart && loaded != info.sum {
					t.Fatalf("connected=%v restored=%d want %d", game.Connected(0), loaded, info.sum)
				}
				servers, err := browser.List(ctx, filter)
				if err != nil || len(servers) != 1 || servers[0].Players != 1 {
					t.Fatalf("directory after join: %+v, %v", servers, err)
				}
				t.Logf("started at tick %d, guest confirmed %d, restored tally %d, listed %d/%d players", info.tick, s.Confirmed(), loaded, servers[0].Players, servers[0].Capacity)
				return
			}
		}
	}
}
