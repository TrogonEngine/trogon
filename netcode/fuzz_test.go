package netcode

import (
	"bytes"
	"encoding/binary"
	"net/netip"
	"testing"
	"time"
)

// encode is the inverse of decode, section by section.
func (p *payload) encode() []byte {
	u64 := binary.BigEndian.AppendUint64
	b := u64(u64([]byte{p.flags}, p.newest), p.received)
	b = binary.BigEndian.AppendUint16(b, p.delay)
	if p.flags&flagCommandAck != 0 {
		b = u64(u64(b, p.commandNext), p.commandBits)
	}
	if p.flags&flagHashAck != 0 {
		b = u64(b, p.hashNext)
	}
	if p.flags&flagBulkAck != 0 {
		b = binary.BigEndian.AppendUint16(u64(b, p.bulkNext), p.bulkCredit)
	}
	if p.flags&flagBulkBits != 0 {
		for _, w := range p.bulkBits {
			b = u64(b, w)
		}
	}
	if p.flags&flagCommands != 0 {
		count := 0
		for r := p.commands; len(r) > 0; r = r[commandHead+int(binary.BigEndian.Uint16(r[1:])):] {
			count++
		}
		b = append(append(u64(b, p.commandBase), byte(count)), p.commands...)
	}
	if p.flags&flagHashes != 0 {
		b = append(append(u64(b, p.hashFirst), byte(len(p.hashes)/hashSize)), p.hashes...)
	}
	if p.flags&flagBulk != 0 {
		b = binary.BigEndian.AppendUint16(u64(b, p.bulkSeq), uint16(len(p.bulk)))
		b = append(b, p.bulk...)
	}
	return b
}

// payloads returns plaintexts a running session sends.
func payloads(t testing.TB) [][]byte {
	p := newPair(t, 1, Link{Delay: 30 * time.Millisecond, Loss: 0.2}, nil).connect()
	var out [][]byte
	p.ta.sent = func(_ netip.AddrPort, b []byte) {
		out = append(out, bytes.Clone(p.ea.draft[:len(b)-headerSize-tagSize]))
	}
	for tick := range uint64(40) {
		p.step(func() {
			for _, q := range []*Peer{p.a, p.b} {
				cmd := command(0, tick)
				if tick%4 == 0 {
					cmd = bytes.Repeat(cmd[:min(len(cmd), 1)], MaxCommand-int(tick))
				}
				q.SendCommand(tick, cmd)
				q.SendHash(tick, tick)
				q.SendBulk(make([]byte, 900))
			}
		})
	}
	return out
}

func FuzzPayload(f *testing.F) {
	seeds := payloads(f)
	for _, b := range seeds[len(seeds)-12:] {
		f.Add(b)
	}
	f.Add([]byte{})
	f.Add(bytes.Repeat([]byte{0xff}, maxPayload))
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) > maxPayload {
			b = b[:maxPayload]
		}
		var p payload
		if p.decode(b) != nil {
			return
		}
		if !bytes.Equal(p.encode(), b) {
			t.Fatalf("decode dropped or changed something of %x", b)
		}
		if len(p.bulk) > bulkChunk || len(p.hashes) > maxHashBatch*hashSize {
			t.Fatal("over a limit")
		}
		// A hostile peer may send it: neither side of a session may panic.
		q := newPair(t, 1, Link{}, nil).connect()
		q.b.SendCommand(0, nil)
		q.b.SendBulk([]byte("x"))
		for range 3 {
			q.a.seal(append(q.a.end.draft[:0], b...))
			q.step(nil)
			q.b.RecvCommand()
			q.b.RecvBulk(make([]byte, 100))
		}
		q.b.Missing(nil)
	})
}

