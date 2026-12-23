package relay

import (
	"bytes"
	"net"
	"net/netip"
	"os"
	"testing"
	"time"

	"github.com/pion/stun/v4"
	"github.com/pion/turn/v5"
	"github.com/trogonengine/trogon/netcode"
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

func pionClient(server, user, password, realm string) func(net.PacketConn) (Client, error) {
	return func(socket net.PacketConn) (Client, error) {
		family := turn.RequestedAddressFamilyIPv4
		if socket.LocalAddr().(*net.UDPAddr).IP.To4() == nil {
			family = turn.RequestedAddressFamilyIPv6
		}
		return turn.NewClient(&turn.ClientConfig{Conn: socket, TURNServerAddr: server, Username: user, Password: password, Realm: realm, RequestedAddressFamily: family})
	}
}

func TestSTUNTURN(t *testing.T) {
	for _, ip := range []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback} {
		t.Run(ip.String(), func(t *testing.T) { checkSTUNTURN(t, ip) })
	}
}

func checkSTUNTURN(t *testing.T, ip net.IP) {
	listen, err := net.ListenPacket("udp", net.JoinHostPort(ip.String(), "0"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{STUN: listen.LocalAddr().String()}
	const username, password, testRealm = "game", "test-only", "local"
	server, err := turn.NewServer(turn.ServerConfig{
		Realm: testRealm, StrictAddressFamily: true,
		AuthHandler: func(a *turn.RequestAttributes) (string, []byte, bool) {
			return a.Username, turn.GenerateAuthKey(a.Username, a.Realm, password), a.Username == username && a.Realm == testRealm
		},
		PacketConnConfigs: []turn.PacketConnConfig{{PacketConn: listen, RelayAddressGenerator: &turn.RelayAddressGeneratorStatic{RelayAddress: ip, Address: ip.String()}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	direct, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer direct.Close()
	if direct.Mapped.Port() != direct.Addr().Port() || !direct.Mapped.Addr().IsLoopback() {
		t.Fatal(direct.Mapped)
	}
	cfg.NewClient = pionClient(cfg.STUN, username, password, testRealm)
	relayed, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer relayed.Close()
	if relayed.Addr().Addr().Unmap().String() != ip.String() || direct.Mapped.Addr() != relayed.Addr().Addr().Unmap() {
		t.Fatal("unexpected allocation family", relayed.Addr(), direct.Mapped)
	}
	if relayed.Mapped == relayed.Addr() {
		t.Fatal("relay reused mapped endpoint")
	}
	exchange(t, relayed.UDP, direct.UDP, relayed.Addr(), direct.Mapped)
	exchangeAllocations(t, cfg, relayed)
}

// Point at the deployment's own STUN/TURN service. Two allocations allow
// the round trip even when the CI runner has no public inbound UDP port.
func TestLiveService(t *testing.T) {
	cfg := Config{STUN: os.Getenv("TROGON_STUN")}
	if server := os.Getenv("TROGON_TURN"); server != "" {
		if cfg.STUN == "" {
			cfg.STUN = server
		}
		cfg.NewClient = pionClient(server, os.Getenv("TROGON_TURN_USER"), os.Getenv("TROGON_TURN_PASSWORD"), os.Getenv("TROGON_TURN_REALM"))
	}
	if cfg.STUN == "" {
		t.Skip("no live service configured")
	}
	a, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if !a.Mapped.IsValid() || a.Mapped.Port() == 0 {
		t.Fatal("missing STUN mapping")
	}
	if cfg.NewClient == nil {
		return
	}
	exchangeAllocations(t, cfg, a)
}

func exchangeAllocations(t *testing.T, cfg Config, a *Endpoint) {
	t.Helper()
	b, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	// Grant reverse permission before sending the first datagram.
	if err = b.Send(0, a.Addr(), []byte("ready")); err != nil {
		t.Fatal(err)
	}
	exchange(t, a.UDP, b.UDP, a.Addr(), b.Addr())
}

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
