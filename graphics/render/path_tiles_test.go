package render

import (
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestPathLayout(t *testing.T) {
	for _, c := range []struct {
		w, h  uint32
		limit uint64
		want  uint32
	}{
		{1920, 1080, 256 << 20, 1}, {3840, 2160, 256 << 20, 5}, {3840, 2160, 128 << 20, 12},
		{7680, 4320, 256 << 20, 24}, {128, 347, pathBytes(128, 191), 3},
		{7680, 4320, 8 << 20, 0}, {128, 65536, 256 << 20, 0}, {0, 500, 256 << 20, 0},
	} {
		n, rows := pathLayout(c.w, c.h, c.limit, pathPixelBytes)
		if n != c.want {
			t.Errorf("%dx%d at %d: %d tiles of %d rows, want %d", c.w, c.h, c.limit, n, rows, c.want)
		}
		var y uint32
		for i := range n {
			tile := pathBand(i, n, rows, c.h)
			if tile.first != y || tile.end <= y || tile.top+rows > c.h || pathBytes(c.w, rows) > c.limit ||
				(i != 0 && tile.first < tile.top+pathGuard) || (i+1 < n && tile.top+rows < tile.end+pathGuard) {
				t.Fatalf("invalid tile %d/%d %+v", i, n, tile)
			}
			y = tile.end
		}
		if n > 0 && y != c.h {
			t.Fatal("incomplete coverage", y)
		}
	}
}

// Use the same sample indices with and without a binding limit. The
// boundaries cut through glossy objects and a lit wall.
func TestPathTileSeams(t *testing.T) {
	const w, h = 192, 352
	s := causticStage(t, w, h, Config{})
	pathRoom(s)
	limit := s.r.limits.MaxStorageBufferBindingSize
	for _, neural := range []bool{false, true} {
		s.p.Environment.LightTracing = gfx.LightTracing{Mode: gfx.TracedFull, Bounces: 2, Neural: neural}
		s.r.limits.MaxStorageBufferBindingSize = limit
		s.traced(gfx.TracedFull, 2)
		shot := func(rows uint32) ([]mgl32.Vec3, []mgl32.Vec3) {
			view := &s.r.views[0]
			view.path.free(s.r)
			s.r.limits.MaxStorageBufferBindingSize = min(limit, pathBytes(view.bw, rows))
			s.r.stats.Frames = 200
			s.p.Views[0].Lens.Cut = true
			first := s.settle(1)
			s.p.Views[0].Lens.Cut = false
			img, err := s.r.CaptureTracedLight(s.p, true)
			if err != nil {
				t.Fatal(err)
			}
			if s.r.LightTracingActive(0) != gfx.TracedFull {
				t.Fatal("lost full tracing")
			}
			capture := make([]mgl32.Vec3, w*h)
			for i := range capture {
				capture[i] = img.Surface[i].Shade(&img.Light[i])
			}
			return first, capture
		}
		full, ref := shot(s.r.views[0].bh)
		if len(s.r.views[0].path.tiles) != 1 {
			t.Fatal("control already tiled")
		}
		tiled, got := shot(192)
		tiles := s.r.views[0].path.tiles
		if len(tiles) < 2 {
			t.Fatal("binding limit ignored")
		}
		for _, tile := range tiles[1:] {
			a, b := int(tile.first-5)*w, int(tile.first+5)*w
			gap, _, energy := blockError(tiled[a:b], full[a:b], w, 10, 1)
			hist, _, _ := blockError(got[a:b], ref[a:b], w, 10, 1)
			t.Logf("neural %v row %d, relative errors %.6g resolved, %.6g accumulated capture", neural, tile.first, gap, hist)
			if !(gap < 0.0001 && hist < 0.0002 && energy.Len() > 1) {
				t.Error("tile seam")
			}
		}
	}
}

func TestPathTiles4K(t *testing.T) {
	if os.Getenv("TROGON_TEST_4K") == "" {
		t.Skip("set TROGON_TEST_4K for the high memory 4K test")
	}
	s := causticStage(t, 3840, 2160, Config{})
	s.r.limits.MaxStorageBufferBindingSize = min(s.r.limits.MaxStorageBufferBindingSize, 256<<20)
	s.looksDown(4)
	s.put(shapes.CubeMesh(), matte(.7), mgl32.Vec3{}, mgl32.Vec3{5, .1, 5})
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, 0}, Color: mgl32.Vec3{2, 2, 2}}
	s.p.Environment.LightTracing = gfx.LightTracing{Mode: gfx.TracedFull, Bounces: 1}
	s.finish()
	s.p.Frame++
	s.finish()
	v := &s.r.views[0]
	if s.r.LightTracingActive(0) != gfx.TracedFull || v.w != 3840 || v.h != 2160 || len(v.path.tiles) < 2 {
		t.Fatalf("%dx%d, %d tiles, mode %v", v.w, v.h, len(v.path.tiles), s.r.LightTracingActive(0))
	}
	px := s.hdr()
	for _, tile := range v.path.tiles {
		if pathBytes(v.bw, tile.rows) > 256<<20 {
			t.Fatal("binding too large")
		}
		y := min(tile.first, v.h-1)
		lum := px[y*v.w+v.w/2][0]
		t.Logf("4K tile [%d,%d), %d bytes, red %.5f", tile.first, tile.end, pathBytes(v.bw, tile.rows), lum)
		if !(lum > .1 && math.Abs(float64(lum-px[v.w/2][0])) < .01) {
			t.Error("missing or discontinuous lighting")
		}
	}
}
