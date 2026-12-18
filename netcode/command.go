package netcode

import (
	"bytes"
	"encoding/binary"
	"errors"
)

const (
	// MaxCommand is the largest command of one tick, in bytes. Its length
	// fits one byte, and four of the largest fit one packet.
	MaxCommand = 255

	// CommandWindow is how many ticks one side may be ahead of what the
	// other has received and taken: about two seconds at 60 ticks a second,
	// ten round trips at 100 ms of delay. A simulation that far ahead has to
	// wait anyway.
	CommandWindow = 128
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
// CommandWindow and is valid only for the tick it names.
type commandSlot struct {
	tick uint64
	set  bool // the slot holds tick
	done bool // sender: the peer has it
	size uint8
	data [MaxCommand]byte
}

func (s *commandSlot) holds(tick uint64) bool { return s.set && s.tick == tick }
func (s *commandSlot) bytes() []byte          { return s.data[:s.size:s.size] }

func (s *commandSlot) put(tick uint64, data []byte) {
	s.tick, s.set, s.done = tick, true, false
	s.size = uint8(copy(s.data[:], data))
}

// commandSender keeps the commands of one side until the peer has them, and
// after that until their slot is needed, so a change can be noticed.
type commandSender struct {
	slots   [CommandWindow]commandSlot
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
		if !bytes.Equal(slot.bytes(), data) {
			return ErrChanged
		}
		return nil
	case tick > s.next:
		return ErrTickOrder
	}
	if s.next-s.base >= CommandWindow {
		return ErrWindowFull
	}
	s.slot(tick).put(tick, data)
	s.next++
	return nil
}

// append writes the commands section into the free bytes of a packet:
// commands never sent first, then repeats, starting where the last packet's
// repeats ended. It writes nothing when every command has arrived.
func (s *commandSender) append(b []byte, free int) []byte {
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
		b = append(b, uint8(tick-s.base), slot.size)
		b = append(b, slot.data[:slot.size]...)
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
		tick, size := base+uint64(records[0]), int(records[1])
		data := records[commandHead : commandHead+size]
		records = records[commandHead+size:]
		// A tick past the window waits for the application to take some:
		// it stays unacknowledged and will be repeated.
		slot := &r.slots[tick%CommandWindow]
		if tick < r.next || tick >= r.read+CommandWindow || slot.holds(tick) {
			continue
		}
		slot.put(tick, data)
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
	return tick, r.slots[tick%CommandWindow].bytes(), true
}

func (r *commandReceiver) missing(dst []uint64) []uint64 {
	for tick := r.next; tick < r.end; tick++ {
		if !r.slots[tick%CommandWindow].holds(tick) {
			dst = append(dst, tick)
		}
	}
	return dst
}
