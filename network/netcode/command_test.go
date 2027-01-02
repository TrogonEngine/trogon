package netcode

import (
	"bytes"
	"math/rand/v2"
	"testing"
	"time"
)

// TestCommandStore puts commands of random sizes in random order, as a
// receiver does, and checks that every one kept stays intact and that the
// buffer never grows past CommandBuffer.
func TestCommandStore(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	var slots [CommandWindow]commandSlot
	var c commandStore
	want := map[uint64][]byte{}
	floor := uint64(0)
	for round := range 20000 {
		// Ticks before floor may go; a few of the rest are not there yet.
		if rng.IntN(3) == 0 {
			floor += uint64(rng.IntN(4))
			for tick := range want {
				if tick < floor {
					delete(want, tick)
				}
			}
		}
		tick := floor + uint64(rng.IntN(CommandWindow))
		slot := &slots[tick%CommandWindow]
		if slot.holds(tick) {
			continue
		}
		size := rng.IntN(MaxCommand + 1)
		if rng.IntN(4) > 0 {
			size = rng.IntN(64)
		}
		data := make([]byte, size)
		for i := range data {
			data[i] = byte(rng.Uint32())
		}
		if c.put(&slots, floor, slot, tick, data) {
			for old := range want {
				if old%CommandWindow == tick%CommandWindow {
					delete(want, old)
				}
			}
			want[tick] = data
		}
		if len(c.buf) > CommandBuffer || c.used > len(c.buf) {
			t.Fatalf("round %d: %d bytes used of a buffer of %d", round, c.used, len(c.buf))
		}
		for tick, data := range want {
			slot := &slots[tick%CommandWindow]
			if !slot.holds(tick) || !bytes.Equal(c.bytes(slot), data) {
				t.Fatalf("round %d: tick %d changed", round, tick)
			}
		}
	}
	if len(c.buf) != CommandBuffer {
		t.Errorf("the buffer has %d bytes, not %d", len(c.buf), CommandBuffer)
	}
}

// TestCommandBufferFills checks the window of large commands: the sender's
// buffer limits it before CommandWindow does, and one side takes no more
// than CommandBuffer of the other's commands.
func TestCommandBufferFills(t *testing.T) {
	p := newPair(t, 1, Link{}, nil).connect()
	big := bytes.Repeat([]byte{7}, MaxCommand)
	tick := uint64(0)
	for range 400 {
		if p.a.SendCommand(tick, big) == nil {
			tick++
		}
		p.step(nil)
	}
	// A buffer here and one there.
	if per := uint64(CommandBuffer / MaxCommand); tick < 2*per-2 || tick > 2*per {
		t.Errorf("queued %d ticks of %d bytes, want about %d", tick, MaxCommand, 2*per)
	}
	if err := p.a.SendCommand(tick, big); err != ErrWindowFull {
		t.Errorf("SendCommand = %v, want ErrWindowFull", err)
	}
	if err := p.a.SendCommand(tick, nil); err != nil {
		t.Errorf("an empty command does not fit: %v", err)
	}
	tick++
	if len(p.a.commands.store.buf) > CommandBuffer || len(p.b.arrived.store.buf) > CommandBuffer {
		t.Error("over CommandBuffer")
	}
	got := uint64(0)
	for frames := 0; got < tick; frames++ {
		if frames > 100 {
			t.Fatalf("only %d of %d ticks", got, tick)
		}
		p.step(func() {
			for at, data, ok := p.b.RecvCommand(); ok; at, data, ok = p.b.RecvCommand() {
				if at != got || at+1 < tick && !bytes.Equal(data, big) {
					t.Fatalf("tick %d is wrong", at)
				}
				got++
			}
		})
	}
}

