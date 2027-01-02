package render

import (
	"math"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// trailMap reads the map back: the height and how broken the ground is, by
// place in the packet's coordinates.
func trailMap(t testing.TB, r *Renderer) func(x, z float64) (height, broken float32) {
	t.Helper()
	m := &r.trails
	data := make([]byte, m.side*m.side*8)
	if err := r.dev.(gfx.BufferReader).ReadBuffer(r.shared.ltc, uint64(m.offset)*16, data); err != nil {
		t.Fatal(err)
	}
	words := wordsOf(data)
	cell, first, origin := m.cell(), m.first, m.origin
	return func(x, z float64) (float32, float32) {
		cx, cz := int64(math.Floor((x+origin[0])/cell)), int64(math.Floor((z+origin[2])/cell))
		if cx < first[0] || cz < first[1] || cx >= first[0]+int64(m.side) || cz >= first[1]+int64(m.side) {
			return 0, 0
		}
		n := int64(m.side - 1)
		i := 2 * ((cz&n)*int64(m.side) + cx&n)
		return math.Float32frombits(words[i]), float32(words[i+1]&0xffff) / 65535
	}
}

func trailStage(t *testing.T) (*stage, func(func(p *gfx.FramePacket))) {
	t.Helper()
	s := newStage(t, 64, 64, Config{TrailGrid: 512, DisableRayTracing: true})
	needsCompute(t, s.r)
	return s, func(fill func(p *gfx.FramePacket)) {
		t.Helper()
		s.p.TrailStamps = s.p.TrailStamps[:0]
		fill(s.p)
		s.draw()
	}
}

func TestTrailsPress(t *testing.T) {
	s, draw := trailStage(t)
	ball := gfx.TrailStamp{Serial: 1, From: mgl32.Vec3{-2, 0, 0}, To: mgl32.Vec3{2, 0, 0}, Half: mgl32.Vec2{.3}, Depth: .1, Rim: .03, Wall: 1}
	foot := gfx.TrailStamp{Serial: 2, Shape: gfx.TrailFoot, From: mgl32.Vec3{0, 0, 3}, To: mgl32.Vec3{0, 0, 3}, Heading: math.Pi / 2, Half: mgl32.Vec2{.06, .16}, Depth: .05}
	field := gfx.TrailField{Size: 12}
	draw(func(p *gfx.FramePacket) { p.Trails, p.TrailStamps = field, append(p.TrailStamps, ball, foot) })
	at := trailMap(t, s.r)
	for x := -1.8; x < 1.9; x += .1 {
		if h, b := at(x, 0); h > -.09 || h < -.11 || b < .99 {
			t.Fatalf("the furrow is %v deep and %v broken at %v", h, b, x)
		}
	}
	var rim float32
	for z := .2; z < .4; z += .02 {
		h, _ := at(0, z)
		rim = max(rim, h)
	}
	if rim < .015 || rim > .05 {
		t.Errorf("the rim is %v high", rim)
	}
	// Turned by a quarter, the foot lies along X.
	if h, _ := at(-.12, 3); h > -.03 {
		t.Errorf("the toes are %v deep", h)
	}
	// The heel lies on the other side of the waist, where the
	// signed distance in the Gaussian is negative.
	if h, b := at(.11, 3); !(h < -.02 && b > .99) {
		t.Errorf("heel depth %v, broken fraction %v", h, b)
	}
	if h, _ := at(0, 3.12); h < 0 {
		t.Errorf("the foot is as wide as long: %v", h)
	}
	if h, b := at(3, -3); h != 0 || b != 0 {
		t.Errorf("untouched ground is %v, %v", h, b)
	}

	// The same stamps again change nothing. The square moves with the
	// camera, and with the origin, and the tracks stay where they are.
	version := s.r.trails.version
	draw(func(p *gfx.FramePacket) { p.TrailStamps = append(p.TrailStamps, ball, foot) })
	if s.r.trails.version != version {
		t.Error("stamps were used twice")
	}
	field.Center, field.Origin = mgl32.Vec3{-94, 0, 0}, [3]float64{100, 0, 0}
	draw(func(p *gfx.FramePacket) { p.Trails = field })
	at = trailMap(t, s.r)
	if h, _ := at(-99, 0); h > -.09 {
		t.Errorf("after a move the furrow is %v deep", h)
	}
	if h, _ := at(-101, 0); h != 0 {
		t.Errorf("a track outside the square is still there: %v", h)
	}
	field.Center = mgl32.Vec3{-100, 0, 0}
	draw(func(p *gfx.FramePacket) { p.Trails = field })
	if h, _ := trailMap(t, s.r)(-101, 0); h != 0 {
		t.Errorf("a forgotten track came back: %v", h)
	}
	field.Reset++
	draw(func(p *gfx.FramePacket) { p.Trails = field })
	if h, b := trailMap(t, s.r)(-99, 0); h != 0 || b != 0 {
		t.Errorf("after a reset the ground is %v, %v", h, b)
	}
}

// Snow and wind fill a track at the same pace in every frame rate.
func TestTrailsFill(t *testing.T) {
	var got [2]float32
	for i, rate := range [2]float64{60, 7} {
		s, draw := trailStage(t)
		field := gfx.TrailField{Size: 12, Fill: .01, Level: .1}
		for k := 0; float64(k)/rate <= 3; k++ {
			draw(func(p *gfx.FramePacket) {
				field.Seconds = float64(k) / rate
				p.Trails = field
				p.TrailStamps = append(p.TrailStamps, gfx.TrailStamp{Serial: 1, Half: mgl32.Vec2{.3}, Depth: .1, Wall: 1})
			})
		}
		got[i], _ = trailMap(t, s.r)(0, 0)
		if i == 0 {
			field.Seconds = 100
			draw(func(p *gfx.FramePacket) { p.Trails = field })
			if h, b := trailMap(t, s.r)(0, 0); h != 0 || b != 0 {
				t.Errorf("in the end the ground is %v, %v", h, b)
			}
		}
	}
	if got[0] < -.065 || got[0] > -.035 || mgl32.Abs(got[0]-got[1]) > .004 {
		t.Errorf("after three seconds the track is %v and %v deep", got[0], got[1])
	}
}

// Tiles come once each, and hold every stamp that reaches them in order.
func TestTrailTiles(t *testing.T) {
	f := &trailField{side: 512, size: 12, bounds: make([]trailBound, (512/trailBlock)*(512/trailBlock)), first: [2]int64{-256, -256}}
	var stamps []gfx.TrailStamp
	for i := range 50 {
		a := float32(i)
		stamps = append(stamps, gfx.TrailStamp{Serial: uint64(i + 1), From: mgl32.Vec3{a*.2 - 5, 0, 0}, To: mgl32.Vec3{a*.2 - 4.7, 0, a * .1}, Half: mgl32.Vec2{.2}, Depth: .1})
	}
	tiles, prints := f.bin(stamps)
	if len(prints) != 50 || tiles == 0 || tiles != len(f.order) {
		t.Fatalf("%d tiles and %d prints", tiles, len(prints))
	}
	seen := map[uint32]bool{}
	from := uint32(0)
	for i := range tiles {
		key, end := f.words[2*i], f.words[2*i+1]
		if seen[key] || end <= from {
			t.Fatalf("tile %x comes twice or is empty", key)
		}
		seen[key] = true
		list := f.words[2*tiles:][from:end]
		for k := 1; k < len(list); k++ {
			if list[k] <= list[k-1] {
				t.Fatalf("the stamps of a tile are out of order: %v", list)
			}
		}
		from = end
	}
	for _, s := range stamps {
		x, z := uint32((float64(s.To[0])+6)/f.cell()/trailTile), uint32((float64(s.To[2])+6)/f.cell()/trailTile)
		if x < 64 && z < 64 && !seen[z<<16|x] {
			t.Errorf("no tile for the stamp at %v", s.To)
		}
	}
	f.surround()
	if d := f.near(mgl32.Vec3{0, 0, 0}, .5); !within(d, .1*trailOverDepth, 1e-6) {
		t.Errorf("near a track the depth is %v", d)
	}
	if d := f.near(mgl32.Vec3{-4, 0, -5}, .5); d != 0 {
		t.Errorf("far from any track the depth is %v", d)
	}
	if n, _ := f.bin(stamps); n != 0 {
		t.Error("old stamps were sorted again")
	}
}

func TestTrailRecorder(t *testing.T) {
	for _, rate := range []float64{30, 144} {
		rec := &TrailRecorder{}
		p := &gfx.FramePacket{}
		for k := range int(4 * rate) {
			at := float64(k) / rate
			// A foot that rests for half a second and moves on by a metre.
			n, f := math.Floor(at), at-math.Floor(at)
			rec.Move(&TrailSource{ID: 1, Shape: gfx.TrailFoot, At: mgl32.Vec3{0, 0, float32(n + max(0, 2*f-1))}, Half: mgl32.Vec2{.05, .15}, Depth: .1}, at)
			rec.Move(&TrailSource{ID: 2, Shape: gfx.TrailBox, At: mgl32.Vec3{5, 0, float32(at)}, Half: mgl32.Vec2{.1, .1}, Depth: .1, Up: at > 1 && at < 2}, at)
		}
		rec.Fill(p)
		p.Trails.Size = 10
		if err := checkTrails(p); err != nil {
			t.Fatal(err)
		}
		feet, end, gaps := 0, float32(0), 0
		for _, s := range p.TrailStamps {
			if s.Shape == gfx.TrailFoot {
				feet++
				continue
			}
			if s.From[2] != end {
				gaps++
			}
			end = s.To[2]
		}
		if feet != 4 || gaps != 1 || end < 3.9 {
			t.Errorf("at %v a second: %d footprints, and %d gaps in a track to %v", rate, feet, gaps, end)
		}
	}
}

// Every stamp is in a packet, up to as many between two as a renderer presses
// in a frame.
func TestTrailRecorderMany(t *testing.T) {
	for _, c := range []struct{ sources, ticks, packets int }{{600, 1, 20}, {100, 6, 20}, {100, 40, 5}, {1, 0, 1}} {
		rec := &TrailRecorder{}
		p := &gfx.FramePacket{Trails: gfx.TrailField{Size: 10}}
		seen, tick := uint64(0), 0
		fill := func() {
			p.TrailStamps = p.TrailStamps[:0]
			rec.Fill(p)
			if err := checkTrails(p); err != nil {
				t.Fatal(err)
			}
			if n := len(p.TrailStamps); n > trailWaiting {
				t.Fatalf("%d stamps in a packet", n)
			}
			for _, s := range p.TrailStamps {
				if s.Serial > seen+1 {
					t.Fatalf("%d sources, %d ticks a packet: stamps %d to %d are in no packet", c.sources, c.ticks, seen+1, s.Serial-1)
				}
				seen = max(seen, s.Serial)
			}
		}
		for range c.packets {
			for range c.ticks {
				for id := range c.sources {
					rec.Move(&TrailSource{ID: uint64(id), At: mgl32.Vec3{float32(id), 0, float32(tick) * .1}, Half: mgl32.Vec2{.1}, Depth: .1}, float64(tick)/60)
				}
				tick++
			}
			fill()
		}
		fill()
		if want := uint64(c.sources * tick); seen != want {
			t.Errorf("%d sources, %d ticks a packet: the last stamp seen is %d of %d", c.sources, c.ticks, seen, want)
		}
		if n := len(p.TrailStamps); n != min(trailMemory, c.sources*tick) {
			t.Errorf("at rest a packet repeats %d stamps", n)
		}
	}
	// Nobody asks for the stamps, for example on a server.
	rec := &TrailRecorder{}
	for i := range 50000 {
		rec.Move(&TrailSource{At: mgl32.Vec3{0, 0, float32(i) * .1}, Half: mgl32.Vec2{.1}, Depth: .1}, float64(i)/60)
	}
	p := &gfx.FramePacket{}
	rec.Fill(p)
	if n := len(p.TrailStamps); n != trailWaiting || p.TrailStamps[n-1].Serial != 50000 || cap(rec.stamps) > 8*trailWaiting {
		t.Errorf("%d stamps are left, in room for %d", n, cap(rec.stamps))
	}
}

func TestTrailsAreDrawn(t *testing.T) {
	draw := func(relief, field, stamps bool, level float32) []uint8 {
		s := newStage(t, 192, 128, Config{TrailGrid: 512, DisableRayTracing: true})
		needsCompute(t, s.r)
		ground := s.mesh(sheetMesh(8, 8, 8, 8))
		mat, err := s.r.CreateMaterial(&gfx.MaterialDesc{Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{.6, .6, .6, 1}, Roughness: .9},
			Surface: &gfx.SurfaceGraph{Trail: &gfx.TrailSurface{Depth: .3, Relief: relief}}})
		if err != nil {
			t.Fatal(err)
		}
		s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{.9, -.45, 0}, Color: mgl32.Vec3{2, 2, 2}, Shadows: true, ShadowDistance: 20}
		s.p.Instances = []gfx.Instance{{Mesh: ground, Material: mat, Color: mgl32.Vec4{1, 1, 1, 1}, Transform: mgl32.Ident4()}}
		s.p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 2.4, 2.4}, mgl32.Vec3{}, mgl32.Vec3{0, 1, 0})
		if field {
			s.p.Trails = gfx.TrailField{Size: 12}
		}
		if stamps {
			s.p.TrailStamps = []gfx.TrailStamp{{Serial: 1, Shape: gfx.TrailBox, From: mgl32.Vec3{0, level, -2}, To: mgl32.Vec3{0, level, 2}, Half: mgl32.Vec2{.3, .2}, Depth: .25, Rim: .04}}
		}
		return s.draw().Pix
	}
	differ := func(a, b []uint8) (n int) {
		for i := 0; i < len(a); i += 4 {
			if max(a[i], b[i])-min(a[i], b[i]) > 6 {
				n++
			}
		}
		return n
	}
	none := draw(true, false, false, 0)
	if n := differ(none, draw(true, true, false, 0)); n != 0 {
		t.Errorf("a field without tracks changes %d pixels", n)
	}
	flat, deep := draw(false, true, true, 0), draw(true, true, true, 0)
	if n := differ(none, flat); n < 300 {
		t.Errorf("a track changes %d pixels", n)
	}
	// The wall of the furrow throws a shadow on its floor.
	dark := func(img []uint8) (n int) {
		for i := 0; i < len(img); i += 4 {
			if img[i] < 60 {
				n++
			}
		}
		return n
	}
	if a, b := dark(flat), dark(deep); b < a+300 {
		t.Errorf("%d dark pixels with relief, %d without", b, a)
	}
	if n := differ(none, draw(true, true, true, 5)); n != 0 {
		t.Errorf("a track five metres above changes %d pixels", n)
	}
}

