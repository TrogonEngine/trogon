package ibl

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"

	env "github.com/trogonengine/trogon/core/contracts/gfx/ibl"
)

const prefix = "#?RADIANCE\nFORMAT=32-bit_rle_rgbe\n\n"

func TestBakeConstantSky(t *testing.T) {
	flat := append([]byte(prefix+"-Y 2 +X 4\n"), bytes.Repeat([]byte{32, 128, 192, 130}, 8)...)
	// Two repeats and two literal channels. The same radiance and
	// different orientation should yield bit-identical textures.
	rle := []byte("#?RGBE\r\n# test\r\nFORMAT=32-bit_rle_rgbe\r\n\r\n+Y 4 -X 8\r\n")
	for range 4 {
		rle = append(rle, 2, 2, 0, 8, 136, 32, 8, 128, 128, 128, 128, 128, 128, 128, 128, 136, 192, 8, 130, 130, 130, 130, 130, 130, 130, 130)
	}
	// Half floats 0.5, 2, 3, 1. A white furnace must not gain a factor
	// of pi in the irradiance integral or lose highlights in rough mips.
	pixel := []byte{0, 0x38, 0, 0x40, 0, 0x42, 0, 0x3c}
	for _, src := range [][]byte{flat, rle} {
		m, err := Bake(src, 8)
		if err != nil {
			t.Fatal(err)
		}
		if err := m.Validate(); err != nil {
			t.Fatal(err)
		}
		if m.Size != 8 || len(m.Specular) != 4 || !bytes.Equal(m.BRDF, env.BRDFTable(env.BRDFSize)) {
			t.Fatal("unexpected lookup or mip chain")
		}
		for i, level := range m.Specular {
			side := 8 >> i
			for f, face := range level {
				if !bytes.Equal(face, bytes.Repeat(pixel, side*side)) {
					t.Fatalf("radiance changed on face %d mip %d", f, i)
				}
			}
		}
		for f, face := range m.Irradiance {
			if !bytes.Equal(face, bytes.Repeat(pixel, env.IrradianceSize*env.IrradianceSize)) {
				t.Fatalf("irradiance changed on face %d", f)
			}
		}
	}
}

func rgb(b []byte) vec {
	var out vec
	for i := range out {
		h := binary.LittleEndian.Uint16(b[i*2:])
		out[i] = math.Ldexp(float64(1024+(h&1023)), int(h>>10)-25)
	}
	return out
}

// Encode independent linear gradients along the world X, Y and Z axes.
// For L(d) = 1 + .75d, the analytic diffuse convolution E(n)/pi = 1 + .5n.
func TestBakeDirectionalSky(t *testing.T) {
	src := []byte(prefix + "-Y 64 +X 128\n")
	for y := range 64 {
		theta := (float64(y) + .5) * math.Pi / 64
		for x := range 128 {
			phi := (float64(x)+.5)*2*math.Pi/128 - math.Pi
			for _, c := range (vec{math.Cos(phi) * math.Sin(theta), math.Cos(theta), math.Sin(phi) * math.Sin(theta)}) {
				src = append(src, byte(math.Round(128+96*c)))
			}
			src = append(src, 129)
		}
	}
	m, err := Bake(src, 32)
	if err != nil {
		t.Fatal(err)
	}
	// Unit directions at the upper-left texel of an 8x8 face before
	// normalization. Check both the face order and orientation.
	const a = .875
	dirs := [6]vec{{1, a, a}, {-1, a, -a}, {-a, 1, -a}, {-a, -1, a}, {-a, a, 1}, {a, a, -1}}
	white := vec{1, 1, 1}
	for face, dir := range dirs {
		got := rgb(m.Irradiance[face])
		want := white.Add(dir.Normalize().Mul(.5))
		if got.Sub(want).Len() > .008 {
			t.Errorf("irradiance face %d: got %v, want %v", face, got, want)
		}
		previous := 1.
		for i, level := range m.Specular {
			// The vector length removes the different angular offsets of
			// the first texel of each mip.
			response := rgb(level[face]).Sub(white).Len()
			if response >= previous || (i == 0 && math.Abs(response-.75) > .005) || (i == 5 && math.Abs(response-.5) > .02) {
				t.Errorf("face %d mip %d response %v after %v", face, i, response, previous)
			}
			previous = response
		}
	}
}

func TestBakeRange(t *testing.T) {
	src := append([]byte(prefix+"-Y 1 +X 2\n"), bytes.Repeat([]byte{255, 255, 255, 255}, 2)...)
	for _, size := range []uint32{0, 1, 4, 7, 9, 127, 257, 512, ^uint32(0)} {
		if m, err := Bake(src, size); m != nil || err == nil {
			t.Fatalf("accepted size %d", size)
		}
	}
	m, err := Bake(src, 8)
	if err != nil {
		t.Fatal(err)
	}
	if got := binary.LittleEndian.Uint16(m.Irradiance[0]); got != 0x7bff {
		t.Fatalf("expected saturation to 65504, got %#x", got)
	}
}
