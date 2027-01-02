// Package sobol builds the low-discrepancy sequence for reference rendering.
package sobol

import (
	"encoding/binary"
	"math/bits"
	"sync"
)

// Three pairs for the camera and wavelength, eight per vertex. One word
// holds two 16-bit coordinates in reverse bit order for prefix scrambling.
// Only the prefix needed by the current capture is uploaded.
const pairs = 3 + 8*12

// Sequence returns the first n samples for upload, with 0 <= n <= 1024.
// The bytes belong to a shared table and must be treated as read-only.
func Sequence(n int) []byte {
	size := n * pairs * 4
	return table()[:size:size]
}

var table = sync.OnceValue(func() []byte {
	const samples = 1024
	table := make([]byte, samples*pairs*4)
	polynomial := uint32(1)
	for dim := range 2 * pairs {
		var v [10]uint16
		if dim == 0 {
			for j := range v {
				v[j] = 1 << (15 - j)
			}
		} else {
			polynomial = nextSobolPolynomial(polynomial)
			degree := bits.Len32(polynomial) - 1
			// Initial direction numerators must be odd and fit j+1 bits.
			state := uint32(dim) * 0x9e3779b9
			for j := range v {
				if j < degree {
					state = state*1664525 + 1013904223
					v[j] = uint16((state>>16)|1) << (15 - j)
					continue
				}
				v[j] = v[j-degree] ^ (v[j-degree] >> degree)
				for k := 1; k < degree; k++ {
					if polynomial&(1<<(degree-k)) != 0 {
						v[j] ^= v[j-k]
					}
				}
			}
		}
		var value uint16
		for i := 1; i < samples; i++ {
			// Successive Gray codes differ in just one direction bit.
			value ^= v[bits.TrailingZeros(uint(i))]
			binary.LittleEndian.PutUint16(table[i*pairs*4+dim*2:], bits.Reverse16(value))
		}
	}
	return table
})

// A primitive polynomial visits all nonzero states on successive
// multiplications by x. The table needs degrees only up to eleven.
func nextSobolPolynomial(previous uint32) uint32 {
	for p := previous + 2; ; p += 2 {
		top := uint32(1) << (bits.Len32(p) - 1)
		state := uint32(1)
		for period := uint32(1); period < top; period++ {
			state <<= 1
			if state&top != 0 {
				state ^= p
			}
			if state == 1 {
				if period == top-1 {
					return p
				}
				break
			}
		}
	}
}
