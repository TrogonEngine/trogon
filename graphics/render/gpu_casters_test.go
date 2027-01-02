package render

import (
	"encoding/binary"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/vec"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
)

func TestGPUCasterLifetime(t *testing.T) {
	r, dev := newRenderer(t, null.Config{Lag: 2}, Config{GPUShadowCulling: true, Cascades: 2})
	defer closeAll(t, r, dev)
	id, err := r.CreateMesh(cube())
	if err != nil {
		t.Fatal(err)
	}
	if err := r.PrewarmBuiltins(); err != nil {
		t.Fatal(err)
	}
	draw := func(n int) {
		p := packet([]gfx.MeshID{id}, n)
		p.Sun.Shadows = true
		if err := r.Render(p); err != nil {
			t.Fatal(err)
		}
		stats := r.GPUShadowStats()
		want := GPUShadowStats{}
		if n >= gpuCasterMinBatch {
			want = GPUShadowStats{Batches: 1, Candidates: uint32(n), Layers: 2, Dispatches: 4}
		}
		if stats != want {
			t.Fatalf("%d: %+v want %+v", n, stats, want)
		}
	}
	draw(255)
	draw(256)
	old := r.gpuCasters.out
	draw(1025)
	if old == 0 || r.gpuCasters.out == old {
		t.Fatal("stale buffer after growth")
	}
	for range instanceTrimFrames {
		draw(21)
	}
	if r.gpuCasters.out != 0 || len(r.views[0].casterGroups) != 0 {
		t.Fatal("idle buffers retained")
	}
	draw(512)
}

func TestGPUCasterMixedMasks(t *testing.T) {
	if !vec.AVX2() {
		t.Skip("AVX2 mask unavailable")
	}
	const n = 1031
	r := Renderer{order: make([]int32, n), spheres: make([]mgl32.Vec4, n)}
	for i := range r.order {
		r.order[i] = int32((i * 7) % n)
		r.spheres[i] = mgl32.Vec4{float32(i%7) - 3, 0, -.5, .25}
	}
	r.depthBatches = []batch{
		{count: 19}, {first: 19, count: 258, casterSlot: 1},
		{first: 277, count: 2}, {first: 279, count: 132},
		{first: 411, count: 277, casterSlot: 2}, {first: 688, count: n - 688},
	}
	r.gpuCasters.stats.Candidates = 535
	for _, gpu := range []bool{true, false, true} {
		planes := casterPlanes(mgl32.Ident4())
		if !gpu {
			planes = casterPlanes(mgl32.Translate3D(2, 0, 0))
		}
		mask := r.casterMask(&planes, gpu)
		if len(mask) == 0 || len(r.casters.directMasks) != 3 {
			t.Fatalf("missing direct ranges: %+v", r.casters.directMasks)
		}
		for _, b := range r.depthBatches {
			if gpu && b.casterSlot != 0 {
				continue
			}
			for i := b.first; i < b.first+b.count; i++ {
				if (mask[i/8]&(1<<(i%8)) != 0) != planes.inside(r.spheres[r.order[i]]) {
					t.Fatalf("gpu=%t: wrong mask at %d", gpu, i)
				}
			}
		}
	}
}

func TestGPUCasterBatchDispatch(t *testing.T) {
	d := &computeRecorder{Device: null.New(null.Config{}), backend: gfx.BackendVulkan, dispatches: make(map[string]int)}
	r, err := New(d, Config{GPUShadowCulling: true, NoShadowCache: true, Cascades: 2, NoBackgroundPrewarm: true, ShadowSize: 64})
	if err != nil {
		t.Fatal(err)
	}
	defer closeAll(t, r, d.Device)
	storage := r.limits.MaxComputeWorkgroupStorageSize
	r.limits.MaxComputeWorkgroupStorageSize = casterSharedBytes - 1
	if r.supportsCasterBatch() {
		t.Fatal("batched shadow copy exceeds shared memory")
	}
	r.limits.MaxComputeWorkgroupStorageSize = storage
	mesh, err := r.CreateMesh(cube())
	if err != nil {
		t.Fatal(err)
	}
	if err = r.PrewarmBuiltins(); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{256, 779, 1024, 1025, 257} {
		clear(d.dispatches)
		p := packet([]gfx.MeshID{mesh}, n)
		p.Sun.Shadows = true
		if err = r.Render(p); err != nil {
			t.Fatal(err)
		}
		grouped, split := 1, 0
		if n > casterBatchLimit {
			grouped, split = 0, 2
		}
		if d.dispatches["trogon.caster.cs_shadow_layers"] != grouped ||
			d.dispatches["trogon.caster.cs_shadow_batch"] != 0 ||
			r.GPUShadowStats().Dispatches != uint32(grouped+2*split) ||
			d.dispatches["trogon.caster.cs_reset"] != split || d.dispatches["trogon.caster.cs_compact"] != split {
			t.Fatalf("%d instances: unexpected dispatches %v", n, d.dispatches)
		}
	}
	// A missing uniform budget must not leave the previous frame's rows active.
	r.limits.MaxUniformBufferBindingSize = gpuCasterLayersSize - 1
	clear(d.dispatches)
	p := packet([]gfx.MeshID{mesh}, 257)
	p.Sun.Shadows = true
	if err = r.Render(p); err != nil {
		t.Fatal(err)
	}
	if d.dispatches["trogon.caster.cs_shadow_batch"] != 2 || r.GPUShadowStats().Dispatches != 2 {
		t.Fatalf("per-layer fallback after grouped frame: %v", d.dispatches)
	}
	r.cfg.GPUShadowInvalidation = true
	if r.gpuCasters.canCombine(r, r.depthBatches) {
		t.Fatal("conditional pages require a separate counter reset")
	}
}

