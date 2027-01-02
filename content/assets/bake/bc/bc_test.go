package bc

import (
	"bytes"
	"math"
	"runtime"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// testImage is a smooth colour gradient with a soft alpha ramp and a
// little deterministic noise: what albedo maps look like to an encoder.
func testImage(w, h int) []byte {
	img := make([]byte, 4*w*h)
	seed := uint32(1)
	for y := range h {
		for x := range w {
			seed = seed*1664525 + 1013904223
			n := int(seed>>28) - 8
			i := 4 * (y*w + x)
			img[i] = byte(min(max(x*255/w+n, 0), 255))
			img[i+1] = byte(min(max(y*255/h+n, 0), 255))
			img[i+2] = byte(min(max((x+y)*127/w+n, 0), 255))
			img[i+3] = byte(255 - y*64/h)
		}
	}
	return img
}

func psnr(a, b []byte, channels []int) float64 {
	var se float64
	n := 0
	for i := 0; i < len(a); i += 4 {
		for _, c := range channels {
			d := float64(int(a[i+c]) - int(b[i+c]))
			se += d * d
			n++
		}
	}
	if se == 0 {
		return math.Inf(1)
	}
	return 10 * math.Log10(255*255/(se/float64(n)))
}

// TestRoundTripQuality encodes and decodes each format and checks the
// error: a broken bit layout or palette shows up as a PSNR far below
// these floors.
func TestRoundTripQuality(t *testing.T) {
	const w, h = 64, 36 // h is not a multiple of 4: edge blocks are padded
	img := testImage(w, h)
	for _, tc := range []struct {
		f        assets.TextureFormat
		channels []int
		floor    float64
	}{
		{assets.TexBC1, []int{0, 1, 2}, 30},
		{assets.TexBC4, []int{0}, 38},
		{assets.TexBC5, []int{0, 1}, 38},
		{assets.TexBC7, []int{0, 1, 2, 3}, 36},
		{assets.TexBC7SRGB, []int{0, 1, 2, 3}, 36},
	} {
		enc, err := Encode(tc.f, img, w, h)
		if err != nil {
			t.Fatal(err)
		}
		if int64(len(enc)) != tc.f.MipBytes(w, h) {
			t.Fatalf("%s: %d bytes, want %d", tc.f, len(enc), tc.f.MipBytes(w, h))
		}
		dec, err := Decode(tc.f, enc, w, h)
		if err != nil {
			t.Fatal(err)
		}
		p := psnr(img, dec, tc.channels)
		t.Logf("%s: PSNR %.1f dB", tc.f, p)
		if p < tc.floor {
			t.Errorf("%s: PSNR %.1f dB, want at least %.0f", tc.f, p, tc.floor)
		}
		again, _ := Encode(tc.f, img, w, h)
		if !bytes.Equal(enc, again) {
			t.Errorf("%s: encoding is not deterministic", tc.f)
		}
	}
}

// TestSolidBlocksExact checks flat colour survives exactly where the
// format can represent it.
func TestSolidBlocksExact(t *testing.T) {
	img := bytes.Repeat([]byte{255, 0, 255, 255}, 16)
	enc1, _ := Encode(assets.TexBC1, img, 4, 4)
	if dec, _ := Decode(assets.TexBC1, enc1, 4, 4); !bytes.Equal(dec, img) {
		t.Errorf("BC1: solid magenta decodes to %v", dec[:4])
	}
	// Mode 6 shares one p-bit across an endpoint's channels, so 255 and 0
	// in one colour cannot both be exact: within 1 is the best it can do.
	enc7, _ := Encode(assets.TexBC7, img, 4, 4)
	dec7, _ := Decode(assets.TexBC7, enc7, 4, 4)
	for i := range dec7 {
		if d := int(dec7[i]) - int(img[i]); d < -1 || d > 1 {
			t.Fatalf("BC7: solid magenta decodes to %v", dec7[:4])
		}
	}
	gray := bytes.Repeat([]byte{77, 200, 0, 255}, 16)
	enc, _ := Encode(assets.TexBC5, gray, 4, 4)
	dec, _ := Decode(assets.TexBC5, enc, 4, 4)
	if dec[0] != 77 || dec[1] != 200 {
		t.Errorf("BC5 solid: %v", dec[:4])
	}
}

// TestBC7AnchorBit checks that the anchor texel's index never needs its
// implicit top bit, whatever the block's orientation.
func TestBC7AnchorBit(t *testing.T) {
	img := make([]byte, 64)
	for i := range 16 {
		v := byte(255 - 17*i)
		img[4*i], img[4*i+1], img[4*i+2], img[4*i+3] = v, v, v, 255
	}
	for _, flip := range []bool{false, true} {
		if flip {
			for i := 0; i < 32; i++ {
				img[i], img[63-i] = img[63-i], img[i]
			}
		}
		enc, _ := Encode(assets.TexBC7, img, 4, 4)
		dec, _ := Decode(assets.TexBC7, enc, 4, 4)
		if p := psnr(img, dec, []int{0, 1, 2}); p < 35 {
			t.Errorf("flip=%v: PSNR %.1f", flip, p)
		}
	}
}

func TestDecodeRejects(t *testing.T) {
	if _, err := Decode(assets.TexBC7, make([]byte, 15), 4, 4); err == nil {
		t.Error("short BC7 data accepted")
	}
	if _, err := Decode(assets.TexBC7, make([]byte, 16), 4, 4); err == nil {
		t.Error("mode 0 BC7 block accepted")
	}
	if _, err := Encode(assets.TexRGBA8, make([]byte, 64), 4, 4); err == nil {
		t.Error("RGBA8 accepted as a block format")
	}
}

// The number of goroutines must not show in the blocks.
func TestEncodeSameOnAnyCPUCount(t *testing.T) {
	const w, h = 262, 131
	img := testImage(w, h)
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	for _, f := range []assets.TextureFormat{assets.TexBC1, assets.TexBC4, assets.TexBC5, assets.TexBC7} {
		runtime.GOMAXPROCS(1)
		want, err := Encode(f, img, w, h)
		if err != nil {
			t.Fatal(err)
		}
		runtime.GOMAXPROCS(6)
		if got, err := Encode(f, img, w, h); err != nil || !bytes.Equal(got, want) {
			t.Errorf("%s: other blocks on six processors (%v)", f, err)
		}
	}
}

func BenchmarkEncodeBC7(b *testing.B) {
	img := testImage(256, 256)
	b.SetBytes(int64(len(img)))
	for b.Loop() {
		_, _ = Encode(assets.TexBC7, img, 256, 256)
	}
}