// FuzzHandshake feeds both sides of a handshake datagrams made from the real
// ones, and raw ones. No datagram but the real ones may bring up a session.
func FuzzHandshake(f *testing.F) {
	f.Add(uint8(0), uint16(3), uint8(1), []byte{})
	f.Add(uint8(1), uint16(40), uint8(0x80), []byte{})
	f.Add(uint8(2), uint16(70), uint8(7), []byte{kindHello, wireVersion})
	f.Add(uint8(3), uint16(9), uint8(7), []byte{kindResponse, 0, 0})
	f.Add(uint8(1), uint16(29), uint8(0x80), []byte{}) // a changed cookie, which the dialer cannot notice
	hello := make([]byte, helloSize)
	hello[0], hello[1] = kindHello, wireVersion
	f.Add(uint8(0), uint16(0), uint8(0), hello)
	f.Fuzz(func(t *testing.T, step uint8, at uint16, xor uint8, raw []byte) {
		p := newPair(t, 1, Link{}, nil)
		if _, err := p.ea.Dial(0, addrB, p.eb.public); err != nil {
			t.Fatal(err)
		}
		var last []byte
		record := func(_ netip.AddrPort, b []byte) { last = bytes.Clone(b) }
		p.ta.sent, p.tb.sent = record, record
		var now time.Duration
		// hello, challenge, initiation, response, each one in turn.
		p.ea.Flush(now)
		for i := range 4 {
			to, from := p.eb, addrA
			if i%2 == 1 {
				to, from = p.ea, addrB
			}
			sessions := func() int {
				n := 0
				for _, q := range to.peers {
					if q.state == stateLive || q.state == statePending {
						n++
					}
				}
				return n
			}
			before := sessions()
			genuine := last
			if step%4 == uint8(i) {
				changed := bytes.Clone(genuine)
				changed[int(at)%len(changed)] ^= xor
				inject(to, from, changed)
				if xor != 0 && sessions() != before {
					t.Fatal("a changed message was accepted")
				}
				before = sessions()
			}
			inject(to, from, raw)
			if len(raw) > 0 && sessions() != before && !bytes.Equal(raw, genuine) {
				t.Fatal("a made-up message was accepted")
			}
			last = genuine
			to.Poll(now)
		}
		// A false cookie costs the dialer its patience, then it starts over.
		for p.now < 2*initPatience && !p.ea.peers[0].Connected() {
			p.step(nil)
		}
		if !p.ea.peers[0].Connected() {
			t.Fatal("the attack stopped the handshake")
		}
	})
}

// FuzzSession runs a session while mutated copies of its own datagrams come
// in. Each mutation is four bytes: which datagram, where, what, how. The
// session must go on as if nothing had happened.
func FuzzSession(f *testing.F) {
	f.Add([]byte{1, 0, 1, 0, 2, 5, 0xff, 1, 3, 50, 0, 2, 9, 9, 9, 3})
	f.Add(bytes.Repeat([]byte{7, 13, 1, 0}, 60))
	f.Add(bytes.Repeat([]byte{0, 0, 0, 1, 5, 200, 4, 2}, 40))
	f.Fuzz(func(t *testing.T, script []byte) {
		if len(script) > 1200 {
			script = script[:1200]
		}
		p := newPair(t, 1, Link{Delay: 20 * time.Millisecond}, nil).connect()
		var recent [2][][]byte
		record := func(side int) func(netip.AddrPort, []byte) {
			return func(_ netip.AddrPort, b []byte) {
				if len(recent[side]) == 64 {
					recent[side] = recent[side][1:]
				}
				recent[side] = append(recent[side], bytes.Clone(b))
			}
		}
		p.ta.sent, p.tb.sent = record(0), record(1)
		var got [2]uint64
		var bulk []byte
		buf := make([]byte, 4096)
		const ticks = 40
		for tick := uint64(0); tick < ticks+20; tick++ {
			p.step(func() {
				for i, q := range []*Peer{p.a, p.b} {
					if tick < ticks {
						if err := q.SendCommand(tick, command(byte(i), tick)); err != nil {
							t.Fatal(err)
						}
						q.SendHash(tick, tick)
						if i == 0 {
							q.SendBulk(bytes.Repeat([]byte{byte(tick)}, 300))
						}
					}
					for at, data, ok := q.RecvCommand(); ok; at, data, ok = q.RecvCommand() {
						if at != got[i] || !bytes.Equal(data, command(byte(1-i), at)) {
							t.Fatalf("side %d: tick %d is wrong", i, at)
						}
						got[i]++
					}
				}
				bulk = append(bulk, buf[:p.b.RecvBulk(buf)]...)
			})
			for n := 0; n < 8 && len(script) >= 4; n++ {
				which, at, what, how := script[0], script[1], script[2], script[3]
				script = script[4:]
				side := int(which & 1)
				if len(recent[side]) == 0 {
					continue
				}
				b := bytes.Clone(recent[side][int(which>>1)%len(recent[side])])
				i := int(at) * len(b) / 256
				switch how % 5 {
				case 0: // flip
					b[i] ^= what
				case 1: // cut
					b = b[:i]
				case 2: // set the kind as well
					b[0], b[i] = what%8, what
				case 3: // claim another counter
					binary.BigEndian.PutUint64(b[5:], uint64(what)<<(at%64))
				case 4: // grow
					b = append(b, bytes.Repeat([]byte{what}, int(at))...)
				}
				to, from := p.eb, addrA
				if side == 1 {
					to, from = p.ea, addrB
				}
				inject(to, from, b)
			}
		}
		if got != [2]uint64{ticks, ticks} || len(bulk) != 300*ticks {
			t.Fatalf("received %v ticks and %d bytes", got, len(bulk))
		}
		if !p.a.Connected() || !p.b.Connected() || len(p.ea.peers) != 1 || len(p.eb.peers) != 1 {
			t.Fatal("the sessions changed")
		}
		if _, bad := p.a.Diverged(); bad {
			t.Fatal("diverged")
		}
	})
}