func TestTrailsRefuse(t *testing.T) {
	good := gfx.TrailStamp{Serial: 4, Half: mgl32.Vec2{.1, .1}, Depth: .1}
	for name, change := range map[string]func(f *gfx.TrailField, s *gfx.TrailStamp){
		"size":   func(f *gfx.TrailField, _ *gfx.TrailStamp) { f.Size = -1 },
		"nan":    func(f *gfx.TrailField, _ *gfx.TrailStamp) { f.Center[0] = float32(math.NaN()) },
		"serial": func(_ *gfx.TrailField, s *gfx.TrailStamp) { s.Serial = 0 },
		"depth":  func(_ *gfx.TrailField, s *gfx.TrailStamp) { s.Depth = 0 },
		"width":  func(_ *gfx.TrailField, s *gfx.TrailStamp) { s.Half[0] = float32(math.Inf(1)) },
		"shape":  func(_ *gfx.TrailField, s *gfx.TrailStamp) { s.Shape = 9 },
	} {
		p := &gfx.FramePacket{Trails: gfx.TrailField{Size: 10}, TrailStamps: []gfx.TrailStamp{good}}
		if err := checkTrails(p); err != nil {
			t.Fatal(err)
		}
		if change(&p.Trails, &p.TrailStamps[0]); checkTrails(p) == nil {
			t.Errorf("a wrong %s is accepted", name)
		}
	}
}

