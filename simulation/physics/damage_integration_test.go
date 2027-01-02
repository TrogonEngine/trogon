package physics_test

import (
	"encoding/json"
	"reflect"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/simulation/physics/rigid"
)

// A tetrahedron with an oblique fourth face would lose material if
// fractured by fitting a box or a sphere.
func tetrahedron() *gfx.MeshData {
	return &gfx.MeshData{Format: gfx.MeshPosNormal, Vertices: []float32{
		0, 0, 0, 0, 1, 0, 1, 0, 0, 0, 1, 0, 0, 1, 0, 0, 1, 0, 0, 0, 1, 0, 1, 0,
	}, Indices: []uint32{0, 2, 1, 0, 1, 3, 0, 3, 2, 1, 2, 3}}
}

func TestMeshDamageCheckpoint(t *testing.T) {
	sc := newScene(t)
	pos := vec3{2, 3, 4}
	e := sc.solid(1, pos, ident(), cube(.5))
	ids := []uuid.UUID{id(2), id(3), id(4)}
	hits := []physics.ContactEvent{{Other: id(1), Phase: physics.TriggerEnter, Impulse: 5, Point: pos}}
	seeds := []vec3{{.15, .2, .3}, {.55, .1, .1}, {.1, .6, .1}}
	src := tetrahedron()
	if d, err := rigid.ShatterMesh(sc.s, e, src, hits, 6, 12, ids, seeds, 100); d != nil || err != nil {
		t.Fatal("premature fracture")
	}
	open := tetrahedron()
	open.Indices = open.Indices[:9]
	if _, err := rigid.ShatterMesh(sc.s, e, open, hits, 4, 12, ids, seeds, 100); err == nil || !sc.s.Alive(e) {
		t.Fatal("open mesh destroyed source")
	}
	d, err := rigid.ShatterMesh(sc.s, e, src, hits, 4, 12, ids, seeds, 100)
	if err != nil {
		t.Fatal(err)
	}
	if sc.s.Alive(e) || len(d.Pieces) != 3 {
		t.Fatal("source replacement")
	}
	var mass, volume float32
	var center vec3
	for _, p := range d.Pieces {
		mass += p.Motion.Mass
		volume += p.Volume
		center = center.Add(p.Transform.Position.Mul(p.Motion.Mass))
		m := p.MeshData()
		if len(m.Submeshes) != 2 || len(m.Indices)*12 != len(m.Vertices) || m.Submeshes[0].Count != m.Submeshes[1].First {
			t.Fatal("missing geometry or cut", p)
		}
		for _, tri := range p.Triangles {
			for _, v := range tri {
				q := v.Add(p.Transform.Position.Sub(pos))
				if min(q[0], q[1], q[2]) < -.00001 || q[0]+q[1]+q[2] > 1.00001 {
					t.Fatal("outside tetrahedron", q)
				}
			}
		}
	}
	if !near(volume, 1.0/6, .00001) || !near(mass, 12, .0001) || center.Mul(1/mass).Sub(pos).Sub(vec3{.25, .25, .25}).Len() > .0001 {
		t.Fatal(volume, mass, center)
	}
	packet := gfx.FramePacket{Tick: 103}
	d.AppendDust(&packet, 40)
	packet.Tick = 190
	d.AppendDust(&packet, 40)
	if len(packet.GPUEmitters) != 1 || packet.GPUEmitters[0].Origin != pos || !packet.GPUEmitters[0].Burst {
		t.Fatal("dust", packet.GPUEmitters)
	}
	sc.tick(10)
	piece := d.Pieces[0]
	piece.Append(&packet, sc.s, 7, 8, 9)
	if len(packet.Instances) != 2 || packet.Instances[0].Material != 8 || packet.Instances[1].Material != 9 || packet.Instances[1].Submesh != 1 ||
		packet.Instances[0].MotionID == packet.Instances[1].MotionID || packet.Instances[0].Transform[13] >= piece.Transform.Position[1] {
		t.Fatal("debris draw", packet.Instances)
	}
	if err = d.Capture(sc.s); err != nil || d.Pieces[0].Motion.LinearVelocity[1] >= 0 {
		t.Fatal("capture", err)
	}
	data, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	var saved rigid.Damage
	if err = json.Unmarshal(data, &saved); err != nil || !reflect.DeepEqual(*d, saved) {
		t.Fatal("checkpoint", err)
	}
	fresh := newScene(t)
	source := fresh.solid(1, pos, ident(), cube(.5))
	conflict := fresh.entity(3, pos, ident())
	if err = saved.Restore(fresh.s); err == nil || !fresh.s.Alive(source) || fresh.s.Len() != 2 {
		t.Fatal("conflict destroyed source")
	}
	if err = fresh.s.Destroy(conflict); err != nil {
		t.Fatal(err)
	}
	if err = saved.Restore(fresh.s); err != nil || fresh.s.Alive(source) {
		t.Fatal("reload", err)
	}
	if err = saved.Capture(fresh.s); err != nil || !reflect.DeepEqual(*d, saved) {
		t.Fatal("reload changed debris", err)
	}
	for _, p := range d.Pieces {
		e, _ := fresh.s.Lookup(p.ID)
		if err = fresh.s.Destroy(e); err != nil {
			t.Fatal(err)
		}
	}
	if err = saved.Capture(fresh.s); err != nil || len(saved.Pieces) != 0 {
		t.Fatal("cleanup", err)
	}
	fresh.solid(1, pos, ident(), cube(.5))
	if err = saved.Restore(fresh.s); err != nil || fresh.s.Len() != 0 {
		t.Fatal("destroyed object reappeared", err)
	}
}
