package relay

import (
	"net"
	"net/netip"
	"testing"

	"github.com/pion/stun/v4"
)

func TestIPv6STUN(t *testing.T) {
	socket, err := net.ListenPacket("udp6", "[::1]:0")
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()
	done := make(chan error, 1)
	go func() {
		buf := make([]byte, 2048)
		n, from, err := socket.ReadFrom(buf)
		if err != nil {
			done <- err
			return
		}
		req := stun.Message{Raw: buf[:n]}
		if err = req.Decode(); err != nil {
			done <- err
			return
		}
		addr := from.(*net.UDPAddr)
		resp, err := stun.Build(&req, stun.BindingSuccess, stun.XORMappedAddress{IP: addr.IP, Port: addr.Port}, stun.Fingerprint)
		if err == nil {
			_, err = socket.WriteTo(resp.Raw, from)
		}
		done <- err
	}()
	e, err := Open(Config{STUN: socket.LocalAddr().String()})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	if e.Mapped.Addr() != netip.IPv6Loopback() || e.Mapped.Port() != e.Addr().Port() {
		t.Fatal(e.Mapped)
	}
}
