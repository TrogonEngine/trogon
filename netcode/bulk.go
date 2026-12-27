package netcode

import (
	"encoding/binary"
	"time"
)

const (
	// BulkWindow is how many chunks of the bulk channel may be under way,
	// and how many the receiver holds until the application reads them.
	BulkWindow = 512

	// bulkChunk is the most bulk data in one packet. With the headers it
	// makes a packet of 1158 bytes.
	bulkChunk = 1100

	// BulkBuffer is the memory of one direction of the bulk channel, about
	// 560 kB. It also caps the speed at BulkBuffer per round trip.
	BulkBuffer = BulkWindow * bulkChunk
)

type bulkSlot struct {
	size  uint16
	set   bool // receiver: the chunk has arrived. sender: the peer has it
	tries uint8
	at    time.Duration // sender: when it was last sent
	data  [bulkChunk]byte
}

// bulkSender is the sending half of a byte stream cut into chunks. The ring
// exists from the first write on.
type bulkSender struct {
	slots  *[BulkWindow]bulkSlot
	base   uint64 // first chunk the peer may lack
	sent   uint64 // first chunk that was never sent; it can still grow
	end    uint64 // first chunk without data
	limit  uint64 // first chunk the peer has no room for
	queued int    // bytes not acknowledged
	acked  int64  // bytes acknowledged, in all
}

func (s *bulkSender) slot(seq uint64) *bulkSlot { return &s.slots[seq%BulkWindow] }

// write copies as much of b as fits and returns how much that was.
func (s *bulkSender) write(b []byte) int {
	if len(b) == 0 {
		return 0
	}
	if s.slots == nil {
		s.slots = new([BulkWindow]bulkSlot)
		s.limit = BulkWindow
	}
	total := 0
	if s.end > s.sent {
		last := s.slot(s.end - 1)
		n := copy(last.data[last.size:], b)
		last.size += uint16(n)
		total = n
	}
	for total < len(b) && s.end-s.base < BulkWindow {
		slot := s.slot(s.end)
		slot.set, slot.tries = false, 0
		n := copy(slot.data[:], b[total:])
		slot.size = uint16(n)
		s.end++
		total += n
	}
	s.queued += total
	return total
}

// due returns the next chunk to send at or after seq: one whose
// acknowledgement is overdue, or else the next new one.
func (s *bulkSender) due(seq uint64, now, timeout time.Duration) (uint64, bool) {
	for seq = max(seq, s.base); seq < s.sent; seq++ {
		slot := s.slot(seq)
		if !slot.set && now-slot.at >= timeout<<min(slot.tries-1, 2) {
			return seq, true
		}
	}
	return s.sent, s.sent < s.end && s.sent < s.limit
}

// append writes the bulk section with chunk seq, which due returned.
func (s *bulkSender) append(b []byte, seq uint64, now time.Duration) []byte {
	slot := s.slot(seq)
	slot.at = now
	if slot.tries < 255 {
		slot.tries++
	}
	s.sent = max(s.sent, seq+1)
	b = binary.BigEndian.AppendUint64(b, seq)
	b = binary.BigEndian.AppendUint16(b, slot.size)
	return append(b, slot.data[:slot.size]...)
}

// acknowledge takes the peer's report: every chunk before next has arrived,
// bit i stands for chunk next+1+i, and there is room for credit chunks from
// next on. False means it names a chunk that was never sent.
func (s *bulkSender) acknowledge(next uint64, credit uint16, have *[BulkWindow / 64]uint64) bool {
	if next > s.sent {
		return false
	}
	top := highestBit(have[:])
	if top != 0 && next+top >= s.sent {
		return false
	}
	if s.slots == nil {
		return true // nothing sent: next and have are zero
	}
	s.limit = max(s.limit, next+uint64(credit))
	for seq := s.base; seq < s.sent; seq++ {
		slot := s.slot(seq)
		i := seq - next - 1
		if !slot.set && (seq < next || seq > next && i < top && have[i/64]&(1<<(i%64)) != 0) {
			slot.set = true
			s.queued -= int(slot.size)
			s.acked += int64(slot.size)
		}
	}
	for s.base < s.sent && s.slot(s.base).set {
		s.base++
	}
	return true
}

// bulkReceiver is the receiving half. The ring exists from the first chunk
// on.
type bulkReceiver struct {
	slots *[BulkWindow]bulkSlot
	read  uint64 // chunk being read
	skip  int    // bytes of it already read
	next  uint64 // first chunk that has not arrived
	end   uint64 // one past the newest that has
}