func TestGPUCasterIndirect(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("set GOD3_GFX_BACKEND=vulkan to verify GPU counts")
	}
	d, err := wgpu.Open(wgpu.Config{Backend: gfx.BackendVulkan, NoFallback: true})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	r, err := New(d, Config{GPUShadowCulling: true, Cascades: 2, ShadowSize: 256})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	id, err := r.CreateMesh(cube())
	if err != nil {
		t.Fatal(err)
	}
	other, err := r.CreateMesh(cube())
	if err != nil {
		t.Fatal(err)
	}
	if err := r.PrewarmBuiltins(); err != nil {
		t.Fatal(err)
	}
	p := packet([]gfx.MeshID{id, other}, 1031)
	p.Sun.Shadows = true
	for _, every := range []int{3, 0, 1} {
		for i := range p.Instances {
			x := float32(5000)
			if every != 0 && i%every == 0 {
				x = 0
				if every == 3 {
					x = float32(i % 100)
				}
			}
			p.Instances[i].Transform = mgl32.Translate3D(x, 0, -3)
		}
		if err := r.Render(p); err != nil {
			t.Fatal(err)
		}
		if stats := r.GPUShadowStats(); stats.Batches != 2 || stats.Candidates != 1031 || stats.Layers != 2 {
			t.Fatalf("inactive GPU path: %+v", stats)
		}
		if r.limits.MaxComputeWorkgroupStorageSize >= casterSharedBytes && r.checkWorkgroup("shadow batch", 256, 1) == nil &&
			(!r.gpuCasters.singlePass || r.gpuCasters.active != 2) {
			t.Fatal("expected one group per batch")
		}
		s := &r.gpuCasters
		args, first := s.args, 1 // The serial fallback retains only the last row.
		if s.singlePass {
			if s.stats.Dispatches != 1 || s.layers.rows[0] != 1 || s.layers.rows[1] != 2 {
				t.Fatalf("missing grouped rows: %+v, %v", s.stats, s.layers.rows)
			}
			args, first = s.layers.args, 0
		}
		buf := make([]byte, (2-first)*2*casterDrawBytes)
		if err := d.ReadBuffer(args, 0, buf); err != nil {
			t.Fatal(err)
		}
		var totals [2]uint32
		for layer := first; layer < 2; layer++ {
			planes := casterPlanes(r.views[0].shadowVP[layer])
			for _, b := range r.depthBatches {
				var want uint32
				for j := range b.count {
					if planes.inside(r.spheres[r.order[b.first+j]]) {
						want++
					}
				}
				totals[layer] += want
				slot := uint32(layer-first)*2 + b.casterSlot - 1
				record := buf[slot*casterDrawBytes:][:casterDrawBytes]
				var base uint32
				if s.singlePass && r.dev.Caps().Features.Has(gfx.FeatureIndirectFirstInstance) {
					base = uint32(layer)*s.stats.Candidates + b.first
				}
				for i, v := range [...]uint32{3, want, 0, 0, base} {
					if binary.LittleEndian.Uint32(record[i*4:]) != v {
						t.Fatalf("layer %d every %d: got %v want 3 indices, %d instances, base %d", layer, every, record, want, base)
					}
				}
			}
		}
		if every == 3 && s.singlePass && totals[0] == totals[1] {
			t.Fatalf("expected distinct cascade counts, got %v", totals)
		}
	}
}

type rejectGPUCasterArgs struct{ gfx.Device }

func (d rejectGPUCasterArgs) CreateBuffer(desc *gfx.BufferDesc) (gfx.BufferID, error) {
	if desc.Label == "caster.args" {
		return 0, gfx.ErrUnsupported
	}
	return d.Device.CreateBuffer(desc)
}

func TestGPUCasterFallback(t *testing.T) {
	for _, mode := range []string{"disabled", "storage limit", "allocation"} {
		t.Run(mode, func(t *testing.T) {
			r, d := newRenderer(t, null.Config{}, Config{GPUShadowCulling: mode != "disabled"})
			defer closeAll(t, r, d)
			if mode == "allocation" {
				r.dev = rejectGPUCasterArgs{d}
			}
			if mode == "storage limit" {
				r.limits.MaxStorageBuffersPerShaderStage = 4
			}
			id, err := r.CreateMesh(cube())
			if err != nil {
				t.Fatal(err)
			}
			if err := r.PrewarmBuiltins(); err != nil {
				t.Fatal(err)
			}
			p := packet([]gfx.MeshID{id}, 512)
			p.Sun.Shadows = true
			for range 2 {
				if err := r.Render(p); err != nil {
					t.Fatal(err)
				}
				if r.GPUShadowStats() != (GPUShadowStats{}) || r.Stats().CulledCasters == 0 || r.gpuCasters.out != 0 {
					t.Fatal("missing CPU fallback or retained scratch")
				}
			}
		})
	}
}