// The rims of a track sink slowly under falling snow. They stay visible, and
// go on sinking, after the track itself is full.
func TestTrailRimSinks(t *testing.T) {
	for _, blocks := range []int{0, 1024} {
		s := newStage(t, 64, 64, Config{TrailGrid: 512, TrailCacheBlocks: blocks, DisableRayTracing: true})
		needsCompute(t, s.r)
		field := gfx.TrailField{Size: 12, Fill: .01}
		rim := func() (height, bound float32) {
			s.p.Trails = field
			s.draw()
			at := trailMap(t, s.r)
			for x := -1.8; x < 1.8; x += .02 {
				for z := .2; z < .6; z += .02 {
					h, _ := at(x, z)
					height = max(height, h)
				}
			}
			return height, s.r.trails.near(mgl32.Vec3{0, 0, .35}, .1)
		}
		s.p.TrailStamps = []gfx.TrailStamp{{Serial: 1, From: mgl32.Vec3{-2, 0, 0}, To: mgl32.Vec3{2, 0, 0}, Half: mgl32.Vec2{.3}, Depth: .05, Rim: .05, Wall: 1}}
		first, _ := rim()
		if blocks > 0 {
			// The snow also falls while the block is in the archive.
			field.Center[0] = 100
			field.Seconds = 6
			rim()
			field.Center[0] = 0
		}
		for _, at := range []float64{6.5, 10, 14} {
			field.Seconds = at
			h, bound := rim()
			if want := first - .0025*float32(at); !within(h, want, .001) || bound < h {
				t.Errorf("%d blocks: after %v s the rim is %v high within %v, want %v", blocks, at, h, bound, want)
			}
		}
		field.Seconds = 60
		if h, bound := rim(); h != 0 || bound != 0 {
			t.Errorf("%d blocks: in the end the rim is %v high within %v", blocks, h, bound)
		}
	}
}

