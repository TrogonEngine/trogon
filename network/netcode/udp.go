package netcode

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

// udpQueue is how many datagrams may wait between two calls of Poll: about
// 630 kB. More are dropped, as the network would.
const udpQueue = 512

// UDP is a Transport over a net.PacketConn. One goroutine reads the socket
// into a queue of fixed size, because a socket cannot be read without
// blocking. A *net.UDPConn is read and written without allocating.
type UDP struct {
	conn net.PacketConn
	fast addrPortConn // conn, if it can

	full, free chan *udpPacket
	dropped    atomic.Uint64
	closed     chan struct{}
	close      sync.Once
	tasks      *core.TaskGroup
}

type udpPacket struct {
	n    int
	from netip.AddrPort
	b    [MaxDatagram]byte
}

type addrPortConn interface {
	ReadFromUDPAddrPort(b []byte) (int, netip.AddrPort, error)
	WriteToUDPAddrPort(b []byte, to netip.AddrPort) (int, error)
}

// ListenUDP opens a UDP socket on address, such as ":7777", or ":0" for any
// free port.
func ListenUDP(address string) (*UDP, error) {
	conn, err := net.ListenPacket("udp", address)
	if err != nil {
		return nil, fmt.Errorf("netcode: %w", err)
	}
	return NewUDP(conn), nil
}

// NewUDP takes over conn and starts reading it. Close ends both.
func NewUDP(conn net.PacketConn) *UDP {
	u := &UDP{
		conn:   conn,
		full:   make(chan *udpPacket, udpQueue),
		free:   make(chan *udpPacket, udpQueue),
		closed: make(chan struct{}),
		tasks:  core.NewTaskGroup(context.Background(), "netcode.udp", nil),
	}
	u.fast, _ = conn.(addrPortConn)
	packets := make([]udpPacket, udpQueue)
	for i := range packets {
		u.free <- &packets[i]
	}
	_ = u.tasks.Go("read", func(context.Context) error { u.read(); return nil }) // a new group takes tasks
	return u
}

// Addr returns the local address.
func (u *UDP) Addr() netip.AddrPort { return addrPort(u.conn.LocalAddr()) }

// Dropped returns how many datagrams were dropped because the queue was
// full, or they were over MaxDatagram.
func (u *UDP) Dropped() uint64 { return u.dropped.Load() }

// Close closes the socket and waits for the reading goroutine.
func (u *UDP) Close() error {
	err := net.ErrClosed
	u.close.Do(func() {
		close(u.closed)
		// Closing the socket ends the read that is under way.
		err = errors.Join(u.conn.Close(), u.tasks.Shutdown(time.Second))
	})
	return err
}

// patientErrors is how many reads in a row may fail before the reader waits
// between them.
const patientErrors = 100

func (u *UDP) read() {
	// Room for any datagram: Windows reports one that does not fit as an
	// error, others cut it short.
	buf := make([]byte, 1<<16)
	errs := 0
	for {
		n, from, err := u.readFrom(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			// Some systems report here that an earlier datagram of ours was
			// refused. That says nothing about the socket. Wait only when
			// the error stays.
			if errs++; errs > patientErrors {
				select {
				case <-u.closed:
					return
				case <-time.After(time.Millisecond):
				}
			}
			continue
		}
		errs = 0
		if n > MaxDatagram {
			u.dropped.Add(1)
			continue
		}
		select {
		case p := <-u.free:
			p.n, p.from = copy(p.b[:], buf[:n]), from
			u.full <- p // there is a place for every packet
		default:
			u.dropped.Add(1) // read all the same, so the socket holds nothing stale
		}
	}
}

func (u *UDP) readFrom(b []byte) (int, netip.AddrPort, error) {
	if u.fast != nil {
		return u.fast.ReadFromUDPAddrPort(b)
	}
	n, from, err := u.conn.ReadFrom(b)
	if err != nil {
		return 0, netip.AddrPort{}, err
	}
	return n, addrPort(from), nil
}

// Send implements Transport.
func (u *UDP) Send(_ time.Duration, to netip.AddrPort, b []byte) error {
	var err error
	if u.fast != nil {
		_, err = u.fast.WriteToUDPAddrPort(b, to)
	} else {
		_, err = u.conn.WriteTo(b, net.UDPAddrFromAddrPort(to))
	}
	return err
}

// Receive implements Transport.
func (u *UDP) Receive(_ time.Duration, b []byte) (int, netip.AddrPort, bool) {
	select {
	case p := <-u.full:
		n, from := copy(b, p.b[:p.n]), p.from
		u.free <- p
		return n, from, true
	default:
		return 0, netip.AddrPort{}, false
	}
}

// addrPort converts an address, to the zero AddrPort if it is not an IP one.
func addrPort(a net.Addr) netip.AddrPort {
	if u, ok := a.(*net.UDPAddr); ok {
		return u.AddrPort()
	}
	if a == nil {
		return netip.AddrPort{}
	}
	out, _ := netip.ParseAddrPort(a.String())
	return out
}