// The registered scissor support normally comes from the Vulkan backend.
type casterTileDevice struct{ *computeRecorder }

func (d casterTileDevice) SupportsPassScissor() bool { return true }

func TestGPUCasterAtlasTiles(t *testing.T) {
	d := casterTileDevice{&computeRecorder{Device: null.New(null.Config{}), backend: gfx.BackendVulkan, dispatches: make(map[string]int)}}
	r, err := New(d, Config{GPUShadowCulling: true, VirtualShadows: true, NoBackgroundPrewarm: true, ShadowSize: 128})
	if err != nil {
		t.Fatal(err)
	}
	defer closeAll(t, r, d.Device)
	if err := r.PrewarmBuiltins(); err != nil {
		t.Fatal(err)
	}
	p := pagedSpotScene(t, r, 2)
	for len(p.Instances) < casterLanes {
		p.Instances = append(p.Instances, p.Instances[0])
	}
	if err := r.Render(p); err != nil {
		t.Fatal(err)
	}
	s := r.GPUShadowStats()
	if s.Dispatches != 1 || s.Layers != 8 || s.Candidates != casterLanes {
		t.Fatalf("unexpected page dispatch: %+v", s)
	}
	list := d.LastSubmit()
	var passes, changes int
	var seen map[gfx.ScissorRect]bool
	for _, cmd := range list.Cmds {
		switch cmd.Op {
		case gfx.OpBeginPass:
			pass := list.Passes[cmd.Index]
			if pass.Depth.Target == r.shared.shadowMap {
				if pass.Depth.Load != gfx.LoadClear || pass.Scissor.Width == 0 {
					t.Fatalf("first page: %+v", pass)
				}
				passes++
				seen = map[gfx.ScissorRect]bool{pass.Scissor: true}
			}
		case gfx.OpSetScissor:
			q := cmd.Scissor()
			if seen == nil || seen[q] || !q.Fits(128, 128) {
				t.Fatalf("invalid page scissor %+v", q)
			}
			seen[q] = true
			changes++
		case gfx.OpEndPass:
			if seen != nil && len(seen) != 4 {
				t.Fatalf("incomplete atlas layer: %v", seen)
			}
			seen = nil
		}
	}
	if passes != 2 || changes != 6 || r.ShadowDepthPasses() != passes {
		t.Fatalf("got %d passes, %d reported, %d scissor changes", passes, r.ShadowDepthPasses(), changes)
	}
	for _, pages := range r.casters.bindings {
		for _, cached := range pages[:cap(pages)] {
			if cached != (preparedCaster{}) {
				t.Fatal("retained mesh or binding after shadow encoding")
			}
		}
	}
	if err := r.Render(p); err != nil {
		t.Fatal(err)
	}
	if s := r.GPUShadowStats(); s.Dispatches != 0 || s.Layers != 0 || r.ShadowDepthPasses() != 0 {
		t.Fatalf("cached layers dispatched: %+v", s)
	}
}

// Two disjoint batches in the second shadow row. Devices without an
// indirect base still bind each slice at exactly its packed byte offset.
func TestGPUCasterInstanceBinding(t *testing.T) {
	var stream gpuCasterStream
	stream.active = 2
	stream.stats.Candidates = 30
	stream.layers.rows[1] = 2
	stream.layers.out, stream.layers.args = 7, 8
	stream.blockData = make([]byte, 2*gpuCasterBlockSize)
	putU32(stream.blockData[gpuCasterBlockSize+24:], 10)
	m := mesh{ibuf: 9}
	for _, native := range []bool{true, false} {
		var cmds gfx.CommandList
		var bound gfx.BufferID
		stream.layers.indirectBase = native
		for i := range 2 {
			bound = stream.draw(&cmds, batch{casterSlot: uint32(i + 1)}, 1, &m, bound)
		}
		var binds, draws int
		for _, c := range cmds.Cmds {
			switch c.Op {
			case gfx.OpSetVertexBuffer:
				var offset uint64
				if !native {
					offset = uint64(30+10*binds) * instanceStride
				}
				if c.Slot != 1 || c.ID != 7 || c.Offset != offset {
					t.Fatalf("native=%v binding %+v want offset %d", native, c, offset)
				}
				binds++
			case gfx.OpDrawIndexedIndirect:
				if c.ID != 8 || c.Offset != uint64(2+draws)*casterDrawBytes {
					t.Fatalf("native=%v indirect %+v", native, c)
				}
				draws++
			}
		}
		if draws != 2 || native && binds != 1 || !native && binds != 2 {
			t.Fatalf("native=%v got %d binds for %d draws", native, binds, draws)
		}
	}
}
