package netcode

import (
	"encoding/binary"
	"errors"
	"math/bits"
)

// MTU is the largest datagram the package sends or accepts, in bytes of UDP
// payload. IPv6 promises 1280 bytes on every path; 1200 leaves room for the
// IP and UDP headers and a tunnel. QUIC uses the same number.
const MTU = 1200

// MaxDatagram is the largest datagram UDP and a Network carry: 1280 bytes of
// IPv6 less its header and UDP's. Above MTU is room for a relay's header; an
// Endpoint sends and takes no more than MTU.
const MaxDatagram = 1232

// The first byte of every datagram. All integers are big-endian.
//
//	hello       kind version nonce[8] zeros            64 bytes
//	challenge   kind nonce[8] stamp[8] mac[16]         33 bytes
//	initiation  kind nonce[8] stamp[8] mac[16] noise  133 bytes
//	response    kind index[4] noise                    57 bytes
//	data        kind index[4] counter[8] sealed[...]
//	state       kind index[4] counter[8] sealed[...]
//	voice       kind index[4] counter[8] sealed[...]
const (
	kindHello = iota + 1
	kindChallenge
	kindInitiation
	kindResponse
	kindData
	kindState // sealed is the caller's bytes and nothing else
	kindVoice // likewise
)

// IsGreeting reports whether an endpoint sends this datagram to anyone, also to
// those it has not authorized. A transport can tell by it who has no session:
// whoever gets anything else has shown an identity that may connect.
func IsGreeting(b []byte) bool {
	return len(b) > 0 && b[0] >= kindHello && b[0] <= kindInitiation
}

const (
	wireVersion = 1

	cookieSize     = 8 + 8 + 16 // nonce, stamp, mac
	helloSize      = 64         // more than challengeSize: no amplification
	challengeSize  = 1 + cookieSize
	initiationSize = 1 + cookieSize + initiationNoiseSize
	responseSize   = 1 + 4 + responseNoiseSize
	headerSize     = 1 + 4 + 8
	minDataSize    = headerSize + minPayload + tagSize
	minStateSize   = headerSize + 1 + tagSize
	maxPayload     = MTU - headerSize - tagSize
)

// Sections of a data packet's payload, in wire order. The packet
// acknowledgement is always there.
const (
	flagClose      = 1 << iota // the sender has left
	flagCommandAck             // next[8] bits[8]
	flagHashAck                // next[8]
	flagBulkAck                // next[8] credit[2]
	flagBulkBits               // bits[64], with flagBulkAck only
	flagCommands               // base[8] count[1] {offset[1] size[2] bytes}
	flagHashes                 // first[8] count[1] {tick[8] hash[8]}
	flagBulk                   // seq[8] size[2] bytes
)

const (
	minPayload   = 1 + 8 + 8 + 2 // flags, newest, received, delay
	sectionHead  = 9
	commandHead  = 3
	hashSize     = 16
	bulkHead     = 10
	bulkAckSize  = 10
	maxHashBatch = 24

	// The acknowledgements of a packet, all of them, and the bits of the
	// bulk channel, which give way to a command.
	ackSize      = minPayload + 16 + 8 + bulkAckSize
	bulkBitsSize = BulkWindow / 8

	// minHashRoom is the least room for hashes in a packet with commands:
	// two, twice as many as a peer makes in a tick.
	minHashRoom = sectionHead + 2*hashSize

	// delayUnit is the step of the acknowledgement delay on the wire, in
	// nanoseconds. 16 bits of it reach past two seconds.
	delayUnit = 32_000
)

// Every packet has room for one command of any size.
const _ = uint(maxPayload - ackSize - sectionHead - commandHead - MaxCommand - minHashRoom)

var errMalformed = errors.New("netcode: malformed payload")

// maxTick keeps tick arithmetic far from overflow.
const maxTick = 1 << 63

