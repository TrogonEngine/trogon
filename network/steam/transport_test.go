package steam

import (
	"net/netip"
	"testing"
	"time"

	"github.com/trogonengine/trogon/network/steam/internal/fakesteam"
)

func mustAddress(t *testing.T, s string) netip.AddrPort {
	t.Helper()
	a, err := netip.ParseAddrPort(s)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestAddress(t *testing.T) {
	id, found := AddressID(Address(ana))
	check(t, "ID", []any{id, found}, []any{ana, true})
	for _, a := range []string{"10.0.0.1:1", "[fd53:5445:414d::1]:2", "[fd53:5445:414e::1]:1", "[fd53:5445:414d::]:1"} {
		if id, found := AddressID(mustAddress(t, a)); found {
			t.Errorf("%s became %v", a, id)
		}
	}
	if _, found := AddressID(netip.AddrPort{}); found {
		t.Error("no address became an ID")
	}
}

func TestTransport(t *testing.T) {
	c := openClient(t)
	tr, err := c.Transport(TransportConfig{Channel: 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Transport(TransportConfig{Channel: 2}); err == nil {
		t.Error("two transports share a channel")
	}
	check(t, "RelayReady", c.RelayReady(), true)
	buf := make([]byte, 1500)
	if err := tr.Send(0, mustAddress(t, "10.0.0.1:1"), []byte("x")); err == nil {
		t.Error("sent to an address that is no Steam ID")
	}
	data := []byte("ping")
	ok(t, tr.Send(0, Address(ana), data)) // Ana answers with the same
	data[0] = 'x'                         // the caller uses its buffer again
	ok(t, tr.Send(0, Address(ana), make([]byte, 1300)))
	ok(t, c.Frame())
	n, from, got := tr.Receive(1, buf)
	check(t, "received", []any{string(buf[:n]), from, got}, []any{"ping", Address(ana), true})
	if _, _, got := tr.Receive(1, buf); got {
		t.Error("took a message that is too long")
	}
	// It also arrives without frames.
	ok(t, tr.Send(0, Address(bob), []byte("again")))
	for now := time.Duration(2); ; now++ {
		if _, from, got := tr.Receive(now, buf); got {
			check(t, "from", from, Address(bob))
			break
		}
		if now > 2000 {
			t.Fatal("nothing arrived")
		}
		time.Sleep(time.Millisecond)
	}
	ok(t, tr.Close())
	if tr.Send(0, Address(ana), []byte("x")) == nil {
		t.Error("sent after the end")
	}
}

// TestTransportLastWords closes a transport right after sending, as a player
// who leaves does.
func TestTransportLastWords(t *testing.T) {
	library := fakesteam.Build(t)
	client, err := Open(Config{App: 480, Library: library})
	ok(t, err)
	defer client.Close()
	opened.Store(false) // both in one process, only here
	server, err := OpenServer(serverConfig(library, ""))
	ok(t, err)
	defer server.Close()
	host, err := server.Transport(TransportConfig{Accept: func(ID) bool { return true }})
	ok(t, err)
	guest, err := client.Transport(TransportConfig{})
	ok(t, err)
	for range 3 {
		ok(t, guest.Send(0, Address(server.ID()), []byte("bye")))
	}
	ok(t, guest.Close())
	ok(t, server.Frame()) // accepts the guest and then takes the messages
	buf := make([]byte, 1500)
	for range 3 {
		n, from, got := host.Receive(0, buf)
		check(t, "received", []any{string(buf[:n]), from, got}, []any{"bye", Address(client.ID()), true})
	}
}
