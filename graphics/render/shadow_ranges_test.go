package render

import (
	"bytes"
	"encoding/binary"
	"os"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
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

func TestTrimShadowSpan(t *testing.T) {
	const step = shadowRangeIndices
	span := gfx.IndexRange{First: 12, Count: 4*step + 3}
	planes := casterPlanes(mgl32.Ident4())
	out := shadowBox{center: mgl32.Vec3{4, 0, 0}}
	edge := shadowBox{center: mgl32.Vec3{2, 0, 0}, half: mgl32.Vec3{1, 0, 0}}
	// Keep casters in front of the near plane for depth clamping.
	near := shadowBox{center: mgl32.Vec3{0, 0, 2}}
	for _, tc := range []struct {
		name  string
		boxes [5]shadowBox
		want  gfx.IndexRange
	}{
		{"outside", [5]shadowBox{out, out, out, out, out}, gfx.IndexRange{}},
		{"short final block", [5]shadowBox{out, out, out, out, edge}, gfx.IndexRange{First: 12 + 4*step, Count: 3}},
		{"interior gap", [5]shadowBox{out, near, out, edge, out}, gfx.IndexRange{First: 12 + step, Count: 3 * step}},
		{"both ends visible", [5]shadowBox{edge, out, out, out, near}, span},
	} {
		if got := trimShadowSpan(tc.boxes[:], &planes, span); got != tc.want {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

func TestVulkanShadowRanges(t *testing.T)   { testVulkanShadowRanges(t, false, false) }
func TestVulkanSharedGeometry(t *testing.T) { testVulkanShadowRanges(t, true, false) }

func TestVulkanDirectShadowRanges(t *testing.T) { testVulkanShadowRanges(t, false, true) }

func testVulkanShadowRanges(t *testing.T, shared, direct bool) {
	t.Helper()
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("set GOD3_GFX_BACKEND=vulkan")
	}
	s := newStage(t, 128, 128, Config{VirtualShadows: true, GPUShadowCulling: shared, AntiAliasing: AAOff, NoShadowCache: true, NoBackgroundPrewarm: true})
	if direct {
		s.r.shadowRanges.direct, s.r.shadowRanges.supported = true, false
	} else if !s.r.shadowRanges.supported || !s.r.shadowScissor {
		t.Skip("requires Vulkan indirect multi-draw and pass scissor")
	}
	if shared && !s.r.packedShadows.enabled {
		t.Skip("requires indirect firstInstance and counted draws")
	}
	p := s.p
	p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 5, 0}, mgl32.Vec3{}, mgl32.Vec3{0, 0, -1})
	white := mgl32.Vec4{1, 1, 1, 1}
	floor := s.mesh(shapes.CubeMesh())
	caster := s.mesh(rangeTestMesh(64, false))
	swapped := s.mesh(rangeTestMesh(64, true))
	// Use the same handles for the reference with separate mesh buffers.
	ids := []gfx.MeshID{floor, caster, swapped}
	saved := make([]shadowMeshRange, len(ids))
	for i, id := range ids {
		m, _ := s.r.meshes.Get(meshHandle(id))
		saved[i] = m.shared
		if shared && (m.shared.size == 0 || i > 0 && m.sharedBase() == 0) {
			t.Fatal("shared path inactive")
		}
	}
	useShared := func(on bool) {
		for i, id := range ids {
			m, _ := s.r.meshes.Get(meshHandle(id))
			m.shared = shadowMeshRange{}
			if on {
				m.shared = saved[i]
			}
		}
	}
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
		s.r.shadowRanges.supported, s.r.shadowRanges.direct = !direct, direct
		s.r.shadowScissor = true
		p.Frame++
		got := slices.Clone(s.draw().Pix)
		if direct {
			if s.r.shadowRanges.active || len(s.r.shadowRanges.boxes) != 65 {
				t.Fatalf("expected direct shadow bounds, got %d", len(s.r.shadowRanges.boxes))
			}
		} else if !s.r.shadowRanges.active {
			t.Fatal("expected an indirect range dispatch")
		}
		s.r.shadowRanges.direct = false
		s.r.shadowRanges.supported, s.r.shadowScissor = false, false
		p.Frame++
		useShared(false)
		want := s.draw().Pix
		useShared(true)
		if !bytes.Equal(got, want) {
			t.Fatalf("step %d: shadows differ from full mesh", i)
		}
		if bytes.Equal(previous, got) {
			t.Fatalf("step %d: moving the caster did not affect the floor", i)
		}
		previous = got
	}
	if direct {
		return // The direct path leaves camera draws unchanged.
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
		if shared {
			if !g.counted {
				t.Fatal("missing counted draw path")
			}
			// In both cases exactly one contiguous range survives. Verify
			// the GPU count, index span and addresses alongside the pixels.
			var raw [24]byte
			if err := s.r.dev.(gfx.BufferReader).ReadBuffer(g.args, uint64(g.camera[0].span.First)*casterDrawBytes, raw[:]); err != nil {
				t.Fatal(err)
			}
			var gotArgs [6]uint32
			for j := range gotArgs {
				gotArgs[j] = binary.LittleEndian.Uint32(raw[4*j:])
			}
			m, _ := s.r.meshes.Get(meshHandle(id))
			const full = 64 * shadowRangeIndices
			first, count := uint32(full), m.submeshes[0].Count-full
			if i == 1 {
				first, count = 0, full
			}
			wantArgs := [6]uint32{1, count, 1, m.shared.firstIndex + first, m.sharedBase(), g.camera[0].first}
			if gotArgs != wantArgs {
				t.Fatalf("step %d: commands %v, want %v", i, gotArgs, wantArgs)
			}
		}
		s.r.shadowRanges.supported = false
		p.Frame++
		useShared(false)
		want := s.draw().Pix
		useShared(true)
		if g.active || !bytes.Equal(got, want) {
			t.Fatalf("step %d: camera range image differs from direct draws", i)
		}
	}
}

