package audio

import (
	"encoding/binary"
	"fmt"
	"math"
)

// PCM blobs store a versioned signature, rate, channels, loop bounds and
// frame count, then interleaved float32 samples. All fields are little endian.
const pcmHeader = 24

func validPCM(f Format, frames, start, end int) bool {
	return f.Rate >= 8000 && f.Rate <= 384000 && (f.Channels == 1 || f.Channels == 2) && frames > 0 &&
		((start == 0 && end == 0) || (start >= 0 && start < end && end <= frames))
}

// EncodePCM serializes a resident clip for an asset blob.
func EncodePCM(c *Clip) ([]byte, error) {
	if c == nil || c.Stream != nil || c.Channels <= 0 || len(c.PCM)%c.Channels != 0 {
		return nil, fmt.Errorf("invalid PCM clip")
	}
	frames := len(c.PCM) / c.Channels
	if !validPCM(c.Format, frames, c.LoopStart, c.LoopEnd) ||
		len(c.PCM) > (math.MaxInt-pcmHeader)/4 || uint64(frames) > math.MaxUint32 {
		return nil, fmt.Errorf("invalid PCM format, length or loop")
	}
	b := make([]byte, pcmHeader+4*len(c.PCM))
	copy(b, "PCM1")
	le := binary.LittleEndian
	for i, n := range [...]int{c.Rate, c.Channels, c.LoopStart, c.LoopEnd, frames} {
		le.PutUint32(b[4+i*4:], uint32(n))
	}
	for i, x := range c.PCM {
		if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
			return nil, fmt.Errorf("invalid PCM sample %d", i)
		}
		le.PutUint32(b[pcmHeader+i*4:], math.Float32bits(x))
	}
	return b, nil
}

// DecodePCM validates a baked PCM blob before handing it to the mixer.
func DecodePCM(b []byte) (*Clip, error) {
	if len(b) < pcmHeader || string(b[:4]) != "PCM1" {
		return nil, fmt.Errorf("invalid PCM header")
	}
	field := func(i int) int { return int(binary.LittleEndian.Uint32(b[i:])) }
	f := Format{Rate: field(4), Channels: field(8)}
	start, end, frames := field(12), field(16), field(20)
	if !validPCM(f, frames, start, end) || uint64(frames)*uint64(f.Channels)*4 != uint64(len(b)-pcmHeader) {
		return nil, fmt.Errorf("invalid PCM layout or loop")
	}
	pcm := make([]float32, frames*f.Channels)
	for i := range pcm {
		x := math.Float32frombits(binary.LittleEndian.Uint32(b[pcmHeader+4*i:]))
		if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
			return nil, fmt.Errorf("invalid PCM sample %d", i)
		}
		pcm[i] = x
	}
	return &Clip{Format: f, PCM: pcm, LoopStart: start, LoopEnd: end}, nil
}
