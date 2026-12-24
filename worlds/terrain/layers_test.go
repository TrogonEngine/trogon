package terrain

import (
	"bytes"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/procedural"
	"github.com/trogonengine/trogon/worlds"
)

func TestGroundStrokes(t *testing.T) {
	w, err := worlds.New(worlds.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	win, err := w.Window(42, 16)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = win.Move(t.Context(), square(0, 0, 1), 0); err != nil {
		t.Fatal(err)
	}
	g := CoastalGround()
	g.Strokes = []Paint{{From: mgl32.Vec2{14, 7}, To: mgl32.Vec2{18, 7}, Radius: 1, Opacity: 1, Layer: 7}}
	if err := g.check(); err != nil {
		t.Fatal(err)
	}
	c := procedural.Cell{X: 1}
	p, _ := win.Patch(procedural.Cell{})
	q, _ := win.Patch(c)
	a, b := g.maps(p, procedural.Cell{}, 16, 42), g.maps(q, c, 16, 42)
	for i := range a {
		n := int(a[i].Width)
		if n != 144 || len(a[i].Mips) != 4 {
			t.Fatal("wrong size")
		}
		for j := 1; j < n-1; j++ {
			k := 4 * (n*j + 128 + 4)
			l := 4 * (n*j + 4)
			if !bytes.Equal(a[i].Mips[0][k:k+32], b[i].Mips[0][l:l+32]) {
				t.Fatalf("map %d seam at %d", i, j)
			}
		}
	}
	g.Strokes[0].Layer = 8
	if g.check() == nil {
		t.Fatal("invalid stroke")
	}
}

func TestLiveTracks(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Ground = CoastalGround()
	cfg.Ground.Density = 4
	g := newRig(t, cfg, parts{render: true})
	g.terrain(terrainID, small())
	g.settle()
	before, _ := g.drawn(16)
	p := procedural.Cell{}
	if before[p].Material == 0 {
		t.Fatal("no origin patch")
	}
	s := Paint{From: mgl32.Vec2{3, 5}, To: mgl32.Vec2{9, 5}, Radius: .4, Opacity: 1, Layer: 6}
	if err := g.p.PaintGround(s); err != nil {
		t.Fatal(err)
	}
	g.settle()
	after, _ := g.drawn(16)
	if after[p].Material == before[p].Material || len(g.r.textures) != 3*len(after) || g.p.GroundStrokes()[0] != s {
		t.Fatal("missing paint or stale textures")
	}
	m := g.mapOf()
	h, _ := m.Height(0, 0)
	src := gfx.MeshData{Format: gfx.MeshPosNormalUVTangent, Vertices: make([]float32, 24)}
	src.Vertices[1], src.Vertices[13] = h, h+1
	out, err := m.BlendGround(src, mgl32.Ident4(), .25)
	if err != nil || len(out.Vertices) != 36 || out.Vertices[14] >= 1 || out.Vertices[32] != 1 {
		t.Fatal("blend", err)
	}
}