// Exercise the whole 1,024-block limit. The second projection rejects
// everything. An empty row must erase a previous nonzero count.
func TestVulkanRangeCompaction(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("set GOD3_GFX_BACKEND=vulkan")
	}
	s := newStage(t, 64, 64, Config{VirtualShadows: true, GPUShadowCulling: true, NoBackgroundPrewarm: true})
	r, g := s.r, &s.r.shadowRanges
	if !r.packedShadows.enabled || !g.supported || r.limits.MaxComputeWorkgroupStorageSize < (maxShadowRanges+64)*4 {
		t.Skip("requires counted range support")
	}
	g.counted = true
	if err := g.init(r); err != nil {
		t.Fatal(err)
	}
	const stride = maxShadowRanges + 1
	const model = 16 + 2*80
	const firstIndex = 221
	const firstVertex = 303
	const firstInstance = 1<<24 + 9
	const tail = 21
	const indices = (maxShadowRanges-1)*shadowRangeIndices + tail
	in := make([]byte, rangeInputBytes)
	putF32(in, stride)
	putF32(in[4:], rangeBoxesOffset/16)
	putF32(in[8:], model/16)
	putF32(in[12:], shadowRangeIndices)
	// The first plane of each row tests x>=0. Other planes accept every box.
	for row := range 2 {
		putF32(in[16+80*row:], 1)
	}
	matrix := mgl32.Ident4()
	putFloats(in[model:], matrix[:])
	putU32(in[model+72:], firstIndex)
	putU32(in[model+76:], firstVertex)
	putU32(in[model+80:], firstInstance)
	putU32(in[model+84:], maxShadowRanges)
	putU32(in[model+88:], indices)
	var c gfx.CommandList
	c.BeginCompute()
	c.SetPipeline(g.pipe)
	c.SetBindGroup(0, g.group)
	c.Dispatch(1, 2, 1)
	c.EndPass()
	for pass := range 3 {
		if pass != 0 {
			putF32(in[16+80+12:], -2)
		}
		want := []uint32{0}
		for i := range maxShadowRanges {
			x := float32(-1)
			if pass == 0 || pass == 1 && (i%2 == 1 || i >= 59 && i < 513) {
				x = 1
			}
			putF32(in[rangeBoxesOffset+i*32:], x)
			if x < 0 {
				continue
			}
			count := uint32(shadowRangeIndices)
			if i == maxShadowRanges-1 {
				count = tail
			}
			first := uint32(firstIndex + i*shadowRangeIndices)
			n := len(want)
			if n > 1 && want[n-5]+want[n-3] == first {
				want[n-5] += count
				continue
			}
			want = append(want, count, 1, first, firstVertex, firstInstance)
			want[0]++
		}
		if err := r.dev.WriteBuffer(g.input, 0, in); err != nil {
			t.Fatal(err)
		}
		if _, err := r.dev.Submit(&c); err != nil {
			t.Fatal(err)
		}
		data := make([]byte, 2*stride*casterDrawBytes)
		if err := r.dev.(gfx.BufferReader).ReadBuffer(g.args, 0, data); err != nil {
			t.Fatal(err)
		}
		for i, word := range want {
			if got := binary.LittleEndian.Uint32(data[4*i:]); got != word {
				t.Fatalf("pass %d word %d: got %d want %d", pass, i, got, word)
			}
		}
		var expected uint32
		if pass == 0 {
			expected = 1
		}
		if count := binary.LittleEndian.Uint32(data[stride*casterDrawBytes:]); count != expected {
			t.Fatalf("pass %d second view count %d", pass, count)
		}
	}
}
