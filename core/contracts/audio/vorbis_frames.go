package audio

import (
	"errors"
	"math/bits"
)

// VorbisFrames counts the frames that each audio packet of a stream adds,
// without decoding it. Copy it to count ahead.
type VorbisFrames struct {
	quarter [2]int64 // of the short and the long block
	long    uint64   // the modes with a long block, by bit
	modes   int
	last    int64 // quarter of the block before, zero before the first
}

// NewVorbisFrames takes the identification and the setup packet. It also
// bounds the allocations in the Vorbis packet decoder before that sees
// untrusted codebook sizes and residue ranges. This is a preflight, not a
// replacement for the decoder's remaining setup checks.
func NewVorbisFrames(identification, setup []byte) (VorbisFrames, error) {
	f, err := VorbisFormat(identification)
	if err != nil {
		return VorbisFrames{}, err
	}
	r, err := walkSetup(setup)
	if err != nil {
		return VorbisFrames{}, err
	}
	channel := bits.Len(uint(f.Channels - 1))
	for range r.take(6) + 1 { // mappings
		if r.take(16) != 0 {
			return VorbisFrames{}, errors.New("invalid Vorbis mapping")
		}
		submaps := 1
		if r.take(1) != 0 {
			submaps = r.take(4) + 1
		}
		if r.take(1) != 0 {
			r.bit += 2 * channel * (r.take(8) + 1)
		}
		r.bit += 2
		if submaps > 1 {
			r.bit += 4 * f.Channels
		}
		r.bit += 24 * submaps
	}
	v := VorbisFrames{modes: r.take(6) + 1}
	for i := range v.modes {
		v.long |= uint64(r.take(1)) << i
		r.bit += 40
	}
	if r.take(1) == 0 { // framing, or a truncated packet
		return VorbisFrames{}, errors.New("invalid Vorbis modes")
	}
	small, large := identification[28]&15, identification[28]>>4
	v.quarter = [2]int64{1 << small / 4, 1 << large / 4}
	return v, nil
}

// Next returns the frames of the next audio packet, of which it reads only
// the first byte. The first packet starts the overlap and adds none.
func (v *VorbisFrames) Next(packet []byte) (int64, error) {
	if len(packet) == 0 || packet[0]&1 != 0 {
		return 0, errors.New("invalid Vorbis audio packet")
	}
	mode := int(packet[0]>>1) & (1<<bits.Len(uint(v.modes-1)) - 1)
	if mode >= v.modes {
		return 0, errors.New("invalid Vorbis audio packet")
	}
	before := v.last
	if v.last = v.quarter[v.long>>mode&1]; before == 0 {
		return 0, nil
	}
	return before + v.last, nil
}
