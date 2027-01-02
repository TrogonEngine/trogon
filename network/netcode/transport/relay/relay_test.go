package relay

import (
	"bytes"
	"net/netip"
	"testing"
	"time"

	"github.com/trogonengine/trogon/network/netcode"
)

func exchange(t *testing.T, a, b *netcode.UDP, addrA, addrB netip.AddrPort) {
	t.Helper()
	buf := make([]byte, netcode.MaxDatagram)
	for i := range 2 {
		payload := bytes.Repeat([]byte{byte(23 + i)}, netcode.MaxDatagram)
		deadline := time.Now().Add(4 * time.Second)
		for {
			if err := a.Send(0, addrB, payload); err != nil {
				t.Fatal(err)
			}
			time.Sleep(10 * time.Millisecond)
			n, from, ok := b.Receive(0, buf)
			if ok && bytes.Equal(buf[:n], payload) {
				if from.Addr().Unmap() != addrA.Addr().Unmap() || from.Port() != addrA.Port() {
					t.Fatalf("unexpected sender %v, want %v", from, addrA)
				}
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("datagram %d timed out", i)
			}
		}
		a, b = b, a
		addrA, addrB = addrB, addrA
	}
}

func TestSocketFamilies(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:0", "[::1]:0"} {
		t.Run(addr, func(t *testing.T) {
			a, err := netcode.ListenUDP(addr)
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			b, err := netcode.ListenUDP(addr)
			if err != nil {
				t.Fatal(err)
			}
			defer b.Close()
			exchange(t, a, b, a.Addr(), b.Addr())
		})
	}
}
