package ibl

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
)

// A sky blob has an eight-byte signature including the format version,
// little-endian face size and CRC-32/IEEE of the payload. Texture lengths
// are implied by the face size. Mip level increases before face index resets.
const (
	signature = "G3IBL\x00\x00\x01"
	header    = 16
)

func payloadSize(size uint32) int {
	n := 6*IrradianceSize*IrradianceSize + BRDFSize*BRDFSize
	for i := range Mips(size) {
		d := int(size >> i)
		n += 6 * d * d
	}
	return n * texelBytes
}

// MarshalBinary returns the payload of a baked sky asset.
func (m *Map) MarshalBinary() ([]byte, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}
	b := make([]byte, header, header+payloadSize(m.Size))
	copy(b, signature)
	binary.LittleEndian.PutUint32(b[8:], m.Size)
	for _, level := range m.Specular {
		for _, p := range level {
			b = append(b, p...)
		}
	}
	for _, p := range m.Irradiance {
		b = append(b, p...)
	}
	b = append(b, m.BRDF...)
	binary.LittleEndian.PutUint32(b[12:], crc32.ChecksumIEEE(b[header:]))
	return b, nil
}

// Decode validates a baked sky and gives its textures independent storage
// so the asset container can be released or reused immediately.
func Decode(b []byte) (*Map, error) {
	if len(b) < header || string(b[:8]) != signature {
		return nil, fmt.Errorf("ibl: unknown sky format")
	}
	size := binary.LittleEndian.Uint32(b[8:])
	if !validSize(size) || len(b)-header != payloadSize(size) {
		return nil, fmt.Errorf("ibl: invalid face size or payload length")
	}
	if binary.LittleEndian.Uint32(b[12:]) != crc32.ChecksumIEEE(b[header:]) {
		return nil, fmt.Errorf("ibl: checksum mismatch")
	}
	src := bytes.Clone(b[header:])
	take := func(n uint32) []byte {
		end := n * n * texelBytes
		data := src[:end:end]
		src = src[end:]
		return data
	}
	m := &Map{Size: size, Specular: make([][6][]byte, Mips(size))}
	for i := range m.Specular {
		for j := range m.Specular[i] {
			m.Specular[i][j] = take(size >> i)
		}
	}
	for i := range m.Irradiance {
		m.Irradiance[i] = take(IrradianceSize)
	}
	m.BRDF = take(BRDFSize)
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return m, nil
}
