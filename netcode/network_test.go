package netcode

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"math/bits"
	"net"
	"net/netip"
	"runtime"
	"testing"
	"time"
)

func TestNetworkStatistics(t *testing.T) {
	const n = 20_000
	run := func(link Link, size int) (arrived map[uint32]int, flipped int, order []uint32, last time.Duration) {
		network, err := NewNetwork(3, link)
		if err != nil {
			t.Fatal(err)
		}
		a, b := network.Port(addrA), network.Port(addrB)
		arrived = map[uint32]int{}
		msg, buf := make([]byte, size), make([]byte, MTU)
		for i := range n {
			now := time.Duration(i) * time.Millisecond
			binary.BigEndian.PutUint32(msg, uint32(i))
			if err := a.Send(now, addrB, msg); err != nil {
				t.Fatal(err)
			}
			for m, from, ok := b.Receive(now, buf); ok; m, from, ok = b.Receive(now, buf) {
				if m != size || from != addrA {
					t.Fatalf("%d bytes from %v", m, from)
				}
				for _, x := range buf[4:m] {
					flipped += bits.OnesCount8(x)
				}
				id := binary.BigEndian.Uint32(buf)
				arrived[id]++
				order = append(order, id)
				last = now - time.Duration(id)*time.Millisecond
			}
		}
		return arrived, flipped, order, last
	}
	near := func(what string, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > 0.02 {
			t.Errorf("%s = %.3f, want %.3f", what, got, want)
		}
	}
	got, _, order, delay := run(Link{Delay: 50 * time.Millisecond, Loss: 0.25}, 8)
	near("loss", 1-float64(len(got))/n, 0.25)
	if delay != 50*time.Millisecond {
		t.Errorf("delay %v", delay)
	}
	for i := 1; i < len(order); i++ {
		if order[i] <= order[i-1] {
			t.Fatal("reordered without being asked to")
		}
	}
	got, _, _, _ = run(Link{Duplicate: 0.1}, 8)
	twice := 0
	for _, c := range got {
		twice += c - 1
	}
	near("duplicates", float64(twice)/n, 0.1)
	_, _, order, _ = run(Link{Reorder: 0.1, ReorderDelay: 50 * time.Millisecond}, 8)
	late := 0
	newest := uint32(0)
	for _, id := range order {
		if id < newest {
			late++
		}
		newest = max(newest, id)
	}
	near("late", float64(late)/n, 0.1)
	_, flipped, _, _ := run(Link{Corrupt: 0.2}, 1000)
	if perPacket := float64(flipped) / n; perPacket < 0.4 || perPacket > 0.6 {
		t.Errorf("%.2f bits flipped for each datagram, want 0.2 times 2.5", perPacket)
	}
	// 1000 bytes each millisecond on a line for half of that.
	got, _, _, _ = run(Link{Bandwidth: 500_000}, 1000)
	near("through a full line", float64(len(got))/n, 0.5)
}

func TestNetworkErrors(t *testing.T) {
	for _, l := range []Link{
		{Loss: -0.1}, {Loss: math.NaN()}, {Corrupt: 1.1}, {Duplicate: 2}, {Reorder: math.Inf(1)},
		{Delay: -1}, {Jitter: 2 * time.Hour}, {ReorderDelay: -1}, {Queue: -1}, {Bandwidth: -1},
	} {
		if _, err := NewNetwork(1, l); err == nil {
			t.Errorf("took %+v", l)
		}
	}
	n, err := NewNetwork(1, Link{})
	if err != nil {
		t.Fatal(err)
	}
	if err := n.SetLink(Link{Loss: 2}); err == nil {
		t.Error("SetLink took a loss of 2")
	}
	p := n.Port(addrA)
	if err := p.Send(0, addrB, []byte{1}); err != ErrNoRoute {
		t.Errorf("send to nowhere: %v", err)
	}
	if n.Port(addrA) != p || p.Addr() != addrA {
		t.Error("the port changed")
	}
	if err := p.Send(0, addrA, make([]byte, MaxDatagram+1)); err == nil {
		t.Error("sent more than MaxDatagram")
	}
	for range portBacklog + 10 {
		if err := p.Send(0, addrA, []byte{1}); err != nil {
			t.Fatal(err)
		}
	}
	if len(p.queue) != portBacklog {
		t.Errorf("%d datagrams under way", len(p.queue))
	}
}

