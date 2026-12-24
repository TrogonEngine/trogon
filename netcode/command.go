package netcode

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"time"
)

const (
	// MaxCommand is the largest command of one tick, in bytes: 1 KiB and a
	// little more, so that 16 players of package online have 64 bytes each.
	// The largest command fits one packet with every acknowledgement and two
	// hashes, so every packet carries at least one new command, whatever its
	// size.
	MaxCommand = 1056

	// CommandWindow is how many ticks one side may be ahead of what the
	// other has received and taken: about two seconds at 60 ticks a second,
	// ten round trips at 100 ms of delay. A simulation that far ahead has to
	// wait anyway.
	CommandWindow = 128

	// CommandBuffer is the most memory the bytes of the commands under way
	// take in each direction. It holds a whole window of commands up to 512
	// bytes, and 62 ticks of the largest: a second at 60 ticks a second. The
	// buffer grows to it as the commands need.
	CommandBuffer = 64 << 10

	// minCommandBuffer is the first size of a command buffer.
	minCommandBuffer = 4 << 10
)

var (
	// ErrWindowFull means the peer has not acknowledged enough yet. Try
	// again after the next Poll.
	ErrWindowFull = errors.New("netcode: window full")
	// ErrChanged means a tick already sent was given different contents.
	ErrChanged = errors.New("netcode: contents of a sent tick changed")
	// ErrTickOrder means a tick that does not follow the one sent before it.
	ErrTickOrder = errors.New("netcode: tick out of order")
	// ErrTooLarge means a command over MaxCommand bytes.
	ErrTooLarge = errors.New("netcode: command too large")
)

// commandSlot holds the command of one tick. A slot is found by tick modulo
// CommandWindow and is valid only for the tick it names. Its bytes are in a
// commandStore.
type commandSlot struct {
	tick uint64
	at   time.Duration // sender: when it was last sent
	off  uint32
	size uint16
	set  bool  // the slot holds tick
	done bool  // sender: the peer has it
	sent uint8 // sender: how often, up to 255
}

func (s *commandSlot) holds(tick uint64) bool { return s.set && s.tick == tick }

// commandStore keeps the bytes of the commands of one direction in one
// buffer, in the order they came. When the end is reached it closes the gaps
// that commands no longer needed left, or moves to a buffer twice as large,
// up to CommandBuffer. Moving everything at most once for each half buffer
// that was used keeps that cheap.
type commandStore struct {
	buf   []byte
	used  int // from the start, gaps included
	order [CommandWindow]uint8
}

func (c *commandStore) bytes(s *commandSlot) []byte {
	end := int(s.off) + int(s.size)
	return c.buf[s.off:end:end]
}

// put stores the command of slot. Slots for ticks before floor are no longer
// needed, slot itself included. False means there is no room.
func (c *commandStore) put(slots *[CommandWindow]commandSlot, floor uint64, slot *commandSlot, tick uint64, data []byte) bool {
	slot.set = false
	if c.used+len(data) > len(c.buf) && !c.compact(slots, floor, len(data)) {
		return false
	}
	slot.tick, slot.set, slot.done, slot.sent = tick, true, false, 0
	slot.off, slot.size = uint32(c.used), uint16(len(data))
	c.used += copy(c.buf[c.used:], data)
	return true
}

