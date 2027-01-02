package relay

import (
	"bytes"
	"crypto/rand"
	"errors"
	"net/netip"
	"os"
	"testing"
	"time"

	"github.com/trogonengine/trogon/network/netcode"
)

// Run on both machines with the peer's reachable IP and UDP port.
// A fresh tag prevents a stale packet from completing a new test.
func TestLivePeer(t *testing.T) {
	bind, target := os.Getenv("TROGON_UDP_BIND"), os.Getenv("TROGON_UDP_PEER")
	if bind == "" && target == "" {
		t.Skip("no remote UDP peer configured")
	}
	local, err := netip.ParseAddrPort(bind)
	if err != nil || local.Port() == 0 {
		t.Fatal("set TROGON_UDP_BIND to the local IP and fixed port")
	}
	peer, err := netip.ParseAddrPort(target)
	if err != nil || !peer.Addr().IsGlobalUnicast() || peer.Port() == 0 || local == peer {
		t.Fatal("set TROGON_UDP_PEER to the other host's unicast IP and port")
	}
	u, err := netcode.ListenUDP(local.String())
	if err != nil {
		t.Fatal(err)
	}
	defer u.Close()
	if err = peerRoundTrip(u, peer, 45*time.Second); err != nil {
		t.Fatal(err)
	}
}

func peerRoundTrip(u *netcode.UDP, peer netip.AddrPort, timeout time.Duration) error {
	packet := make([]byte, netcode.MaxDatagram)
	copy(packet, "Q-Trogon")
	rand.Read(packet[8:24])
	buf := make([]byte, len(packet))
	deadline := time.Now().Add(timeout)
	var linger time.Time
	answered, received := false, false
	for time.Now().Before(deadline) {
		if linger.IsZero() {
			if err := u.Send(0, peer, packet); err != nil {
				return err
			}
		} else if time.Now().After(linger) {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
		for range 16 {
			n, from, ok := u.Receive(0, buf)
			if !ok {
				break
			}
			if from != peer || n != len(packet) {
				continue
			}
			switch {
			case buf[0] == 'Q' && bytes.Equal(buf[1:8], packet[1:8]) && !bytes.Equal(buf[8:24], packet[8:24]):
				buf[0] = 'A'
				if err := u.Send(0, peer, buf); err != nil {
					return err
				}
				answered = true
			case buf[0] == 'A' && bytes.Equal(buf[1:], packet[1:]):
				received = true
			}
			if answered && received && linger.IsZero() {
				// Keep answering while the other end completes its own exchange.
				linger = time.Now().Add(time.Second)
			}
		}
	}
	if linger.IsZero() {
		return errors.New("UDP peer round trip timed out")
	}
	return nil
}

func TestPeerRoundTrip(t *testing.T) {
	for _, bind := range []string{"127.0.0.1:0", "[::1]:0"} {
		t.Run(bind, func(t *testing.T) {
			a, err := netcode.ListenUDP(bind)
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			b, err := netcode.ListenUDP(bind)
			if err != nil {
				t.Fatal(err)
			}
			defer b.Close()
			done := make(chan error, 1)
			go func() { done <- peerRoundTrip(a, b.Addr(), 4*time.Second) }()
			err = peerRoundTrip(b, a.Addr(), 4*time.Second)
			if err = errors.Join(err, <-done); err != nil {
				t.Fatal(err)
			}
		})
	}
}
