package studio

import (
	"fmt"
	"image"
	"math"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/graphics/render/scene/surfaces"
)

var brushModes = []struct {
	name        string
	count       int
	spacing, up float32
}{
	{"Props · 6", 6, 0, 0},
	{"Trees · 16", 16, 1.8, .91},
	{"Shrubs · 32", 32, .52, .78},
	{"Grass · 64", 64, .18, .68},
}

// Stamp a set of renderable props in one history operation. The source is
// a reference for appearance only. A prop never inherits scripts or physics.
func (e *studio) stampProps(rect image.Rectangle, pt image.Point) error {
	n := e.current()
	if !e.canOpenFields() || !e.componentFields || n.mesh.Mesh == (uuid.UUID{}) || e.propBrush != n.id {
		return fmt.Errorf("select a mesh to paint")
	}
	ground, hasGround := e.view.terrain()
	sample := func(x, z float32) (float32, bool) {
		if hasGround {
			return ground.Height(x, z)
		}
		return 0, true
	}
	y := float32(0)
	var at vec
	for range 6 {
		p, ok := e.view.ground(rect, pt, y)
		if !ok {
			return fmt.Errorf("aim at the ground")
		}
		at = p
		h, ok := sample(p[0], p[2])
		if !ok {
			return fmt.Errorf("ground unavailable")
		}
		if abs := math.Abs(float64(h - y)); abs < .01 {
			break
		}
		y = h
	}
	radius := []float32{1.5, 3, 6}[e.brushSize]
	mode := brushModes[e.brushMode]
	brush := surfaces.Brush{MinUp: mode.up, MinSpacing: mode.spacing, Center: mgl32.Vec2{at[0], at[2]}, Radius: radius, MinScale: .8, MaxScale: 1.18, Count: mode.count, Seed: uint64(e.scene.Document.Revision())}
	patch, err := brush.Scatter(gfx.Instance{Transform: mgl32.Ident4()}, sample)
	if err != nil {
		return err
	}
	state := e.view.meshes.get(n.mesh.Mesh)
	var entities []world.SceneEntity
	for _, inst := range patch {
		m := inst.Transform
		p := vec{m[12], m[13], m[14]}
		yaw := float32(math.Atan2(float64(m[8]), float64(m[0])))
		rot := mgl32.QuatRotate(yaw, vec{0, 1, 0}).Mul(n.pose.Rotation)
		scale := n.pose.Scale.Mul(m[5])
		if state.ok {
			// Rest the bottom of the rotated local bounding box on the surface.
			for k := range 3 {
				var axis vec
				axis[k] = scale[k]
				dy := rot.Rotate(axis)[1]
				p[1] += float32(math.Abs(float64(dy)))*state.half[k] - dy*state.center[k]
			}
		}
		entities = append(entities, world.SceneEntity{ID: uuid.NewV7(), Components: []world.SceneComponent{
			{Name: "world.transform", Fields: []world.SceneField{
				{ID: 1, Value: core.Vec3Value(p)}, {ID: 2, Value: core.QuatValue(rot.V.Vec4(rot.W))}, {ID: 3, Value: core.Vec3Value(scale)},
			}},
			{Name: "gfx.mesh_instance", Fields: []world.SceneField{
				{ID: 1, Value: core.UUIDValue(n.mesh.Mesh)}, {ID: 2, Value: core.UUIDValue(n.mesh.Material)}, {ID: 3, Value: core.Vec4Value(n.mesh.Color)},
			}},
		}})
	}
	if len(entities) == 0 {
		return fmt.Errorf("no suitable ground under brush")
	}
	if err = e.scene.Document.Replace("Paint props", nil, entities); err != nil {
		return err
	}
	e.refresh(n.id)
	e.remember()
	e.status = fmt.Sprintf("Painted %d props · Click to paint more", len(entities))
	return nil
}
