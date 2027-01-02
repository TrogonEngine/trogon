package relay

import (
	"errors"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/trogonengine/trogon/network/netcode"
)

// silent is the allocation of a server that does not answer for the time
// being: a datagram to a new peer waits for what admit says.
type silent struct {
	net.PacketConn
	peer  netip.Addr
	admit chan error
}

func (s *silent) WriteTo(b []byte, to net.Addr) (int, error) {
	if to.(*net.UDPAddr).AddrPort().Addr() == s.peer {
		if err := <-s.admit; err != nil {
			return 0, err
		}
	}
	return s.PacketConn.WriteTo(b, to)
}

// Sending to a peer that the TURN server has yet to admit does not hold up
// the game, or the datagrams to the others.
func TestNewPeerDoesNotBlock(t *testing.T) {
	listen := func(ip string) *netcode.UDP {
		u, err := netcode.ListenUDP(ip + ":0")
		if err != nil {
			t.Skip("needs a second loopback address:", err)
		}
		t.Cleanup(func() { u.Close() })
		return u
	}
	fresh, known := listen("127.0.0.2"), listen("127.0.0.1")
	socket, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	conn := &silent{socket, fresh.Addr().Addr(), make(chan error)}
	a := newAllocation(conn)
	u := netcode.NewUDP(a)
	send := func(to *netcode.UDP, b byte) {
		t.Helper()
		done := make(chan error, 1)
		go func() { done <- u.Send(0, to.Addr(), []byte{b}) }()
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the send waits for the server")
		}
	}
	arrives := func(at *netcode.UDP, want byte) {
		t.Helper()
		var b [8]byte
		for range 500 {
			if n, _, ok := at.Receive(0, b[:]); ok {
				if n != 1 || b[0] != want {
					t.Fatalf("got %v, want %d", b[:n], want)
				}
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("datagram %d did not arrive", want)
	}
	send(fresh, 1)
	send(fresh, 2) // lost
	send(known, 3)
	arrives(known, 3)
	conn.admit <- errors.New("refused")
	for asked := false; !asked; { // the next one asks again
		send(fresh, 4)
		select {
		case conn.admit <- nil:
			asked = true
		case <-time.After(10 * time.Millisecond):
		}
	}
	arrives(fresh, 4)
	close(conn.admit)
	if err := errors.Join(u.Close(), a.wait()); err != nil {
		t.Fatal(err)
	}
}
