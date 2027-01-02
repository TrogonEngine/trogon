package physics

import (
	"encoding/binary"
	"math"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

// meshRegistry serves meshes from memory. Until ready is set, every mesh
// is pending. The registry methods physics does not call are left nil.
type meshRegistry struct {
	assets.Registry
	meshes map[assets.GUID]*assets.Mesh
	guids  []assets.GUID // by handle-1
	ready  bool
}

func (r *meshRegistry) Request(_ assets.ScopeID, g assets.GUID, _ assets.Kind) (assets.Handle, error) {
	r.guids = append(r.guids, g)
	return assets.Handle(len(r.guids)), nil
}

func (r *meshRegistry) Status(assets.Handle) assets.Status {
	if !r.ready {
		return assets.Status{State: assets.StatePending}
	}
	return assets.Status{State: assets.StateReady, Revision: 1}
}

func (r *meshRegistry) Mesh(h assets.Handle) (*assets.Mesh, bool) {
	m, ok := r.meshes[r.guids[h-1]]
	return m, ok
}

// cubeAsset is a closed box mesh with unit half extents.
func cubeAsset() *assets.Mesh {
	m := &assets.Mesh{Layout: assets.AttrPosition, VertexCount: 8, IndexFormat: assets.Index32}
	for i := range 8 {
		for axis := range 3 {
			v := float32(-1)
			if i>>axis&1 == 1 {
				v = 1
			}
			m.Vertices = binary.LittleEndian.AppendUint32(m.Vertices, math.Float32bits(v))
		}
	}
	for _, f := range [6][4]uint32{{0, 2, 6, 4}, {1, 5, 7, 3}, {0, 4, 5, 1}, {2, 3, 7, 6}, {0, 1, 3, 2}, {4, 6, 7, 5}} {
		for _, i := range []uint32{f[0], f[1], f[2], f[0], f[2], f[3]} {
			m.Indices = binary.LittleEndian.AppendUint32(m.Indices, i)
		}
	}
	return m
}

// A mesh trigger collider, static or kinematic, waits for its mesh like
// any mesh collider, then becomes trigger triangles that report a
// character crossing them, and that the queries see when asked for
// triggers.
func TestMeshTriggerCollider(t *testing.T) {
	g := assets.GUID{9}
	reg := &meshRegistry{meshes: map[assets.GUID]*assets.Mesh{g: cubeAsset()}}
	p := NewPlugin()
	p.reg = reg
	sp := &space{}
	p.sp = sp
	// step, for two mesh triggers and a character with its feet at x.
	step := func(x float32) {
		sp.scan, sp.dyn, sp.trig, sp.loading = sp.scan[:0], sp.dyn[:0], sp.trig[:0], 0
		for _, tr := range []struct {
			n      byte
			pos    vec3
			motion uint8
		}{{1, vec3{}, physics.MotionStatic}, {2, vec3{20, 0, 0}, physics.MotionKinematic}} {
			c := physics.Collider{Shape: physics.ShapeMesh, Mesh: g.UUID(), Trigger: true, Motion: tr.motion, Layer: 1, Mask: physics.AllLayers}
			var sh shape
			fromCollider(&sh, &c, tr.pos, mgl32.QuatIdent(), vec3{2, 2, 2})
			sh.id = id(tr.n)
			p.add(&c, &sh, nil)
		}
		slices.SortStableFunc(sp.trig, byID)
		sp.dyn = append(sp.dyn, charShape(5, vec3{x, -.5, 0}, .3, 1.2))
		sp.triggers()
	}

	step(10)
	if sp.loading != 2 || len(sp.trig) != 0 || len(sp.scan) != 0 {
		t.Fatalf("loading %d, %d trigger shapes, %d statics; want both meshes loading", sp.loading, len(sp.trig), len(sp.scan))
	}
	reg.ready = true
	type ev = physics.TriggerEvent
	for i, s := range []struct {
		x    float32
		want []ev
	}{
		{10, nil},
		{2.1, []ev{{Trigger: id(1), Other: id(5), Phase: physics.TriggerEnter}}},
		{2, []ev{{Trigger: id(1), Other: id(5), Phase: physics.TriggerStay}}},
		{0, []ev{{Trigger: id(1), Other: id(5), Phase: physics.TriggerExit}}}, // inside
		{18, []ev{{Trigger: id(2), Other: id(5), Phase: physics.TriggerEnter}}},
		{30, []ev{{Trigger: id(2), Other: id(5), Phase: physics.TriggerExit}}},
	} {
		step(s.x)
		if sp.loading != 0 || len(sp.trig) != 24 || len(sp.scan) != 0 || !slices.Equal(sp.Events(), s.want) {
			t.Fatalf("step %d at x=%v: events %v, want %v (loading %d, %d trigger shapes)", i, s.x, sp.Events(), s.want, sp.loading, len(sp.trig))
		}
	}
	for _, s := range sp.trig {
		if !s.tri || !s.trigger || s.layer != 1 || s.mask != physics.AllLayers {
			t.Fatalf("trigger triangle %+v", s)
		}
	}

	if got := sp.OverlapSphere(vec3{2, 0, 0}, .5, all, nil); !slices.Equal(got, ids(1)) {
		t.Errorf("overlap at the static trigger's face: %v", got)
	}
	if got := sp.OverlapSphere(vec3{20, 0, 0}, .5, all, nil); len(got) != 0 {
		t.Errorf("overlap inside the moving trigger: %v", got)
	}
	hits := sp.RayCastAll(vec3{-5, 0, 0}, vec3{1, 0, 0}, 40, all, nil)
	if len(hits) != 3 || hits[0].Entity != id(1) || hits[1].Entity != id(2) || hits[2].Entity != id(5) {
		t.Errorf("ray through both triggers and the character: %v", hits)
	}
	if h, ok := sp.RayCast(vec3{-5, 0, 0}, vec3{1, 0, 0}, 40, physics.AllLayers); !ok || h.Entity != id(5) {
		t.Errorf("RayCast hit a trigger: %v %v", h, ok)
	}
	if got := sp.RayCastAll(vec3{-5, 0, 0}, vec3{1, 0, 0}, 40, solids, nil); len(got) != 1 || got[0].Entity != id(5) {
		t.Errorf("RayCastAll without triggers: %v", got)
	}
}
