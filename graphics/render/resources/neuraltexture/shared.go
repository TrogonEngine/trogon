package neuraltexture

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

const sharedMagic = "TNSD"
const sharedStart = 8 + modelBytes

// CompressShared trains one network across related colour maps. Each
// chain keeps its own dimensions, colour space and mip count.
func CompressShared(textures []*gfx.TextureData) ([]byte, error) {
	if len(textures) < 2 || len(textures) > 65536 {
		return nil, fmt.Errorf("neuraltexture: expected 2 to 65536 shared maps")
	}
	lengths := make([]int, len(textures))
	total := uint64(sharedStart)
	var blocksTotal uint64
	for i, t := range textures {
		length, e := validate(t)
		if e != nil {
			return nil, e
		}
		total += uint64(length - modelBytes)
		if total > math.MaxInt32 {
			return nil, fmt.Errorf("neuraltexture: shared payload too large")
		}
		lengths[i] = length
		blocksTotal += uint64(blocks(t.Width, t.Height))
	}
	// Midpoint sampling over the concatenated set gives equally sized
	// textures equal weight and caps training even on large libraries.
	samples := make([]patch, min(1024, blocksTotal))
	metadata := make([][8]byte, len(samples))
	index := 0
	var offset uint64
	for i := range samples {
		block := (uint64(2*i+1) * blocksTotal) / (2 * uint64(len(samples)))
		for {
			t := textures[index]
			count := uint64(blocks(t.Width, t.Height))
			if block < offset+count {
				samples[i] = extract(t.Mips[0], int(t.Width), int(t.Height), int(block-offset), metadata[i][:])
				break
			}
			index++
			offset += count
		}
	}
	encoder, decoder := fit(samples, metadata, nil)
	out := make([]byte, sharedStart, int(total))
	copy(out, sharedMagic)
	binary.LittleEndian.PutUint32(out[4:], uint32(len(textures)))
	for i, t := range textures {
		b := encode(t, lengths[i], &encoder, &decoder)
		if i == 0 {
			copy(out[8:], b[headerBytes:jointHeader])
		}
		out = append(out, b[:headerBytes]...)
		out = append(out, b[jointHeader:]...)
	}
	return out, nil
}

// Shared reads a single validated decoder and its map directory. Keep the
// source immutable for the lifetime of the view.
type Shared struct {
	data    []byte
	offsets []int
}

// OpenShared validates every record before exposing any map.
func OpenShared(src []byte) (Shared, error) {
	if len(src) < sharedStart || string(src[:4]) != sharedMagic {
		return Shared{}, fmt.Errorf("neuraltexture: missing shared decoder")
	}
	count := binary.LittleEndian.Uint32(src[4:])
	if count < 2 || count > 65536 || len(src) > math.MaxInt32 {
		return Shared{}, fmt.Errorf("neuraltexture: invalid shared extent")
	}
	s := Shared{src, make([]int, 0, count+1)}
	at := sharedStart
	for i := range count {
		h := src[at:]
		if len(h) < headerBytes || string(h[:4]) != magic || h[17] > 1 || h[18] != 0 || h[19] != 0 {
			return Shared{}, fmt.Errorf("neuraltexture: invalid shared map %d", i)
		}
		length, e := size(binary.LittleEndian.Uint32(h[4:]), binary.LittleEndian.Uint32(h[8:]), uint32(h[16]))
		if e != nil || length-modelBytes > len(h) {
			return Shared{}, fmt.Errorf("neuraltexture: invalid shared size %d", i)
		}
		s.offsets = append(s.offsets, at)
		at += length - modelBytes
	}
	if at != len(src) {
		return Shared{}, fmt.Errorf("neuraltexture: trailing shared data")
	}
	s.offsets = append(s.offsets, at)
	return s, nil
}

// Len returns the number of images in the bundle.
func (s Shared) Len() int { return max(0, len(s.offsets)-1) }

// Channel returns one independent TNTC payload with the common decoder.
func (s Shared) Channel(i int) ([]byte, error) {
	if i < 0 || i >= s.Len() {
		return nil, fmt.Errorf("neuraltexture: invalid shared map %d", i)
	}
	b := s.data[s.offsets[i]:s.offsets[i+1]]
	out := make([]byte, len(b)+modelBytes)
	copy(out[:headerBytes], b)
	copy(out[headerBytes:], s.data[8:sharedStart])
	copy(out[jointHeader:], b[headerBytes:])
	return out, nil
}

// Packed emits a GPU copy and byte offsets to each header. Reuse the
// source mip-drop field as a relative backward address to the decoder.
func (s Shared) Packed() ([]byte, []int) {
	data := append([]byte(nil), s.data...)
	offsets := append([]int(nil), s.offsets[:s.Len()]...)
	for _, at := range offsets {
		data[at+18] = 32
		binary.LittleEndian.PutUint32(data[at+12:], uint32((at+headerBytes-8)/4))
	}
	return data, offsets
}
