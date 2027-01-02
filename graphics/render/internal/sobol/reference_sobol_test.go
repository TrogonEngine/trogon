package sobol

import (
	"bytes"
	"encoding/binary"
	"math/bits"
	"testing"
)

func TestSobolStrata(t *testing.T) {
	table := Sequence(1024)
	read := func(i, d int) uint16 {
		return bits.Reverse16(binary.LittleEndian.Uint16(table[4*i*pairs+2*d:]))
	}
	for depth := 1; depth <= 10; depth++ {
		for dim := range 2 * pairs {
			var used [1024]bool
			for i := range 1 << depth {
				bin := read(i, dim) >> (16 - depth)
				if used[bin] {
					t.Fatal("repeated Sobol stratum", depth, dim, bin)
				}
				used[bin] = true
			}
		}
		// Every dyadic rectangle of area 1/N in the pixel pair has one point.
		for split := 1; split < depth; split++ {
			var used [1024]bool
			for i := range 1 << depth {
				bin := ((read(i, 0) >> (16 - split)) << (depth - split)) | (read(i, 1) >> (16 - depth + split))
				if used[bin] {
					t.Fatal("repeated Sobol pixel cell", depth, split, bin)
				}
				used[bin] = true
			}
		}
	}
}

func TestSequencePrefix(t *testing.T) {
	full := Sequence(1024)
	for _, n := range []int{0, 1, 16, 1000, 1024} {
		got := Sequence(n)
		if len(got) != n*pairs*4 || cap(got) != len(got) || !bytes.Equal(got, full[:len(got)]) {
			t.Fatalf("invalid upload prefix for %d samples", n)
		}
	}
}
