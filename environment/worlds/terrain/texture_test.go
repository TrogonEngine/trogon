package terrain

import (
	"bytes"
	"math/rand/v2"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds"
)

// texelByTexel is groundTexture without anything shared between texels.
func texelByTexel(c *Config, p *worlds.Patch, cell procedural.Cell, size int32, seed uint64) (mips [][]byte) {
	n := textureSize(size)
	x0, z0 := cell.X*size*texelsPerMetre-border, cell.Z*size*texelsPerMetre-border
	lin := make([]mgl32.Vec3, n*n)
	for j := range n {
		z, v := (z0+j)>>2, (float32((z0+j)&3)+0.5)/texelsPerMetre
		for i := range n {
			x, u := (x0+i)>>2, (float32((x0+i)&3)+0.5)/texelsPerMetre
			_, b00 := p.At(x, z)
			_, b10 := p.At(x+1, z)
			_, b01 := p.At(x, z+1)
			_, b11 := p.At(x+1, z+1)
			col := c.Colors[b00]
			if b00 != b10 || b00 != b01 || b00 != b11 {
				col = col.Mul((1 - u) * (1 - v)).Add(c.Colors[b10].Mul(u * (1 - v))).
					Add(c.Colors[b01].Mul((1 - u) * v)).Add(c.Colors[b11].Mul(u * v))
			}
			spot := spots(seed, x0+i, z0+j)
			lin[j*n+i] = col.Mul(1 + c.Variation*spot)
		}
	}
	for w := n; ; w /= 2 {
		level := make([]byte, 0, 4*w*w)
		for _, c := range lin[:w*w] {
			for _, x := range c {
				level = append(level, srgb[int(min(max(x, 0), 1)*4095+0.5)])
			}
			level = append(level, 255)
		}
		mips = append(mips, level)
		if len(mips) == mipLevels {
			return mips
		}
		h := w / 2
		for j := range h {
			for i := range h {
				a, b := lin[2*j*w+2*i:], lin[(2*j+1)*w+2*i:]
				lin[j*h+i] = a[0].Add(a[1]).Add(b[0]).Add(b[1]).Mul(0.25)
			}
		}
	}
}

func texturePatch(tb testing.TB, seed uint64, size int32, c procedural.Cell) *worlds.Patch {
	tb.Helper()
	t, err := worlds.New(worlds.DefaultConfig())
	if err != nil {
		tb.Fatal(err)
	}
	w, err := t.Window(seed, size)
	if err != nil {
		tb.Fatal(err)
	}
	if _, err := w.Move(tb.Context(), []procedural.Cell{c}, 1); err != nil {
		tb.Fatal(err)
	}
	p, _ := w.Patch(c)
	return p
}

func TestGroundTextureMatchesTexelByTexel(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	cfg := DefaultConfig()
	for i := range 60 {
		// Sizes mixed, as the scratch buffer passes from one to the next.
		size, seed := int32(2)<<rng.IntN(5), rng.Uint64()
		reach := int32(4)
		if i%4 == 0 {
			reach = 1 << 22 / size
		}
		c := procedural.Cell{X: rng.Int32N(2*reach) - reach, Z: rng.Int32N(2*reach) - reach}
		cfg.Variation = []float32{0, 0.25, 1, rng.Float32()}[i%4]
		for k := range cfg.Colors {
			cfg.Colors[k] = mgl32.Vec3{rng.Float32(), float32(k & 1), rng.Float32()}
		}
		p := texturePatch(t, seed, size, c)
		got, want := cfg.groundTexture(p, c, size, seed), texelByTexel(&cfg, p, c, size, seed)
		if len(got.Mips) != len(want) {
			t.Fatalf("%d levels, want %d", len(got.Mips), len(want))
		}
		for l := range want {
			if !bytes.Equal(got.Mips[l], want[l]) {
				t.Fatalf("seed %d, size %d, patch %v: level %d differs", seed, size, c, l)
			}
		}
	}
}

func BenchmarkGroundTexture(b *testing.B) {
	cfg, c := DefaultConfig(), procedural.Cell{X: 1, Z: -2}
	p := texturePatch(b, 42, 32, c)
	b.ReportAllocs()
	for b.Loop() {
		cfg.groundTexture(p, c, 32, 42)
	}
}
