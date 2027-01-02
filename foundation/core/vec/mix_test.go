package vec_test

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/vec"
)

func refMix(dst, src []float32, gain float32) []float32 {
	out := make([]float32, len(dst))
	for i := range dst {
		out[i] = dst[i] + mul(src[i], gain)
	}
	return out
}

func TestMixIntoCases(t *testing.T) {
	tests := []struct {
		name     string
		dst, src []float32
		gain     float32
		want     []float32
	}{
		{"empty", nil, nil, 1, nil},
		{"one sample", []float32{1}, []float32{2}, 0.5, []float32{2}},
		{"unit gain adds", []float32{1, 2, 3}, []float32{10, 20, 30}, 1, []float32{11, 22, 33}},
		{"zero gain leaves dst", []float32{1, -2, 3, negZero, 5}, []float32{9, 9, 9, 9, 9}, 0, []float32{1, -2, 3, 0, 5}},
		{"negative gain subtracts", []float32{1, 2, 3, 4, 5}, []float32{1, 2, 3, 4, 5}, -1, []float32{0, 0, 0, 0, 0}},
		{"half gain", []float32{0, 0, 0, 0, 0, 0, 0}, []float32{2, -4, 6, -8, 10, -12, 14}, 0.5, []float32{1, -2, 3, -4, 5, -6, 7}},
		{"NaN stays in its sample", []float32{1, 2, 3}, []float32{1, nan, 1}, 1, []float32{2, nan, 4}},
		{"NaN in dst stays", []float32{1, nan, 3}, []float32{1, 1, 1}, 2, []float32{3, nan, 5}},
		{"Inf sample", []float32{1, 2}, []float32{posInf, negInf}, 0.5, []float32{posInf, negInf}},
		{"Inf times zero gain is NaN", []float32{1, 2}, []float32{posInf, 1}, 0, []float32{nan, 2}},
		{"Inf minus Inf is NaN", []float32{posInf, 1}, []float32{posInf, 1}, -1, []float32{nan, 0}},
		{"NaN gain", []float32{1, 2}, []float32{0, 1}, nan, []float32{nan, nan}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dst := append([]float32(nil), tt.dst...)
			vec.MixIntoScalar(dst, tt.src, tt.gain)
			if !sameSlice(dst, tt.want) {
				t.Fatalf("got %v, want %v", dst, tt.want)
			}
			if ref := refMix(tt.dst, tt.src, tt.gain); !sameSlice(ref, tt.want) {
				t.Fatalf("the reference disagrees with the table: %v", ref)
			}
		})
	}
}

func TestMixIntoMatchesReference(t *testing.T) {
	r := newRand(50)
	for _, gain := range []float32{0.7071068, -0.3, 1, 1.0 / 3} {
		for _, n := range batchLengths {
			dst, src := randFloats(r, n, 1), randFloats(r, n, 1)
			want := refMix(dst, src, gain)
			vec.MixIntoScalar(dst, src, gain)
			if !sameSlice(dst, want) {
				t.Fatalf("gain %v, n = %d: got %v, want %v", gain, n, dst, want)
			}
		}
	}
}

// TestMixIntoInPlace proves dst and src may be the same slice.
func TestMixIntoInPlace(t *testing.T) {
	buf := []float32{1, -2, 3, -4, 5}
	vec.MixIntoScalar(buf, buf, 0.5)
	if want := []float32{1.5, -3, 4.5, -6, 7.5}; !sameSlice(buf, want) {
		t.Fatalf("got %v, want %v", buf, want)
	}
}

func TestMixIntoPreconditions(t *testing.T) {
	for _, lens := range [][2]int{{3, 4}, {4, 3}, {0, 1}, {1, 0}} {
		mustPanic(t, "MixInto", func() {
			vec.MixIntoScalar(make([]float32, lens[0]), make([]float32, lens[1]), 1)
		})
	}
	// A failed call writes nothing.
	dst := []float32{1, 2, 3}
	func() {
		defer func() { _ = recover() }()
		vec.MixIntoScalar(dst, []float32{5, 5}, 1)
	}()
	if want := []float32{1, 2, 3}; !sameSlice(dst, want) {
		t.Fatalf("a call that panicked wrote to dst: %v", dst)
	}
}