// The broken ground of a shallow print outlasts its relief. Snow hides it too,
// and it does not stay in the map.
func TestTrailShallowFills(t *testing.T) {
	s, draw := trailStage(t)
	field := gfx.TrailField{Size: 12, Fill: .01}
	for _, c := range []struct{ at, broken float64 }{{0, 1}, {1, .5}, {1.5, .25}, {3, 0}} {
		draw(func(p *gfx.FramePacket) {
			field.Seconds = c.at
			p.Trails = field
			p.TrailStamps = append(p.TrailStamps, gfx.TrailStamp{Serial: 1, Half: mgl32.Vec2{.3}, Depth: .005, Wall: 1})
		})
		_, b := trailMap(t, s.r)(0, 0)
		marked := slices.ContainsFunc(s.r.trails.bounds, func(b trailBound) bool { return b != trailBound{} })
		if !within(b, float32(c.broken), .01) || marked != (c.broken > 0) {
			t.Errorf("after %v s the ground is %v broken, want %v, and marked: %v", c.at, b, c.broken, marked)
		}
	}
}

// A new recorder counts from 1 again, on a renderer that has seen more.
func TestTrailRecorderAnew(t *testing.T) {
	s, draw := trailStage(t)
	for level := range uint32(2) {
		var rec TrailRecorder
		for i := range 20 {
			at := float64(i) / 60
			rec.Move(&TrailSource{ID: 1, At: mgl32.Vec3{float32(i) * .1, 0, 0}, Half: mgl32.Vec2{.2}, Depth: .1}, at)
			draw(func(p *gfx.FramePacket) {
				p.Trails = gfx.TrailField{Size: 12, Seconds: at, Reset: level}
				rec.Fill(p)
			})
		}
		if h, _ := trailMap(t, s.r)(1, 0); h > -.09 {
			t.Errorf("in level %d the track is %v deep", level, h)
		}
		version := s.r.trails.version
		draw(rec.Fill)
		if s.r.trails.version != version {
			t.Errorf("in level %d stamps were used twice", level)
		}
	}
}

