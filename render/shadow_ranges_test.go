package render

import (
	"bytes"
	"os"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/render/shapes"
)

// The only nearby triangles occupy the final, partial range. Swapping the
// two sets of vertices checks that changing the mesh refreshes resident bounds.
func rangeTestMesh(blocks int, swap bool) *gfx.MeshData {
	m := shapes.CubeMesh()
	stride := m.Format.Floats()
	n := uint32(len(m.Vertices) / stride)
	far := slices.Clone(m.Vertices)
	for i := 0; i < len(far); i += stride {
		far[i] += 120
	}
	if swap {
		m.Vertices = append(far, m.Vertices...)
	} else {
		m.Vertices = append(m.Vertices, far...)
	}
	idx := m.Indices
	m.Indices = make([]uint32, blocks*shadowRangeIndices)
	for i := range m.Indices {
		m.Indices[i] = idx[i%len(idx)] + n
	}
	m.Indices = append(m.Indices, idx...)
	m.Submeshes = nil
	return m
}

func TestShadowRangeBounds(t *testing.T) {
	boxes := shadowRangeBounds(rangeTestMesh(2, false))
	if len(boxes) != 3 || boxes[0] != boxes[1] || boxes[0].center != (mgl32.Vec3{120, 0, 0}) ||
		boxes[2].center != (mgl32.Vec3{}) || boxes[0].half != boxes[2].half || boxes[2].half[0] <= 0 {
		t.Fatalf("unexpected partition: %+v", boxes)
	}
}

func TestVulkanShadowRanges(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("set GOD3_GFX_BACKEND=vulkan")
	}
	s := newStage(t, 128, 128, Config{VirtualShadows: true, AntiAliasing: AAOff, NoShadowCache: true, NoBackgroundPrewarm: true})
	if !s.r.shadowRanges.supported || !s.r.shadowScissor {
		t.Skip("requires Vulkan indirect multi-draw and pass scissor")
	}
	p := s.p
	p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 5, 0}, mgl32.Vec3{}, mgl32.Vec3{0, 0, -1})
	white := mgl32.Vec4{1, 1, 1, 1}
	floor := s.mesh(shapes.CubeMesh())
	caster := s.mesh(rangeTestMesh(64, false))
	swapped := s.mesh(rangeTestMesh(64, true))
	p.Instances = []gfx.Instance{
		{Mesh: floor, Color: white, Transform: mgl32.Translate3D(0, -.1, 0).Mul4(mgl32.Scale3D(3, .1, 3))},
		{Mesh: caster, Color: white, Transform: mgl32.Translate3D(0, 6, 0).Mul4(mgl32.Scale3D(.13, .13, .13))},
	}
	const left, right = -1.45, 1.45
	for _, x := range []float32{left, right} {
		p.Lights = append(p.Lights, gfx.Light{
			Type: gfx.LightSpot, Position: mgl32.Vec3{x, 8, 0}, Direction: mgl32.Vec3{0, -1, 0}, Outer: .19,
			Color: white.Vec3(), Intensity: 80, Range: 16, Shadows: true, Radius: -1,
		})
	}
	var previous []byte
	for i, x := range []float32{left, right, left} {
		if i == 2 {
			p.Instances[1].Mesh = swapped
		}
		p.Instances[1].Transform[12] = x
		s.r.shadowRanges.supported, s.r.shadowScissor = true, true
		p.Frame++
		got := slices.Clone(s.draw().Pix)
		if !s.r.shadowRanges.active {
			t.Fatal("expected an indirect range dispatch")
		}
		s.r.shadowRanges.supported, s.r.shadowScissor = false, false
		p.Frame++
		want := s.draw().Pix
		if !bytes.Equal(got, want) {
			t.Fatalf("step %d: indirect shadows differ from full mesh", i)
		}
		if bytes.Equal(previous, got) {
			t.Fatalf("step %d: moving the caster did not affect the floor", i)
		}
		previous = got
	}
	// Bring the mesh below the camera. The visible geometry switches
	// between a partial final block and the full blocks. Check the camera
	// row as well as its invalidation when indirect draws are disabled.
	p.Instances[1].Transform = mgl32.Translate3D(0, 1, 0).Mul4(mgl32.Scale3D(.25, .25, .25))
	for i, id := range []gfx.MeshID{caster, swapped} {
		p.Instances[1].Mesh = id
		s.r.shadowRanges.supported, s.r.shadowScissor = true, true
		p.Frame++
		got := slices.Clone(s.draw().Pix)
		g := &s.r.shadowRanges
		if !g.active || g.cameraCount != 1 || g.camera[0].span.Count != 65 || g.camera[0].span.First < 65 {
			t.Fatalf("step %d: missing camera commands, count=%d first=%+v", i, g.cameraCount, g.camera[0])
		}
		s.r.shadowRanges.supported = false
		p.Frame++
		want := s.draw().Pix
		if g.active || !bytes.Equal(got, want) {
			t.Fatalf("step %d: camera range image differs from direct draws", i)
		}
	}
}