// plainConn hides the methods of *net.UDPConn that NewUDP prefers.
type plainConn struct{ net.PacketConn }

func TestRealUDP(t *testing.T) {
	for _, tt := range []struct {
		name string
		wrap func(net.PacketConn) net.PacketConn
	}{
		{"UDPConn", func(c net.PacketConn) net.PacketConn { return c }},
		{"PacketConn", func(c net.PacketConn) net.PacketConn { return plainConn{c} }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			open := func() *UDP {
				c, err := net.ListenPacket("udp4", "127.0.0.1:0")
				if err != nil {
					t.Skip("no loopback UDP here:", err)
				}
				u := NewUDP(tt.wrap(c))
				t.Cleanup(func() { u.Close() })
				return u
			}
			ua, ub := open(), open()
			ka, kb := GenerateKey(), GenerateKey()
			ea, err := NewEndpoint(ua, Config{Key: ka})
			if err != nil {
				t.Fatal(err)
			}
			eb, err := NewEndpoint(ub, Config{Key: kb, Authorize: func(k PublicKey) bool { return k == ka.Public() }})
			if err != nil {
				t.Fatal(err)
			}
			a, err := ea.Dial(0, ub.Addr(), kb.Public())
			if err != nil {
				t.Fatal(err)
			}
			const ticks = 300
			blob := make([]byte, 200_000)
			seeded(1, 1).Read(blob)
			var b *Peer
			var received []byte
			buf := make([]byte, 32<<10)
			rest := blob
			var sent, got uint64
			start := time.Now()
			for got < ticks || len(received) < len(blob) {
				now := time.Since(start)
				if now > 20*time.Second {
					t.Fatalf("%d ticks, %d bytes after %v: %+v", got, len(received), now, eb.Stats())
				}
				ea.Poll(now)
				eb.Poll(now)
				for _, ev := range events(eb) {
					if ev.Kind == EventConnected {
						b = ev.Peer
					}
				}
				if sent < ticks && a.SendCommand(sent, command(0, sent)) == nil {
					sent++
				}
				rest = rest[a.SendBulk(rest):]
				if b != nil {
					for tick, data, ok := b.RecvCommand(); ok; tick, data, ok = b.RecvCommand() {
						if tick != got || !bytes.Equal(data, command(0, tick)) {
							t.Fatalf("tick %d is wrong", tick)
						}
						got++
					}
					received = append(received, buf[:b.RecvBulk(buf)]...)
				}
				ea.Flush(now)
				eb.Flush(now)
				time.Sleep(time.Millisecond)
			}
			if !bytes.Equal(received, blob) {
				t.Error("the blob changed")
			}
			if b.Key() != ka.Public() || b.Addr() != ua.Addr() {
				t.Errorf("peer %v at %v", b.Key(), b.Addr())
			}
		})
	}
}

// scriptConn is a net.PacketConn whose reads follow a script: a datagram of so
// many bytes, or -1 for an error. Like a Windows socket it reports a datagram
// that does not fit the buffer as an error.
type scriptConn struct {
	net.PacketConn // for the methods nobody calls
	sizes          []int
	closed         chan struct{}
}

func (c *scriptConn) ReadFrom(b []byte) (int, net.Addr, error) {
	if len(c.sizes) == 0 {
		<-c.closed
		return 0, nil, net.ErrClosed
	}
	n := c.sizes[0]
	c.sizes = c.sizes[1:]
	if n < 0 || n > len(b) {
		return 0, nil, errors.New("the socket says no")
	}
	return n, net.UDPAddrFromAddrPort(addrA), nil
}

