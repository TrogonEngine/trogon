package main

import (
	"bytes"
	"crypto/sha256"
	"io"
	"math"
	"os"
	"testing"
)

func TestDaylightFixture(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sky_day.hdr")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, environment()) {
		t.Fatal("stale sky_day.hdr: run go generate ./cmd/assetbake/internal/daylight")
	}
	t.Logf("%d bytes, sha256 %x", len(data), sha256.Sum256(data))

	// Check the stored scanlines independently of the sampling function.
	const header = "#?RADIANCE\nFORMAT=32-bit_rle_rgbe\n\n-Y 1024 +X 2048\n"
	if !bytes.HasPrefix(data, []byte(header)) {
		t.Fatal("unexpected orientation or size")
	}
	in := bytes.NewReader(data[len(header):])
	var planes [4][width]byte
	lo, hi := math.Inf(1), 0.0
	var peakX, peakY int
	var zenith, ground [3]float64
	for y := range height {
		var h [4]byte
		if _, err := io.ReadFull(in, h[:]); err != nil || h != [4]byte{2, 2, 8, 0} {
			t.Fatalf("scanline %d header %v: %v", y, h, err)
		}
		for c := range planes {
			readPlane(t, in, planes[c][:])
		}
		for x := range width {
			if planes[3][x] == 0 {
				t.Fatalf("black sample at (%d,%d)", x, y)
			}
			scale := math.Ldexp(1, int(planes[3][x])-136)
			var rgb [3]float64
			for c := range rgb {
				rgb[c] = float64(planes[c][x]) * scale
			}
			if x == width/2 && y == 0 {
				zenith = rgb
			}
			if x == width/2 && y == height-1 {
				ground = rgb
			}
			light := .2126*rgb[0] + .7152*rgb[1] + .0722*rgb[2]
			lo = min(lo, light)
			if light > hi {
				hi, peakX, peakY = light, x, y
			}
		}
	}
	if in.Len() != 0 {
		t.Fatal("trailing data")
	}
	if zenith[2] <= zenith[0] || ground[0] <= ground[2] || hi < 24 || hi > 64 || lo <= 0 || hi/lo < 200 {
		t.Fatalf("unexpected sky %v, ground %v, luminance %g..%g", zenith, ground, lo, hi)
	}
	// Brightest sample should point toward the Waterworks sun. Allow
	// a two-texel plateau from quantization of the shared exponent.
	wantX := (.5 + math.Atan2(.6, .5)/(2*math.Pi)) * width
	wantY := math.Acos(1/math.Sqrt(1.61)) / math.Pi * height
	if math.Abs(float64(peakX)+.5-wantX) > 2 || math.Abs(float64(peakY)+.5-wantY) > 2 {
		t.Fatalf("peak at (%d,%d), expected near (%g,%g)", peakX, peakY, wantX, wantY)
	}
	t.Logf("peak (%d,%d), linear luminance %.5f..%.5f (%.1f:1), zenith %v, ground %v", peakX, peakY, lo, hi, hi/lo, zenith, ground)
}

func readPlane(t *testing.T, in *bytes.Reader, out []byte) {
	t.Helper()
	for len(out) > 0 {
		h, err := in.ReadByte()
		if err != nil || h == 0 {
			t.Fatalf("invalid packet %d: %v", h, err)
		}
		n := int(h)
		if n > 128 {
			n -= 128
		}
		if n > len(out) {
			t.Fatal("packet crosses channel boundary")
		}
		if h > 128 {
			value, err := in.ReadByte()
			if err != nil {
				t.Fatal(err)
			}
			for i := range n {
				out[i] = value
			}
		} else if _, err := io.ReadFull(in, out[:n]); err != nil {
			t.Fatal(err)
		}
		out = out[n:]
	}
}