// compact closes the gaps, in a larger buffer if the commands still needed
// take more than half. It reports whether need more bytes fit then.
func (c *commandStore) compact(slots *[CommandWindow]commandSlot, floor uint64, need int) bool {
	// From floor on, the slots mostly are in the order of their offsets.
	n, live := 0, need
	for k := range uint64(CommandWindow) {
		i := (floor + k) % CommandWindow
		s := &slots[i]
		if s.set && s.tick < floor {
			s.set = false
		}
		if s.set {
			c.order[n] = uint8(i)
			n++
			live += int(s.size)
		}
	}
	if live > CommandBuffer {
		return false
	}
	order := c.order[:n]
	for i := 1; i < len(order); i++ {
		for j := i; j > 0 && slots[order[j]].off < slots[order[j-1]].off; j-- {
			order[j], order[j-1] = order[j-1], order[j]
		}
	}
	dst := c.buf
	if 2*live > len(c.buf) && len(c.buf) < CommandBuffer {
		size := max(2*len(c.buf), minCommandBuffer)
		for size < 2*live {
			size *= 2
		}
		dst = make([]byte, min(size, CommandBuffer))
	}
	moved := len(dst) != len(c.buf)
	at := 0
	for _, i := range order {
		s := &slots[i]
		if moved || int(s.off) != at {
			copy(dst[at:], c.bytes(s))
		}
		s.off = uint32(at)
		at += int(s.size)
	}
	c.buf, c.used = dst, at
	return at+need <= len(c.buf)
}

// commandSender keeps the commands of one side until the peer has them, and
// after that until their slot is needed, so a change can be noticed.
type commandSender struct {
	slots   [CommandWindow]commandSlot
	store   commandStore
	started bool
	base    uint64 // first tick the peer may lack
	sent    uint64 // first tick that was never sent
	next    uint64 // first tick not queued yet
	cursor  uint64 // where the next round of repeats starts
}

func (s *commandSender) slot(tick uint64) *commandSlot { return &s.slots[tick%CommandWindow] }

func (s *commandSender) queue(tick uint64, data []byte) error {
	switch {
	case len(data) > MaxCommand:
		return ErrTooLarge
	case tick >= maxTick-CommandWindow:
		return ErrTickOrder
	case !s.started:
		s.started = true
		s.base, s.sent, s.next, s.cursor = tick, tick, tick, tick
	case tick < s.next:
		slot := s.slot(tick)
		if !slot.holds(tick) {
			return ErrTickOrder
		}
		if !bytes.Equal(s.store.bytes(slot), data) {
			return ErrChanged
		}
		return nil
	case tick > s.next:
		return ErrTickOrder
	}
	// The peer has every tick before base: their bytes may go.
	if s.next-s.base >= CommandWindow || !s.store.put(&s.slots, s.base, s.slot(tick), tick, data) {
		return ErrWindowFull
	}
	s.next++
	return nil
}

// first returns the room the commands section needs for the first command
// append would write, 0 if it writes none.
func (s *commandSender) first() int {
	tick, ok := s.sent, s.sent < s.next
	if cursor := s.cursor; !ok {
		if cursor < s.base || cursor >= s.sent {
			cursor = s.base
		}
		for range s.sent - s.base {
			if !s.slot(cursor).done {
				tick, ok = cursor, true
				break
			}
			if cursor++; cursor >= s.sent {
				cursor = s.base
			}
		}
	}
	if !ok {
		return 0
	}
	return sectionHead + commandHead + int(s.slot(tick).size)
}

// overdue moves the repeats to the oldest command the peer lacks that was
// sent only once before again, or last sent before since. False means there
// is none.
func (s *commandSender) overdue(again, since time.Duration) bool {
	for tick := s.base; tick < s.sent; tick++ {
		if slot := s.slot(tick); !slot.done && (slot.at < since || slot.sent == 1 && slot.at <= again) {
			s.cursor = tick
			return true
		}
	}
	return false
}

