package ibl

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func TestOrientationAndSeam(t *testing.T) {
	// The two rows have different exponents. Longitude wraps from the last
	// column to the first. Interpolating before RGBE expansion is incorrect.
	for _, ys := range []string{"-Y", "+Y"} {
		for _, xs := range []string{"+X", "-X"} {
			data := []byte(fmt.Sprintf("%s%s 2 %s 4\n", prefix, ys, xs))
			for y := range 2 {
				e := byte(128 + y)
				if ys == "+Y" {
					e = 129 - byte(y)
				}
				for x := range 4 {
					i := x
					if xs == "-X" {
						i = 3 - x
					}
					data = append(data, byte(16<<i), 0, 0, e)
				}
			}
			p, err := decode(data)
			if err != nil {
				t.Fatal(err)
			}
			for _, tc := range []struct {
				d    vec
				want float64
			}{
				{vec{1, 0, 0}, 48 * 1.5 / 256},
				{vec{-1, 0, 0}, 72 * 1.5 / 256},
				{vec{0, 0, 1}, 96 * 1.5 / 256},
				{vec{0, 0, -1}, 24 * 1.5 / 256},
				{vec{0, 1, 0}, 48. / 256},
				{vec{0, -1, 0}, 48. / 128},
			} {
				if got := p.sample(tc.d); got != (vec{tc.want, 0, 0}) {
					t.Fatalf("%s %s direction %v: %v want %v", ys, xs, tc.d, got, tc.want)
				}
			}
		}
	}
	if got := radiance([]byte{127, 255, 255, 0}); got != (vec{}) {
		t.Fatalf("zero exponent must be black: %v", got)
	}
}

func TestRGBERuns(t *testing.T) {
	var src []byte
	for channel := range 4 {
		src = append(src, 128)
		for i := range 128 {
			src = append(src, byte(i+channel))
		}
		src = append(src, 255, byte(128+channel), 129, byte(255-channel))
	}
	dst := make([]byte, 256*4)
	rest, err := scanline(dst, src)
	if err != nil || len(rest) != 0 {
		t.Fatal("boundary runs", err, len(rest))
	}
	for i, b := range dst {
		x, c := i/4, i%4
		want := min(x, 128) + c
		if x == 255 {
			want = 255 - c
		}
		if int(b) != want {
			t.Fatalf("sample %d got %d want %d", i, b, want)
		}
	}
}

func TestRGBERejectsMalformed(t *testing.T) {
	header := []byte(prefix + "-Y 4 +X 8\n")
	row := []byte{2, 2, 0, 8, 136, 128, 136, 120, 136, 110, 136, 129}
	valid := append(bytes.Clone(header), bytes.Repeat(row, 4)...)
	if _, err := decode(valid); err != nil {
		t.Fatal(err)
	}
	reject := func(src []byte) {
		t.Helper()
		if _, err := decode(src); err == nil {
			t.Fatalf("accepted malformed input (%d bytes)", len(src))
		}
	}
	for i := range len(valid) {
		reject(valid[:i])
	}
	reject(append(bytes.Clone(valid), 0))
	for _, bad := range [][]byte{
		{2, 2, 0, 7}, {2, 2, 0, 8, 137, 1}, {2, 2, 0, 8, 0, 1}, {2, 2, 0, 8, 9, 1},
		{2, 2, 0, 8, 8, 1, 2, 3, 4, 5, 6, 7}, {2, 2, 0, 8, 136, 1, 136, 2, 136, 3, 136},
	} {
		reject(append(append(bytes.Clone(header), row...), bad...))
	}
	for _, bad := range []string{
		"not an image\n", "#?RADIANCE\n\n-Y 1 +X 2\n",
		strings.Replace(prefix, "rgbe", "xyze", 1) + "-Y 1 +X 2\n",
		"#?RADIANCE\nFORMAT=32-bit_rle_rgbe\nFORMAT=32-bit_rle_rgbe\n\n-Y 1 +X 2\n",
		"#?RADIANCE\n#" + strings.Repeat(" ", maxHeaderBytes) + "\nFORMAT=32-bit_rle_rgbe\n\n-Y 1 +X 2\n",
		prefix + "-Y 1 +X 2", prefix + "-Y 2 +X 1\n", prefix + "+X 2 -Y 1\n", prefix + "-Y -1 +X 2\n",
		prefix + "-Y 0 +X 0\n", prefix + "-Y 4097 +X 8194\n", prefix + "-Y 4096 +X 8192\n",
	} {
		reject(append([]byte(bad), make([]byte, 8)...))
	}
}
