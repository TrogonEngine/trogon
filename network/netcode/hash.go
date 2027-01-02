package netcode

import "encoding/binary"

// HashWindow is how many state hashes one side may be ahead of what the
// other has received, and how many wait for their counterpart.
const HashWindow = 128

type hashPair struct{ tick, hash uint64 }

// hashExchange sends this side's hashes in order and compares the peer's
// with them. Positions count hashes since the start, not ticks. Each ring
// holds the positions [end-HashWindow, end).
type hashExchange struct {
	local    [HashWindow]hashPair
	localEnd uint64
	acked    uint64 // the peer has every position before it
	sent     uint64 // positions before it were sent at least once
	localCmp uint64 // next local position to compare

	remote    [HashWindow]hashPair
	remoteEnd uint64
	remoteCmp uint64

	short bool // the last packet had no room for all it could carry

	unmatched uint64
	diverged  bool
	first     Divergence
}

func (x *hashExchange) queue(tick, hash uint64) error {
	if x.localEnd > 0 && tick <= x.local[(x.localEnd-1)%HashWindow].tick {
		for i := uint64(1); i <= min(x.localEnd, HashWindow); i++ {
			if p := x.local[(x.localEnd-i)%HashWindow]; p.tick == tick {
				if p.hash != hash {
					return ErrChanged
				}
				return nil
			}
		}
		return ErrTickOrder
	}
	if x.localEnd-x.acked >= HashWindow {
		return ErrWindowFull
	}
	if x.localEnd-x.localCmp >= HashWindow {
		x.localCmp++ // about to be overwritten
		x.unmatched++
	}
	x.local[x.localEnd%HashWindow] = hashPair{tick, hash}
	x.localEnd++
	x.compare()
	return nil
}

// append writes the hashes section, oldest unacknowledged first.
func (x *hashExchange) append(b []byte, free int) []byte {
	count := min(x.localEnd-x.acked, maxHashBatch)
	free = max(0, (free-sectionHead)/hashSize)
	if x.short = uint64(free) < count; free == 0 || count == 0 {
		return b
	}
	count = min(count, uint64(free))
	b = binary.BigEndian.AppendUint64(b, x.acked)
	b = append(b, uint8(count))
	for i := range count {
		p := x.local[(x.acked+i)%HashWindow]
		b = binary.BigEndian.AppendUint64(b, p.tick)
		b = binary.BigEndian.AppendUint64(b, p.hash)
	}
	x.sent = max(x.sent, x.acked+count)
	return b
}

// acknowledge returns false when the peer claims a hash that was not sent.
func (x *hashExchange) acknowledge(next uint64) bool {
	if next > x.sent {
		return false
	}
	x.acked = max(x.acked, next)
	return true
}

// accept takes a checked hashes section. False means it starts past what was
// acknowledged, or its ticks do not increase.
func (x *hashExchange) accept(first uint64, records []byte) bool {
	if first > x.remoteEnd {
		return false
	}
	for ; len(records) > 0; records, first = records[hashSize:], first+1 {
		if first < x.remoteEnd {
			continue
		}
		p := hashPair{binary.BigEndian.Uint64(records), binary.BigEndian.Uint64(records[8:])}
		if first > 0 && p.tick <= x.remote[(first-1)%HashWindow].tick {
			return false
		}
		if x.remoteEnd-x.remoteCmp >= HashWindow {
			x.remoteCmp++
			x.unmatched++
		}
		x.remote[first%HashWindow] = p
		x.remoteEnd++
	}
	x.compare()
	return true
}

// compare walks both rings in tick order. Both sides arrive complete and in
// order, so the first difference it meets is the first there is.
func (x *hashExchange) compare() {
	for x.localCmp < x.localEnd && x.remoteCmp < x.remoteEnd {
		l, r := x.local[x.localCmp%HashWindow], x.remote[x.remoteCmp%HashWindow]
		switch {
		case l.tick < r.tick:
			x.localCmp++
			x.unmatched++
		case l.tick > r.tick:
			x.remoteCmp++
			x.unmatched++
		default:
			x.localCmp++
			x.remoteCmp++
			if l.hash != r.hash && !x.diverged {
				x.diverged = true
				x.first = Divergence{Tick: l.tick, Local: l.hash, Remote: r.hash}
			}
		}
	}
}