// payload is a decoded data packet. Its slices point into the packet.
type payload struct {
	flags    uint8
	newest   uint64 // newest packet counter the sender has received; 0 for none
	received uint64 // how many packets it has received
	delay    uint16 // how long it held newest, in delayUnit

	commandNext, commandBits uint64
	hashNext                 uint64
	bulkNext                 uint64
	bulkCredit               uint16
	bulkBits                 [BulkWindow / 64]uint64

	commandBase uint64
	commands    []byte // whole {offset size bytes} records, already checked
	hashFirst   uint64
	hashes      []byte // whole {tick hash} records
	bulkSeq     uint64
	bulk        []byte
}

// reader takes fields off the front of a packet. After the first field that
// is not there it returns zeros and bad stays set.
type reader struct {
	b   []byte
	bad bool
}

func (r *reader) take(n int) []byte {
	if n > len(r.b) {
		r.bad = true
		r.b = nil
		return nil
	}
	out := r.b[:n:n]
	r.b = r.b[n:]
	return out
}

func (r *reader) u8() uint8 {
	if b := r.take(1); b != nil {
		return b[0]
	}
	return 0
}

func (r *reader) u16() uint16 {
	if b := r.take(2); b != nil {
		return binary.BigEndian.Uint16(b)
	}
	return 0
}

func (r *reader) u64() uint64 {
	if b := r.take(8); b != nil {
		return binary.BigEndian.Uint64(b)
	}
	return 0
}

// decode reads a payload. It allocates nothing and accepts only what an
// encoder writes: every length and count within its limit, no byte left
// over.
func (p *payload) decode(b []byte) error {
	*p = payload{}
	r := reader{b: b}
	p.flags = r.u8()
	p.newest, p.received, p.delay = r.u64(), r.u64(), r.u16()
	if p.newest > maxCounter || p.received > p.newest {
		return errMalformed
	}
	if p.flags&flagCommandAck != 0 {
		p.commandNext, p.commandBits = r.u64(), r.u64()
		if p.commandNext > maxTick {
			return errMalformed
		}
	}
	if p.flags&flagHashAck != 0 {
		p.hashNext = r.u64()
	}
	if p.flags&flagBulkAck != 0 {
		p.bulkNext, p.bulkCredit = r.u64(), r.u16()
		if p.bulkNext > maxCounter || p.bulkCredit > BulkWindow {
			return errMalformed
		}
	}
	if p.flags&flagBulkBits != 0 {
		if p.flags&flagBulkAck == 0 {
			return errMalformed
		}
		for i := range p.bulkBits {
			p.bulkBits[i] = r.u64()
		}
	}
	if p.flags&flagCommands != 0 {
		p.commandBase = r.u64()
		count := int(r.u8())
		if p.commandBase > maxTick || count == 0 || count > CommandWindow {
			return errMalformed
		}
		rest := r.b
		for range count {
			offset, size := r.u8(), r.u16()
			r.take(int(size))
			if offset >= CommandWindow || size > MaxCommand {
				return errMalformed
			}
		}
		p.commands = rest[:len(rest)-len(r.b)]
	}
	if p.flags&flagHashes != 0 {
		p.hashFirst = r.u64()
		count := int(r.u8())
		if p.hashFirst > maxCounter || count == 0 || count > maxHashBatch {
			return errMalformed
		}
		p.hashes = r.take(count * hashSize)
	}
	if p.flags&flagBulk != 0 {
		p.bulkSeq = r.u64()
		size := int(r.u16())
		if p.bulkSeq > maxCounter || size == 0 || size > bulkChunk {
			return errMalformed
		}
		p.bulk = r.take(size)
	}
	if r.bad || len(r.b) != 0 {
		return errMalformed
	}
	return nil
}

// highestBit returns the index of the highest set bit plus one, 0 for none.
func highestBit(words []uint64) uint64 {
	for i := len(words) - 1; i >= 0; i-- {
		if words[i] != 0 {
			return uint64(i*64 + bits.Len64(words[i]))
		}
	}
	return 0
}