func TestTrailStreaming(t *testing.T) {
	s := newStage(t, 64, 64, Config{TrailGrid: 128, TrailCacheBlocks: 32, DisableRayTracing: true})
	needsCompute(t, s.r)
	field := gfx.TrailField{Size: 8, Fill: .01}
	visit := func(at float64, seconds float64, serial uint64, depth float32) float32 {
		t.Helper()
		field.Origin[0] = at
		field.Seconds = seconds
		s.p.Trails = field
		s.p.TrailStamps = nil
		if serial > 0 {
			s.p.TrailStamps = []gfx.TrailStamp{{Serial: serial, From: mgl32.Vec3{-.5, 0, 0}, To: mgl32.Vec3{.5, 0, 0}, Half: mgl32.Vec2{.2}, Depth: depth, Wall: 2}}
		}
		s.draw()
		h, _ := trailMap(t, s.r)(0, 0)
		return h
	}
	a := visit(0, 0, 1, .12)
	b := visit(80000, 1, 2, .08)
	field.Level = .1
	noLeak := visit(-100000, 2, 0, 0)
	restored := visit(0, 3, 0, 0)
	other := visit(80000, 4, 0, 0)
	t.Logf("before %.5f %.5f, empty %.5f, restored %.5f %.5f", a, b, noLeak, restored, other)
	decay := func(h float32, n int) float32 {
		for range n {
			h = h*float32(math.Exp(-.1)) + .01
		}
		return h
	}
	if !(a < -.1 && b < -.06 && noLeak == 0 && within(restored, decay(a+.01, 2), .0001) && within(other, decay(b, 3), .0001)) {
		t.Error("streaming changed track depth or weather")
	}
	field.Reset++
	if visit(0, 5, 0, 0) != 0 || visit(80000, 6, 0, 0) != 0 {
		t.Error("reset retained cached tracks")
	}
}