func (c *scriptConn) Close() error {
	close(c.closed)
	return nil
}

func TestUDPReaderDoesNotWaitForOthersMistakes(t *testing.T) {
	const rounds = 3000
	for _, tt := range []struct {
		name    string
		bad     int
		dropped uint64
	}{
		{"oversized datagrams", 2000, rounds},
		{"largest datagrams", 65507, rounds},
		{"errors", -1, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := &scriptConn{closed: make(chan struct{})}
			for range rounds {
				c.sizes = append(c.sizes, tt.bad, 100)
			}
			start := time.Now()
			u := NewUDP(c)
			defer u.Close()
			buf := make([]byte, MTU)
			got := 0
			for got+int(u.Dropped()-min(u.Dropped(), tt.dropped)) < rounds {
				n, from, ok := u.Receive(0, buf)
				if !ok {
					// A wait of 1 ms after each would add up to 3 s.
					if time.Since(start) > 2500*time.Millisecond {
						t.Fatalf("%d of %d datagrams, %d dropped after %v", got, rounds, u.Dropped(), time.Since(start))
					}
					runtime.Gosched()
					continue
				}
				if n != 100 || from != addrA {
					t.Fatalf("%d bytes from %v", n, from)
				}
				got++
			}
			if u.Dropped() < tt.dropped {
				t.Errorf("%d dropped, want %d", u.Dropped(), tt.dropped)
			}
		})
	}
	t.Run("an error that stays", func(t *testing.T) {
		c := &scriptConn{closed: make(chan struct{})}
		for range patientErrors + 20 {
			c.sizes = append(c.sizes, -1)
		}
		c.sizes = append(c.sizes, 100)
		start := time.Now()
		u := NewUDP(c)
		defer u.Close()
		for _, _, ok := u.Receive(0, make([]byte, MTU)); !ok; _, _, ok = u.Receive(0, make([]byte, MTU)) {
			runtime.Gosched()
		}
		if took := time.Since(start); took < 20*time.Millisecond {
			t.Errorf("no wait between %d errors in a row: %v", patientErrors+20, took)
		}
	})
}

func TestUDPDropsWhatDoesNotFit(t *testing.T) {
	u, err := ListenUDP("127.0.0.1:0")
	if err != nil {
		t.Skip("no loopback UDP here:", err)
	}
	c, err := net.Dial("udp", u.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	wait := func(what string, done func() bool) {
		t.Helper()
		for start := time.Now(); !done(); time.Sleep(time.Millisecond) {
			if time.Since(start) > 10*time.Second {
				t.Fatal("waited too long for", what)
			}
		}
	}
	c.Write(make([]byte, MaxDatagram+1))
	wait("the large datagram", func() bool { return u.Dropped() == 1 })
	// Nobody calls Receive: the queue fills and the rest is dropped.
	for i := 0; i < udpQueue+50 || u.Dropped() == 1; i++ {
		c.Write([]byte{1})
		if i%50 == 0 {
			time.Sleep(time.Millisecond)
		}
		if i > 100*udpQueue {
			t.Fatal("nothing was dropped")
		}
	}
	buf := make([]byte, MTU)
	n := 0
	for _, _, ok := u.Receive(0, buf); ok; _, _, ok = u.Receive(0, buf) {
		n++
	}
	if n < udpQueue {
		t.Errorf("%d datagrams were kept, want %d", n, udpQueue)
	}
	if err := u.Close(); err != nil {
		t.Error(err)
	}
	if err := u.Close(); err != net.ErrClosed {
		t.Errorf("second Close: %v", err)
	}
	if _, err := ListenUDP("nonsense"); err == nil {
		t.Error("listened on nonsense")
	}
	if err := u.Send(0, netip.MustParseAddrPort("127.0.0.1:9"), []byte{1}); err == nil {
		t.Error("sent on a closed socket")
	}
}