// TestLargeCommandsWithEverything sends the largest commands both ways every
// tick, beside hashes and the bulk channel, over bad links. Every packet has
// room for a new command, so none waits for the next Flush.
func TestLargeCommandsWithEverything(t *testing.T) {
	for name, link := range map[string]Link{
		"loss":    {Delay: 40 * time.Millisecond, Loss: 0.1},
		"reorder": {Delay: 30 * time.Millisecond, Jitter: 20 * time.Millisecond, Reorder: 0.2, ReorderDelay: 50 * time.Millisecond, Duplicate: 0.05, Loss: 0.03},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPair(t, 5, link, nil).connect()
			const ticks = 1500
			cmd := func(side byte, tick uint64) []byte {
				b := bytes.Repeat([]byte{side, byte(tick), byte(tick >> 8)}, MaxCommand/3+1)
				return b[:MaxCommand-int(tick%3)]
			}
			blob := make([]byte, 200_000)
			for i := range blob {
				blob[i] = byte(i * 7)
			}
			var sent, got [2]uint64
			var out, in [2]int
			buf := make([]byte, 8192)
			frames := 0
			for ; got != [2]uint64{ticks, ticks} || in != [2]int{len(blob), len(blob)}; frames++ {
				// Lost commands are repeated in time: the window never
				// stops the sender for long.
				if frames > ticks+60 {
					t.Fatalf("after %d frames: %v ticks, %v bulk bytes", frames, got, in)
				}
				p.step(func() {
					for i, q := range [2]*Peer{p.a, p.b} {
						if sent[i] < ticks && q.SendCommand(sent[i], cmd(byte(i), sent[i])) == nil {
							if err := q.SendHash(sent[i], sent[i]*3); err != nil {
								t.Fatalf("side %d, tick %d: %v", i, sent[i], err)
							}
							sent[i]++
						}
						out[i] += q.SendBulk(blob[out[i]:])
						for tick, data, ok := q.RecvCommand(); ok; tick, data, ok = q.RecvCommand() {
							if tick != got[i] || !bytes.Equal(data, cmd(byte(1-i), tick)) {
								t.Fatalf("side %d: tick %d is wrong", i, tick)
							}
							got[i]++
						}
						for n := q.RecvBulk(buf); n > 0; n = q.RecvBulk(buf) {
							if !bytes.Equal(buf[:n], blob[in[i]:in[i]+n]) {
								t.Fatalf("side %d: bulk byte %d is wrong", i, in[i])
							}
							in[i] += n
						}
					}
				})
				for i, q := range [2]*Peer{p.a, p.b} {
					if q.commands.sent != q.commands.next {
						t.Fatalf("frame %d, side %d: tick %d waits for a packet", frames, i, q.commands.sent)
					}
				}
			}
			for range 60 {
				p.step(nil)
			}
			for i, q := range [2]*Peer{p.a, p.b} {
				if q.hashes.acked != q.hashes.localEnd {
					t.Errorf("side %d: hashes acknowledged up to %d of %d", i, q.hashes.acked, q.hashes.localEnd)
				}
				if _, bad := q.Diverged(); bad {
					t.Errorf("side %d diverged", i)
				}
			}
		})
	}
}

// TestFirstCommand checks what sendCore reserves for: the next new command,
// else the repeat append starts with.
func TestFirstCommand(t *testing.T) {
	var s commandSender
	if s.first() != 0 {
		t.Error("room for nothing")
	}
	for tick, size := range []int{10, 300, MaxCommand, 0} {
		if err := s.queue(uint64(tick), make([]byte, size)); err != nil {
			t.Fatal(err)
		}
	}
	room := func(size int) int { return sectionHead + commandHead + size }
	for i, want := range []int{10, 300, MaxCommand, 0} {
		if got := s.first(); got != room(want) {
			t.Fatalf("new command %d: room %d, want %d", i, got, room(want))
		}
		s.sent++
	}
	s.slot(0).done = true
	s.cursor = 2
	for _, want := range []int{MaxCommand, 0, 300} {
		if got := s.first(); got != room(want) {
			t.Fatalf("repeat at %d: room %d, want %d", s.cursor, got, room(want))
		}
		b := s.append(nil, room(want), 0)
		if count := b[sectionHead-1]; count != 1 {
			t.Fatalf("%d commands in a section of room %d", count, room(want))
		}
	}
	for i := range 4 {
		s.slot(uint64(i)).done = true
	}
	if s.first() != 0 {
		t.Error("room for commands the peer has")
	}
}

// TestSentCount repeats one command more often than its slot can count: it
// must never look like one that was sent only once.
func TestSentCount(t *testing.T) {
	var s commandSender
	if err := s.queue(0, []byte{1}); err != nil {
		t.Fatal(err)
	}
	room := s.first()
	for i := range 600 {
		now := time.Duration(i)
		if len(s.append(nil, room, now)) != room {
			t.Fatalf("send %d: the command was not written", i+1)
		}
		// The times allow a second send now, and no later one.
		if got, want := s.overdue(now, 0), i == 0; got != want {
			t.Fatalf("after %d sends: overdue = %v, want %v", i+1, got, want)
		}
	}
}
