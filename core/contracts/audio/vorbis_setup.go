package audio

import (
	"errors"
	"math"
	"math/bits"
)

// ValidateVorbisSetup bounds allocations in the Vorbis packet decoder before
// it sees untrusted codebook sizes and residue ranges. This is a preflight,
// not a replacement for the decoder's remaining setup checks.
func ValidateVorbisSetup(packet []byte) error {
	if len(packet) < 8 || len(packet) > MaxVorbisPacket || string(packet[:7]) != "\x05vorbis" {
		return errors.New("invalid Vorbis setup header")
	}
	r := setupBits{data: packet[8:]}
	// Budget for expanded vectors and the two words per Huffman entry.
	budget := 1 << 20
	for range int(packet[7]) + 1 {
		if !r.book(&budget) {
			return errors.New("invalid or excessive Vorbis codebook")
		}
	}
	// Walk variable-length fields only as far as residue ranges. A reversed
	// range can underflow an unsigned subtraction in the decoder's scratch size.
	transforms := r.take(6) + 1
	r.bit += 16 * transforms
	for range r.take(6) + 1 {
		if !r.floor() {
			return errors.New("invalid Vorbis floor")
		}
	}
	for range r.take(6) + 1 {
		kind := r.take(16)
		begin := r.take(24)
		if kind > 2 || r.take(24) < begin {
			return errors.New("invalid Vorbis residue range")
		}
		r.bit += 24
		classes := r.take(6) + 1
		r.bit += 8
		skipped := 0
		for range classes {
			mask := r.take(3)
			if r.take(1) != 0 {
				mask |= r.take(5) << 3
			}
			skipped += 8 * bits.OnesCount(uint(mask))
		}
		r.bit += skipped
	}
	if r.bit >= 8*len(r.data) {
		return errors.New("truncated Vorbis setup")
	}
	return nil
}

type setupBits struct {
	data []byte
	bit  int
}

// Vorbis packs fields least significant bit first. Truncation is sticky.
func (r *setupBits) take(n int) int {
	at := r.bit
	r.bit += n
	if r.bit > 8*len(r.data) {
		return 0
	}
	v := 0
	for i := range n {
		v |= int(r.data[(at+i)/8]>>((at+i)%8)&1) << i
	}
	return v
}

func (r *setupBits) book(budget *int) bool {
	if r.take(24) != 0x564342 {
		return false
	}
	dim := r.take(16)
	entries := r.take(24)
	if dim < 1 || dim > 32 || entries < 2 || entries > 32768 {
		return false
	}
	*budget -= entries * (dim + 2)
	if *budget < 0 {
		return false
	}
	// Require a complete prefix tree. An empty branch could otherwise let
	// a decoder walk the root forever on a truncated audio packet.
	var used uint64
	if r.take(1) != 0 {
		left := entries
		for length := r.take(5) + 1; left > 0; length++ {
			if length > 32 {
				return false
			}
			count := r.take(bits.Len(uint(left)))
			if count > left {
				return false
			}
			used += uint64(count) << (32 - length)
			left -= count
		}
	} else {
		sparse := r.take(1) != 0
		for range entries {
			if !sparse || r.take(1) != 0 {
				used += 1 << (31 - r.take(5))
			}
		}
	}
	if used != 1<<32 {
		return false
	}
	lookup := r.take(4)
	if lookup == 0 {
		return true
	}
	if lookup > 2 {
		return false
	}
	r.bit += 64
	width := r.take(4) + 1
	r.bit++
	n := entries * dim
	if lookup == 1 {
		n = int(math.Pow(float64(entries), 1/float64(dim)))
		if math.Pow(float64(n+1), float64(dim)) <= float64(entries) {
			n++
		}
	}
	r.bit += width * n
	return r.bit <= 8*len(r.data)
}

func (r *setupBits) floor() bool {
	switch r.take(16) {
	case 0:
		r.bit += 54
		n := r.take(4) + 1
		r.bit += 8 * n
	case 1:
		var partitions [31]int
		var width [16]int
		n, maxClass := r.take(5), 0
		for i := range n {
			partitions[i] = r.take(4)
			maxClass = max(maxClass, partitions[i])
		}
		for i := range maxClass + 1 {
			width[i] = r.take(3) + 1
			sub := r.take(2)
			if sub != 0 {
				r.bit += 8
			}
			r.bit += 8 << sub
		}
		r.bit += 2
		size := r.take(4)
		for _, class := range partitions[:n] {
			r.bit += size * width[class]
		}
	default:
		return false
	}
	return r.bit <= len(r.data)*8
}
