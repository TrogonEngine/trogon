package terrain

import (
	"bytes"
	"image/color"
	"math"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestProjectedChannelBits(t *testing.T) {
	for i, got := range linearSRGB {
		x := float64(i) / 255
		want := float32(x / 12.92)
		if x > .04045 {
			want = float32(math.Pow((x+.055)/1.055, 2.4))
		}
		if math.Float32bits(got) != math.Float32bits(want) {
			t.Fatalf("sRGB %d got %v, want %v", i, got, want)
		}
	}
}

func BenchmarkBlendProjected(b *testing.B) {
	const n = 16384
	mesh := gfx.MeshData{Format: gfx.MeshPosNormalUVTangent, Vertices: make([]float32, n*gfx.MeshFullVertexFloats)}
	for i := range n {
		mesh.Vertices[i*gfx.MeshFullVertexFloats] = float32(i % 256)
	}
	sample := func(x, z float32) (color.NRGBA, float32, bool) {
		v := uint8(x)
		return color.NRGBA{R: v, G: 255 - v, B: v ^ 127, A: 255}, 0, true
	}
	b.ReportAllocs()
	for b.Loop() {
		dst, err := BlendProjected(mesh, mgl32.Ident4(), 1, sample)
		if err != nil || len(dst.Vertices) != n*gfx.MeshExtraVertexFloats {
			b.Fatalf("blend returned %d floats, err %v", len(dst.Vertices), err)
		}
	}
}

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

// Wheels that leave tracks in more patches than a frame uploads hold back
// neither the rest of the ground nor each other's tracks.
func TestLiveTracksLeaveRoomForGround(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Ground = CoastalGround()
	cfg.Ground.Density, cfg.Uploads = 4, 2
	g := newRig(t, cfg, parts{render: true})
	g.terrain(terrainID, small())
	g.scene.eye = mgl32.Vec3{8, 5, 8}
	g.frame()
	wheels := square(1, 1, 1)
	drive := func(f int) {
		t.Helper()
		g.store.Touch()
		for _, c := range wheels {
			x, z := float32(c.X*16)+8+float32(f%20)*.05, float32(c.Z*16)+8
			if err := g.p.PaintGround(Paint{From: mgl32.Vec2{x, z}, To: mgl32.Vec2{x + .05, z}, Radius: .2, Opacity: 1, Layer: 5}); err != nil {
				t.Fatal(err)
			}
		}
		g.frame()
	}
	frames := 0
	for ; len(g.p.draw.shown) < 109; frames++ {
		if frames == 109 {
			t.Fatalf("%d of 109 patches drawn after %d frames", len(g.p.draw.shown), frames)
		}
		drive(frames)
	}
	before, _ := g.drawn(16)
	uploads := g.p.Uploads()
	for f := range len(wheels) {
		drive(frames + f)
	}
	after, _ := g.drawn(16)
	for _, c := range wheels {
		if before[c].Material == after[c].Material {
			t.Errorf("no tracks in %v", c)
		}
		if before[c].Mesh != after[c].Mesh {
			t.Errorf("tracks changed the mesh of %v", c)
		}
	}
	if g.p.Uploads() == uploads {
		t.Error("a window that draws on demand does not learn of the tracks")
	}
	// The ground follows the camera all the while.
	for f := range 60 {
		g.scene.eye[0]++
		drive(frames + f)
		at := procedural.Cell{X: int32(g.scene.eye[0]) / 16}
		if ground, _ := g.drawn(16); ground[at].Mesh == 0 {
			t.Fatalf("no ground under the camera in %v", at)
		}
	}
	g.settle()
	if n := len(g.p.draw.stale); n != 0 {
		t.Errorf("%d patches lack their tracks", n)
	}
}

// A track costs what it covers: half a minute of driving in one patch must
// not make each new piece of track wait for all the others.
func TestGroundStrokeCost(t *testing.T) {
	w, err := worlds.New(worlds.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	win, err := w.Window(42, 32)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = win.Move(t.Context(), square(0, 0, 0), 0); err != nil {
		t.Fatal(err)
	}
	p, _ := win.Patch(procedural.Cell{})
	g := CoastalGround()
	bake := func() time.Duration {
		best := time.Hour
		for range 3 {
			start := time.Now()
			g.maps(p, procedural.Cell{}, 32, 42)
			best = min(best, time.Since(start))
		}
		return best
	}
	bare := bake()
	for i := range 1800 {
		x := 2 + float32(i%280)*.1
		g.Strokes = append(g.Strokes, Paint{From: mgl32.Vec2{x, 5}, To: mgl32.Vec2{x + .1, 5}, Radius: .2, Opacity: 1, Layer: 5})
	}
	// Testing every texel against every stroke takes several hundred times
	// as long as the bare ground.
	if tracks := bake(); tracks > 25*bare {
		t.Errorf("%d strokes take %v, the bare ground %v", len(g.Strokes), tracks, bare)
	}
}
