package map2d

import "github.com/trogonengine/trogon/foundation/core/contracts/world"

// Projection identifies a generated layout piece. Its presence distinguishes
// a top-down XY piece from an ordinary, untagged side-view entity.
//
//god3:component name=map2d.projection id=203 version=1
type Projection struct {
	Space bool `god3:"id=1,name=space,class=authored"`
}

// View selects the entities shared by a reader, inspector or Play step.
type View uint8

const (
	XYView   View = iota // 2D inspector and top-down map
	XZView               // 3D inspector and layout
	SideView             // side-view simulation with gravity
)

// Includes keeps ordinary entities visible in both inspectors. Neither
// generated projection participates in the side-view simulation.
func (v View) Includes(st world.Store, e world.Entity) bool {
	p, tagged := st.Get(e, ProjectionComponentID).(*Projection)
	return !tagged || v == XYView && !p.Space || v == XZView && p.Space
}
