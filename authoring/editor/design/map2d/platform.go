package map2d

import (
	"fmt"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

//go:generate go run github.com/trogonengine/trogon/foundation/core/tools/schemagen -lock schema.lock

// Platform adds side-view collision settings to a solid collider.
//
//god3:component name=map2d.platform id=200 version=1
type Platform struct {
	// OneWay lets a player jump up through the surface and land on top.
	OneWay bool `god3:"id=1,name=one_way,class=authored"`
}

// OneWay reads the authored setting. Only solid tiles use it in Play.
func OneWay(st world.Store, e world.Entity) bool {
	p, ok := st.Get(e, PlatformComponentID).(*Platform)
	return ok && p.OneWay
}

// SetOneWay journals the setting as one edit, adding the component on
// first use and leaving unrelated components on the tile intact.
func SetOneWay(d *document.Document, id uuid.UUID, on bool) error {
	const label = "Set one-way platform"
	st, _ := world.StoreOf(d.World())
	e, ok := st.Lookup(id)
	if !ok {
		return fmt.Errorf("missing platform %s", id)
	}
	if info, ok := st.Get(e, world.EditorInfoComponentID).(*world.EditorInfo); ok && info.Locked {
		return fmt.Errorf("locked platform %s", id)
	}
	if _, role := Bounds(st, e); role != Solid || !st.Has(e, world.TransformComponentID) {
		return fmt.Errorf("platform %s needs a solid 2D collider", id)
	}
	if on && GetBody(st, e).Dynamic {
		return fmt.Errorf("dynamic body %s cannot be one-way", id)
	}
	if OneWay(st, e) == on {
		return nil
	}
	return editSetting(d, st, e, label, &Platform{OneWay: on})
}