// accept takes a checked bulk section. False means the peer ignored the
// limit it was given.
func (r *bulkReceiver) accept(seq uint64, data []byte) bool {
	if seq >= r.read+BulkWindow {
		return false
	}
	if r.slots == nil {
		r.slots = new([BulkWindow]bulkSlot)
	}
	slot := &r.slots[seq%BulkWindow]
	if seq < r.next || slot.set {
		return true
	}
	slot.set = true
	slot.size = uint16(copy(slot.data[:], data))
	r.end = max(r.end, seq+1)
	for r.next < r.end && r.slots[r.next%BulkWindow].set {
		r.next++
	}
	return true
}

func (r *bulkReceiver) append(b []byte, room bool) (out []byte, bits bool) {
	b = binary.BigEndian.AppendUint64(b, r.next)
	b = binary.BigEndian.AppendUint16(b, uint16(r.read+BulkWindow-r.next))
	if r.end <= r.next || !room {
		return b, false
	}
	var have [BulkWindow / 64]uint64
	for seq := r.next + 1; seq < r.end; seq++ {
		if r.slots[seq%BulkWindow].set {
			i := seq - r.next - 1
			have[i/64] |= 1 << (i % 64)
		}
	}
	for _, w := range have {
		b = binary.BigEndian.AppendUint64(b, w)
	}
	return b, true
}

// copyTo moves bytes that arrived in order into b.
func (r *bulkReceiver) copyTo(b []byte) int {
	total := 0
	for total < len(b) && r.read < r.next {
		slot := &r.slots[r.read%BulkWindow]
		n := copy(b[total:], slot.data[r.skip:slot.size])
		total += n
		if r.skip += n; r.skip == int(slot.size) {
			slot.set = false
			r.read++
			r.skip = 0
		}
	}
	return total
}

// Bulk speed, in bytes a second.
const (
	defaultBulkRate = 2 << 20
	minBulkRate     = 64 << 10
	firstBulkRate   = 256 << 10
)

const (
	// bulkQueueDelay is how much longer than the best round trip even the
	// fastest of the latest packets may take before the bulk channel slows
	// down: a longer queue would delay the commands too.
	bulkQueueDelay = 50 * time.Millisecond
	// bulkBurst is how much of the rate one Flush may make up for.
	bulkBurst = 50 * time.Millisecond
	// bulkMaxLoss is the loss above which the channel slows down: more than
	// bad links have by themselves, less than the commands get over.
	bulkMaxLoss = 0.4
)

// pacer is the token bucket of the bulk channel. Its rate follows the queue
// the channel builds up, seen in the round trip time. Single losses say
// nothing about load on a bad link.
type pacer struct {
	rate, max int64
	tokens    int64
	part      int64 // of a token, in billionths
	last      time.Duration
	adjusted  time.Duration
	paid      time.Duration // the time since then that earned tokens
	acked     int64         // bulkSender.acked when adjusted
	ceiling   int64         // what the link carried when a queue built up, 0 for unknown
}

func newPacer(limit int) pacer {
	return pacer{rate: min(firstBulkRate, int64(limit)), max: int64(limit)}
}

func (p *pacer) refill(now time.Duration, acked int64, m *linkMeter) {
	frame := now - p.last
	p.last = now
	dt := min(frame, bulkBurst)
	p.paid += dt
	if now-p.adjusted >= max(m.best(), bulkQueueDelay) {
		// A program with long frames sends less than the rate. What arrives is
		// compared with what it was allowed to send, or the rate never rises.
		arrived := (acked - p.acked) * int64(time.Second) / int64(p.paid)
		p.adjusted, p.acked, p.paid = now, acked, 0
		queue := m.takeRecent() - m.best()
		if frame > bulkBurst {
			queue -= frame // an answer may have waited that long for Poll
		}
		switch {
		case queue > bulkQueueDelay:
			// While there is a queue, what arrives is what the link can
			// carry. Stay below that until the queue is gone.
			p.rate, p.ceiling = min(p.rate, arrived*3/4), arrived
		case m.loss > bulkMaxLoss:
			p.rate = p.rate * 3 / 4
		case queue > bulkQueueDelay/2 || p.rate > arrived*3/2:
			// Near the limit, or the application sends less than it may.
		case p.ceiling > 0 && p.rate*5/4 > p.ceiling:
			p.rate += p.rate / 32
		default:
			p.rate = p.rate * 5 / 4
		}
		p.rate = min(max(p.rate, minBulkRate), p.max)
	}
	burst := max(p.rate*int64(bulkBurst)/int64(time.Second), 2*MTU)
	earned := p.rate*int64(dt) + p.part
	p.part = earned % int64(time.Second)
	p.tokens = min(p.tokens+earned/int64(time.Second), burst)
}
