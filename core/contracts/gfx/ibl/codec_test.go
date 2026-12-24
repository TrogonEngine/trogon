package ibl

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"math"
	"testing"
)

func TestSkyPayload(t *testing.T) {
	for _, n := range []uint32{8, 16, 32, 64, 128, 256} {
		b := make([]byte, header+payloadSize(n))
		copy(b, signature)
		binary.LittleEndian.PutUint32(b[8:], n)
		for i := header; i < len(b); i += 2 {
			PutF16(b[i:], float32(i%251)/16)
		}
		binary.LittleEndian.PutUint32(b[12:], crc32.ChecksumIEEE(b[header:]))
		m, err := Decode(b)
		if err != nil {
			t.Fatal(n, err)
		}
		if len(m.Specular) != min(6, int(math.Log2(float64(n)))+1) || m.Specular[0][0][1] != b[header+1] {
			t.Fatal(n, "layout")
		}
		ref := bytes.Clone(b)
		clear(b)
		raw, err := m.MarshalBinary()
		if err != nil || !bytes.Equal(raw, ref) {
			t.Fatal(n, "round trip or input aliased", err)
		}
		for _, bad := range [][]byte{nil, raw[:15], raw[:len(raw)-1], append(bytes.Clone(raw), 0)} {
			if _, err := Decode(bad); err == nil {
				t.Fatal("accepted malformed length")
			}
		}
		for _, i := range []int{0, 7, 8, 12, header, len(raw) - 1} {
			raw[i] ^= 1
			if _, err := Decode(raw); err == nil {
				t.Fatal("accepted corruption", i)
			}
			raw[i] ^= 1
		}
		PutF16(raw[header+6:], float32(math.Inf(1)))
		binary.LittleEndian.PutUint32(raw[12:], crc32.ChecksumIEEE(raw[header:]))
		if _, err := Decode(raw); err == nil {
			t.Fatal("accepted non-finite texel")
		}
		m.Irradiance[3] = m.Irradiance[3][1:]
		if _, err := m.MarshalBinary(); err == nil {
			t.Fatal("accepted short face")
		}
	}
}
