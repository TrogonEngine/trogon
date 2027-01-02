package steam

import (
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/steam/internal/fakesteam"
)

func serverConfig(library, token string) ServerConfig {
	return ServerConfig{
		Library: library, Address: netip.MustParseAddrPort("127.0.0.1:27015"), QueryPort: 27016,
		Version: "1.2.0.0", Product: "480", Token: token, Listed: true,
		ServerInfo: ServerInfo{Name: "Harbor", Map: "bay", MaxPlayers: 8},
	}
}

func TestServer(t *testing.T) {
	library := fakesteam.Build(t)
	for _, token := range []string{"", "secret"} {
		s, err := OpenServer(serverConfig(library, token))
		if err != nil {
			t.Fatal(err)
		}
		ok(t, s.WaitConnected(t.Context()))
		check(t, "ID", s.ID(), theServer)
		check(t, "Connected", s.Connected(), true)
		ok(t, s.Show(ServerInfo{Name: "Harbor", Map: "cave", MaxPlayers: 8}))
		events(t, s.Session)
		ok(t, s.CheckTicket(ana, []byte("ticket")))
		check(t, "events", events(t, s.Session), []Event{PlayerChecked{ana, ana, nil}})
		ok(t, s.EndTicket(ana))
		ok(t, s.Close())
	}
	bad := serverConfig(library, "")
	bad.QueryPort = 1
	if s, err := OpenServer(bad); !errors.Is(err, ErrUnavailable) || s.Available() {
		t.Errorf("a failed start: %v", err)
	}
	bad.Address = netip.MustParseAddrPort("[::1]:27015")
	if s, err := OpenServer(bad); err == nil || s.Available() {
		t.Error("took an IPv6 address")
	}
}

// TestNetcode plays over Steam's network: a player and a server, both on the
// fake library, which a real process cannot do.
func TestNetcode(t *testing.T) {
	library := fakesteam.Build(t)
	client, err := Open(Config{App: 480, Library: library})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	opened.Store(false)
	server, err := OpenServer(serverConfig(library, ""))
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()

	var asked []ID // on the server's thread, read after the last frame
	host, err := server.Transport(TransportConfig{Accept: func(id ID) bool { asked = append(asked, id); return server.ID() == theServer }})
	if err != nil {
		t.Fatal(err)
	}
	guest, err := client.Transport(TransportConfig{})
	if err != nil {
		t.Fatal(err)
	}
	secret, key := netcode.GenerateSecret(), netcode.GenerateKey()
	a, err := netcode.NewEndpoint(host, netcode.Config{Key: key, Secret: secret, Protocol: "test", Authorize: func(netcode.PublicKey) bool { return true }})
	if err != nil {
		t.Fatal(err)
	}
	b, err := netcode.NewEndpoint(guest, netcode.Config{Key: netcode.GenerateKey(), Secret: secret, Protocol: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Dial(0, Address(server.ID()), key.Public()); err != nil {
		t.Fatal(err)
	}
	peers := map[*netcode.Endpoint]*netcode.Peer{}
	sent, got := false, ""
	for start := time.Now(); got == ""; time.Sleep(time.Millisecond) {
		now := time.Since(start)
		if now > 10*time.Second {
			t.Fatalf("no command arrived, connected: %d", len(peers))
		}
		ok(t, client.Frame())
		ok(t, server.Frame())
		for _, e := range []*netcode.Endpoint{a, b} {
			e.Poll(now)
			for event, more := e.NextEvent(); more; event, more = e.NextEvent() {
				peers[e] = event.Peer
			}
		}
		if p := peers[b]; p != nil && !sent {
			ok(t, p.SendCommand(0, []byte("jump")))
			sent = true
		}
		if p := peers[a]; p != nil {
			if _, data, more := p.RecvCommand(); more {
				got = string(data)
			}
		}
		a.Flush(now)
		b.Flush(now)
	}
	check(t, "command", got, "jump")
	if len(asked) == 0 || asked[0] != me {
		t.Errorf("Accept was asked for %v", asked)
	}
	from, _ := AddressID(peers[a].Addr())
	check(t, "the peer's ID", from, me)
}
