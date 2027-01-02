package render

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestPixelGIOwners(t *testing.T) {
	var stream motionStream
	stream.last = map[uint64]motionPose{2: {owner: 2}, 5: {owner: 5}}
	stream.begin()
	seen := map[uint16]bool{2: true, 5: true}
	for range 2045 {
		id := stream.owner(0)
		if id == 0 || id >= 2048 || seen[id] {
			t.Fatal("owner collision", id)
		}
		seen[id] = true
	}
	if stream.owner(0) != 2048 || stream.owner(2) != 2 || stream.owner(2048) != 2048 {
		t.Fatal("saturated key pool")
	}
}

// Carry identical coplanar receivers between red and blue alcoves. One
// moves rigidly, the other through vertex morphs in a stationary model.
func TestPixelGIMotion(t *testing.T) {
	const w = 96
	s := causticStage(t, w, w, Config{PixelGI: true})
	s.looksDown(3)
	p := s.p
	dev := s.r.dev
	s.r.dev = readableStorage{dev}
	defer func() { s.r.dev = dev }()
	reader := dev.(gfx.BufferReader)
	for i, x := range []float32{-1.18, 1.18} {
		m := matte(0)
		m.Emissive[2*i] = 5
		s.put(shapes.CubeMesh(), m, mgl32.Vec3{x, 1.2, 0}, mgl32.Vec3{.04, 1.25, 2})
	}
	s.put(shapes.CubeMesh(), matte(0), mgl32.Vec3{0, 1.2, 0}, mgl32.Vec3{.04, 1.25, 3})
	const side, half = float32(.56), float32(.32)
	position := func(x float32) mgl32.Mat4 { return mgl32.Translate3D(x, 0, 0).Mul4(mgl32.Scale3D(half, 1, .42)) }
	quad := shapes.QuadMesh()
	quad.Morphs = []gfx.MorphTarget{{Vertices: []uint32{0, 1, 2, 3}, Position: [][3]float32{{1, 0, 0}, {1, 0, 0}, {1, 0, 0}, {1, 0, 0}}}}
	receiver := gfx.Instance{Mesh: s.mesh(quad), Color: mgl32.Vec4{1, 1, 1, 1}, Material: s.surface(matte(.9)), MotionID: 514, Transform: position(-side)}
	p.Instances = append(p.Instances, receiver)
	receiver.MotionID = 802
	receiver.Transform = position(side)
	receiver.Morphs.Count = 1
	// Start in the deformed variant so shader compilation cannot interrupt
	// the two consecutive frames measured below.
	p.Morphs = []gfx.MorphWeight{{Weight: .01}}
	p.Instances = append(p.Instances, receiver)
	history := func() []byte {
		t.Helper()
		g := &s.r.views[0].indirect
		if !g.on || !g.moving || g.header[5*4] == 0 {
			t.Fatal("missing GI or motion history", g.on, g.moving, g.header[5*4], g.last.frame)
		}
		cells := int(binary.LittleEndian.Uint32(g.header[7*4:]))
		out := make([]byte, cells*16)
		if err := reader.ReadBuffer(g.buf, uint64(pixelGIHeader+4*cells*(8+4*int(g.flip))), out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	read := func(b []byte, i int) (uint16, float32) {
		extra := math.Float32frombits(binary.LittleEndian.Uint32(b[i*16+12:]))
		key := uint16(extra / 64)
		return key, extra - 64*float32(key)
	}
	img := s.settle(36)
	left, right := s.floorPixel(-side, 0), s.floorPixel(side, 0)
	colors := func(img []mgl32.Vec3) (mgl32.Vec3, mgl32.Vec3) {
		return around(img, left, w, 6), around(img, right, w, 6)
	}
	a, b := colors(img)
	t.Log("settled", a, b)
	if !(a[0] > .1 && b[2] > .1 && a[2] < .01 && b[0] < .01) {
		t.Fatal("invalid alcoves")
	}
	before := history()
	// Shift exactly one cell to expose a new column at each leading edge.
	delta := float32(12) / (w * p.Views[0].Proj[0])
	p.Instances[3].Transform = position(-side - delta)
	p.Morphs[0].Weight += delta / half
	s.settle(1)
	after := history()
	verify := func(id uint64, sign int) {
		key := s.r.motion.last[id].owner
		fresh, kept := 0, 0
		for i := w / 2; i < len(after)/16-w/2; i++ {
			owner, age := read(after, i)
			old, _ := read(before, i)
			from, _ := read(before, i-sign)
			if owner == key && old != key && from == key {
				fresh++
				if age > 2 {
					kept++
				}
			}
		}
		t.Logf("receiver %d carried %d of %d newly covered cells", id, kept, fresh)
		if fresh < 8 || kept*2 < fresh {
			t.Error("moving edge lost history", id)
		}
	}
	verify(514, -1)
	verify(802, 1)
	// Exchange their places and reorder the packet. Reusing thirty frames
	// of illumination on the opposite side would paint the wrong colour.
	p.Instances[3].Transform = position(side)
	p.Morphs[0].Weight = -2 * side / half
	p.Instances[3], p.Instances[4] = p.Instances[4], p.Instances[3]
	a, b = colors(s.settle(1))
	t.Log("after crossing", a, b)
	if !(a[0] > .05 && b[2] > .05 && a[2] < .08*a[0] && b[0] < .08*b[2]) {
		t.Fatal("transferred bounce colour")
	}
	s.settle(6)
	p.Instances[4].MotionID = 999
	s.settle(1)
	last := history()
	key, age := read(last, (right/w/2)*(w/2)+(right%w)/2)
	if key != s.r.motion.last[999].owner || age != 1 {
		t.Error("coplanar replacement reused prior lighting", key, age)
	}
}