// append writes the commands section into the free bytes of a packet:
// commands never sent first, then repeats, starting where the last packet's
// repeats ended. It writes nothing when every command has arrived.
func (s *commandSender) append(b []byte, free int, now time.Duration) []byte {
	if s.base == s.next {
		return b
	}
	start := len(b)
	b = binary.BigEndian.AppendUint64(b, s.base)
	b = append(b, 0)
	free -= sectionHead
	count := 0
	put := func(tick uint64) bool {
		slot := s.slot(tick)
		if need := commandHead + int(slot.size); need > free {
			return false
		} else {
			free -= need
		}
		slot.at = now
		if slot.sent < math.MaxUint8 {
			slot.sent++
		}
		b = binary.BigEndian.AppendUint16(append(b, uint8(tick-s.base)), slot.size)
		b = append(b, s.store.bytes(slot)...)
		count++
		return true
	}
	repeats := s.sent
	for s.sent < s.next && put(s.sent) {
		s.sent++
	}
	if s.cursor < s.base || s.cursor >= repeats {
		s.cursor = s.base
	}
	for range repeats - s.base {
		if !s.slot(s.cursor).done && !put(s.cursor) {
			break
		}
		if s.cursor++; s.cursor >= repeats {
			s.cursor = s.base
		}
	}
	if count == 0 {
		return b[:start]
	}
	b[start+sectionHead-1] = uint8(count)
	return b
}

// acknowledge takes the peer's report: every tick before next has arrived,
// and bit i stands for tick next+1+i. False means the report names a tick
// that was never sent.
func (s *commandSender) acknowledge(next, have uint64) bool {
	if !s.started || next > s.sent {
		return false
	}
	if top := highestBit([]uint64{have}); top != 0 && next+top >= s.sent {
		return false
	}
	for i := uint64(0); have != 0; i, have = i+1, have>>1 {
		if tick := next + 1 + i; have&1 != 0 && tick >= s.base {
			s.slot(tick).done = true
		}
	}
	s.base = max(s.base, next)
	for s.base < s.sent && s.slot(s.base).done {
		s.base++
	}
	return true
}

// commandReceiver puts the peer's commands in order.
type commandReceiver struct {
	slots   [CommandWindow]commandSlot
	store   commandStore
	started bool
	read    uint64 // next tick to hand out
	next    uint64 // first tick that has not arrived
	end     uint64 // one past the newest tick that has
}

// accept takes a checked commands section. False means the peer claims to
// know of an acknowledgement that was never given.
func (r *commandReceiver) accept(base uint64, records []byte) bool {
	if !r.started {
		// Nothing was acknowledged yet, so base is the peer's first tick.
		r.started = true
		r.read, r.next, r.end = base, base, base
	}
	if base > r.next {
		return false
	}
	for len(records) > 0 {
		tick, size := base+uint64(records[0]), int(binary.BigEndian.Uint16(records[1:]))
		data := records[commandHead : commandHead+size]
		records = records[commandHead+size:]
		// A tick past the window or without room waits for the
		// application to take some: it stays unacknowledged and will be
		// repeated. Ticks before read were taken, and their bytes may go
		// in the next Poll, which is this one.
		slot := &r.slots[tick%CommandWindow]
		if tick < r.next || tick >= r.read+CommandWindow || slot.holds(tick) ||
			!r.store.put(&r.slots, r.read, slot, tick, data) {
			continue
		}
		r.end = max(r.end, tick+1)
	}
	for r.next < r.end && r.slots[r.next%CommandWindow].holds(r.next) {
		r.next++
	}
	return true
}

// report is what acknowledge expects at the other end.
func (r *commandReceiver) report() (next, have uint64) {
	for i := range uint64(64) {
		tick := r.next + 1 + i
		if tick >= r.end {
			break
		}
		if r.slots[tick%CommandWindow].holds(tick) {
			have |= 1 << i
		}
	}
	return r.next, have
}

func (r *commandReceiver) take() (tick uint64, data []byte, ok bool) {
	if r.read == r.next {
		return 0, nil, false
	}
	tick = r.read
	r.read++
	return tick, r.store.bytes(&r.slots[tick%CommandWindow]), true
}

func (r *commandReceiver) missing(dst []uint64) []uint64 {
	for tick := r.next; tick < r.end; tick++ {
		if !r.slots[tick%CommandWindow].holds(tick) {
			dst = append(dst, tick)
		}
	}
	return dst
}
