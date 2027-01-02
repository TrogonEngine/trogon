package surfaces

import (
	"math"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestSets(t *testing.T) {
	for _, kind := range Library {
		s, err := Generate(kind, 64)
		if err != nil {
			t.Fatal(err)
		}
		for _, tex := range []*gfx.TextureData{&s.Color, &s.Normal, &s.Packed} {
			if len(tex.Mips) != 7 || len(tex.Mips[6]) != 4 {
				t.Fatal(kind)
			}
		}
	}
}
func TestLightmap(t *testing.T) {
	m := gfx.MeshData{Format: gfx.MeshPosNormalUVTangentUV1Color, Indices: []uint32{0, 1, 2, 0, 2, 3}}
	for _, t := range []uv{{0, 0}, {1, 0}, {1, 1}, {0, 1}} {
		m.Vertices = append(m.Vertices, t[0], t[1], 0, 0, 0, 1, t[0], t[1], 1, 0, 0, 1, t[0], t[1], 1, 1, 1, 1)
	}
	s, err := Inspect(&m, true, 16, 16)
	if err != nil || s.TexelsPerMetre != 16 {
		t.Fatal(s, err)
	}
	fn := func(p, n vec) (vec, vec) { return p.Mul(2), n }
	a, err := BakeLightmap(&m, 16, fn)
	if err != nil {
		t.Fatal(err)
	}
	if a.Direction.Mips[0][2] != 255 || a.Energy.Mips[0][3] == 0 {
		t.Fatal("missing energy or direction")
	}
	m.Indices = append(m.Indices, 0, 1, 2)
	if _, err = BakeLightmap(&m, 16, fn); err == nil {
		t.Fatal("overlap accepted")
	}
}

// Under even light a filtered read is even up to the corners and the slanted
// edges of a chart, wherever they lie between the texels.
func TestLightmapGutter(t *testing.T) {
	const n = 32
	for _, lo := range []float32{8, 8.25, 8.5, 8.75} {
		for _, index := range [][]uint32{{0, 1, 2, 0, 2, 3}, {0, 1, 2}} {
			m := gfx.MeshData{Format: gfx.MeshPosNormalUVTangentUV1Color, Indices: index}
			for _, c := range []uv{{0, 0}, {1, 0}, {1, 1}, {0, 1}} {
				q := c.Mul(12).Add(uv{lo, lo}).Mul(1. / n)
				m.Vertices = append(m.Vertices, c[0], c[1], 0, 0, 0, 1, c[0], c[1], 1, 0, 0, 1, q[0], q[1], 1, 1, 1, 1)
			}
			l, err := BakeLightmap(&m, n, func(_, _ vec) (vec, vec) { return vec{1, 1, 1}, vec{0, 0, 1} })
			if err != nil {
				t.Fatal(err)
			}
			read := func(pix []byte, x, y float64, c int) float64 {
				i, j := int(x), int(y)
				f, g := x-float64(i), y-float64(j)
				p := func(i, j int) float64 { return float64(pix[4*(j*n+i)+c]) / 255 }
				return (1-g)*((1-f)*p(i, j)+f*p(i+1, j)) + g*((1-f)*p(i, j+1)+f*p(i+1, j+1))
			}
			for a := range 97 {
				for b := range 97 {
					if len(index) == 3 && b > a {
						continue
					}
					x, y := float64(lo)+float64(a)/8-.5, float64(lo)+float64(b)/8-.5
					light := read(l.Energy.Mips[0], x, y, 0) * read(l.Energy.Mips[0], x, y, 3) * 8
					if up := read(l.Direction.Mips[0], x, y, 2); math.Abs(light-1) > .02 || up < .98 {
						t.Fatalf("chart from %v with %d corners: light %.3f and direction %.3f at %v, %v", lo, len(index), light, up, x, y)
					}
				}
			}
		}
	}
}

func TestPatchBend(t *testing.T) {
	b := Brush{Radius: 1, MinScale: 1, MaxScale: 1, Seed: 7, Count: 4}
	v := gfx.Instance{}
	v.Transform[0], v.Transform[5], v.Transform[10], v.Transform[15] = 1, 1, 1, 1
	patch, err := b.Scatter(v, func(x, z float32) (float32, bool) { return 2, true })
	if err != nil || len(patch) != 4 {
		t.Fatal(err)
	}
	var p gfx.FramePacket
	AppendGrass(&p, patch, []uv{{patch[0].Transform[12], patch[0].Transform[14]}}, .2)
	if p.Instances[0].Transform[5] > .21 || patch[0].Transform[5] != 1 || p.Instances[0].Transform[13] != 2 {
		t.Fatal("bad blade transform")
	}
}

func TestSquareTextureOddSizes(t *testing.T) {
	const width = 617
	tex, err := SquareTexture("panel", width, make([]byte, 4*width*width), true)
	if err != nil {
		t.Fatal(err)
	}
	if len(tex.Mips) != int(gfx.MipCount(width, width)) {
		t.Fatal("incomplete mip chain")
	}
	for i, m := range tex.Mips {
		if uint64(len(m)) != gfx.LevelBytes(tex.Format, width, width, uint32(i)) {
			t.Fatalf("bad level %d", i)
		}
	}
	last := make([]byte, 3*3*4)
	last[len(last)-1] = 225
	small, err := SquareTexture("edge", 3, last, false)
	if err != nil || small.Mips[1][3] != 25 {
		t.Fatal("dropped trailing texel", err)
	}
	if _, err = SquareTexture("invalid", 2, last, true); err == nil {
		t.Fatal("accepted malformed texture")
	}
}
