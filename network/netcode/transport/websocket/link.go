//go:build !js

package websocket

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"math/rand/v2"
	"net"
	"sync"
	"time"

	"github.com/trogonengine/trogon/network/netcode"
)

const (
	// idle ends a connection that carried nothing for so long. A session
	// sends far more often and times out sooner.
	idle = 30 * time.Second
	// joinLimit is how long a connection may take to get a session.
	joinLimit  = 10 * time.Second
	writeLimit = 5 * time.Second

	opContinue = 0
	opBinary   = 2
	opClose    = 8
	opPing     = 9
	opPong     = 10
)

var errProtocol = errors.New("websocket: the other side breaks the protocol")

// acceptKey is the answer that proves that a server speaks WebSocket. SHA-1
// protects nothing here; RFC 6455 asks for it.
func acceptKey(key string) string {
	sum := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	return base64.StdEncoding.EncodeToString(sum[:])
}

// link is an open connection. One goroutine runs read, another write.
type link struct {
	conn   net.Conn
	r      *bufio.Reader
	client bool // a client masks what it sends

	mu      sync.Mutex
	out     []byte
	closing bool
	wake    chan struct{}
	joined  bool      // it has had a session
	ends    time.Time // without a session; zero for a client
}

func newLink(conn net.Conn, r *bufio.Reader, client bool) *link {
	return &link{conn: conn, r: r, client: client, wake: make(chan struct{}, 1)}
}

func (l *link) send(op byte, b []byte) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closing {
		return ErrClosed
	}
	if len(l.out)+len(b) > maxWaiting {
		return ErrWaiting
	}
	l.out = appendFrame(l.out, op, b, l.client)
	l.signal()
	return nil
}

// keep notes that the connection has a session.
func (l *link) keep(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ends = now.Add(idle)
	if !l.joined { // read waits already, only for as long as without one
		l.joined = true
		_ = l.conn.SetReadDeadline(l.ends)
	}
}

// idles reports whether the connection has no session.
func (l *link) idles(now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return !l.joined || !now.Add(idle-joinLimit).Before(l.ends)
}

// expect ends the connection if nothing more comes for a while.
func (l *link) expect(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	t := now.Add(idle)
	if !l.ends.IsZero() && l.ends.Before(t) {
		t = l.ends
	}
	_ = l.conn.SetReadDeadline(t)
}

func (l *link) signal() {
	select {
	case l.wake <- struct{}{}:
	default: // one is waiting already
	}
}

// finish lets write send what waits and then close the connection.
func (l *link) finish() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closing = true
	l.signal()
}

func (l *link) write() {
	defer l.conn.Close()
	var b []byte
	for range l.wake {
		l.mu.Lock()
		b, l.out = l.out, b[:0]
		closing := l.closing
		l.mu.Unlock()
		if closing {
			b = appendFrame(b, opClose, []byte{1000 >> 8, 1000 & 0xff}, l.client)
		}
		_ = l.conn.SetWriteDeadline(time.Now().Add(writeLimit))
		if _, err := l.conn.Write(b); err != nil || closing {
			break
		}
	}
	l.mu.Lock()
	l.closing = true
	l.mu.Unlock()
}

// read passes on each message until the connection ends. got must not keep
// the bytes.
func (l *link) read(got func([]byte)) error {
	message := make([]byte, 0, netcode.MaxDatagram)
	started := false
	var control [125]byte
	for {
		l.expect(time.Now())
		var h [8]byte
		if _, err := io.ReadFull(l.r, h[:2]); err != nil {
			return err
		}
		op, final, masked, size := h[0]&15, h[0]&0x80 != 0, h[1]&0x80 != 0, uint64(h[1]&0x7f)
		if h[0]&0x70 != 0 || masked == l.client {
			return errProtocol
		}
		if op >= opClose && (!final || size > 125) {
			return errProtocol
		}
		switch size {
		case 126:
			if _, err := io.ReadFull(l.r, h[:2]); err != nil {
				return err
			}
			size = uint64(binary.BigEndian.Uint16(h[:]))
		case 127:
			return errProtocol // far more than a datagram
		}
		var mask [4]byte
		if masked {
			if _, err := io.ReadFull(l.r, mask[:]); err != nil {
				return err
			}
		}
		var b []byte
		switch op {
		case opBinary, opContinue:
			if started != (op == opContinue) || uint64(len(message))+size > netcode.MaxDatagram {
				return errProtocol
			}
			at := len(message)
			message = message[:at+int(size)]
			b = message[at:]
		case opClose, opPing, opPong:
			b = control[:size]
		default:
			return errProtocol // text among them
		}
		if _, err := io.ReadFull(l.r, b); err != nil {
			return err
		}
		if masked {
			for i := range b {
				b[i] ^= mask[i&3]
			}
		}
		switch op {
		case opClose:
			return io.EOF
		case opPing:
			_ = l.send(opPong, b)
		case opBinary, opContinue:
			if started = !final; final {
				got(message)
				message = message[:0]
			}
		}
	}
}

func appendFrame(dst []byte, op byte, b []byte, mask bool) []byte {
	bit := byte(0)
	if mask {
		bit = 0x80
	}
	dst = append(dst, 0x80|op)
	if len(b) < 126 {
		dst = append(dst, bit|byte(len(b)))
	} else {
		dst = append(dst, bit|126, byte(len(b)>>8), byte(len(b)))
	}
	if !mask {
		return append(dst, b...)
	}
	// The mask keeps proxies from taking the bytes for HTTP. It is no secret.
	var key [4]byte
	binary.LittleEndian.PutUint32(key[:], rand.Uint32())
	dst = append(dst, key[:]...)
	for i, v := range b {
		dst = append(dst, v^key[i&3])
	}
	return dst
}
