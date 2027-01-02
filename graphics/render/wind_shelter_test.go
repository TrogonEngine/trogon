package render

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/lighting/dynamicgi/windfield"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestWindShelter(t *testing.T) {
	r, _, _ := grassWalk(t, 60, 0, 0)
	mesh, err := r.CreateMesh(shapes.CubeMesh())
	if err != nil {
		t.Fatal(err)
	}
	defer r.DestroyMesh(mesh)
	p := gfx.FramePacket{}
	w := &p.Environment.Wind
	w.Velocity = mgl32.Vec2{10, 0}
	for i, z := range []float32{-3, 3} {
		p.Instances = append(p.Instances, gfx.Instance{Mesh: mesh, Transform: placed(mgl32.Vec3{0, 1.5, z}, mgl32.Vec3{.3, 1.5, 2})})
		w.Shelters[i].Instance = uint32(i + 1)
	}
	given := *w
	restore := r.resolveShelters(&p)
	if restore == nil {
		t.Fatal("missing bounds")
	}
	at := func(x, y, z float32) mgl32.Vec3 {
		pos := mgl32.Vec3{x, y, z}
		return windfield.Position(*w, gfx.WindBend{Sway: 1}, pos, 1, 1).Sub(pos)
	}
	lee, left, door, high, upstream, far := at(2, 1, 3), at(2, 1, -3), at(2, 1, 0), at(2, 6, 3), at(-2, 1, 3), at(23, 1, 3)
	w.Seconds = .8
	wake := at(2, 1, 3)
	t.Logf("sheltered %.4f / %.4f, opening %.4f, above %.4f, upstream %.4f, recovered %.4f, lateral %.4f to %.4f", lee[0], left[0], door[0], high[0], upstream[0], far[0], lee[2], wake[2])
	if lee.Len() > .12 || left.Len() > .12 || door[0] < .42 || upstream[0] < .42 || high[0] < .42 || far[0] < .42 || mgl32.Abs(lee[2]-wake[2]) < .01 {
		t.Error("wind ignored obstruction")
	}
	w.Seconds = 0
	restore()
	if *w != given {
		t.Fatal("wind packet changed")
	}
}
