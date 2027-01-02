package map2d

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// RegisterOwn registers only the components of this package, for an App that
// has the physics plugin.
func RegisterOwn(a *core.App) error {
	return world.Register(a,
		world.Define[Platform](Platform{}),
		world.Define[Body](DefaultBody()),
		world.Define[Movement](DefaultMovement()),
		world.Define[Projection](Projection{}),
		world.Define[Polygon](DefaultPolygon(mgl32.Vec2{.5, .5})))
}
