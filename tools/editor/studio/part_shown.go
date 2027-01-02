package studio

import (
	"slices"
	"strings"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// shownWhen says which other fields decide whether a field does anything.
// The inspectors leave out one that does nothing now. A rule names fields of
// the same component: "type=spot|disc" is one of these choices, "limited=on"
// a switch and "f_stop>0" a number. All conditions of a rule must hold;
// " or " starts another rule. A field without a rule always shows.
var shownWhen = map[string]string{
	"gfx.light/inner":      "type=spot",
	"gfx.light/outer":      "type=spot",
	"gfx.light/pattern":    "type=spot",
	"gfx.light/width":      "type=rect|disc",
	"gfx.light/height":     "type=rect",
	"gfx.light/two_sided":  "type=rect|disc",
	"gfx.light/volumetric": "type=point|spot",

	"gfx.sun/shadow_distance": "shadows=on",

	"gfx.fog/max_opacity":        "volumetric=off",
	"gfx.fog/sun_shafts":         "volumetric=on",
	"gfx.fog/sun_shaft_distance": "volumetric=on",
	"gfx.fog/distance":           "volumetric=on",
	"gfx.fog/steps":              "volumetric=on",
	"gfx.fog/anisotropy":         "volumetric=on",

	"gfx.lens/min_ev":            "auto_exposure=on",
	"gfx.lens/max_ev":            "auto_exposure=on",
	"gfx.lens/speed_up":          "auto_exposure=on",
	"gfx.lens/speed_down":        "auto_exposure=on",
	"gfx.lens/focus_distance":    "f_stop>0",
	"gfx.lens/max_motion_pixels": "motion_blur>0",
	"gfx.lens/motion_start":      "motion_blur>0",

	"physics.collider/half_extents": "shape=box",
	"physics.collider/radius":       "shape=sphere|capsule",
	"physics.collider/height":       "shape=capsule",
	"physics.collider/mesh":         "shape=mesh|hull|compound",

	"physics.joint/axis":      "kind=ball|hinge|slider",
	"physics.joint/rest":      "kind=fixed|ball|hinge|slider",
	"physics.joint/limited":   "kind=ball|hinge|slider",
	"physics.joint/min":       "kind=ball|hinge|slider limited=on or kind=distance",
	"physics.joint/max":       "kind=ball|hinge|slider limited=on or kind=distance",
	"physics.joint/swing":     "kind=ball limited=on",
	"physics.joint/length":    "kind=distance",
	"physics.joint/frequency": "kind=distance or kind=hinge|slider motor=position",
	"physics.joint/damping":   "kind=distance or kind=hinge|slider motor=position",
	"physics.joint/motor":     "kind=hinge|slider",
	"physics.joint/target":    "kind=hinge|slider motor=speed|position",
	"physics.joint/max_force": "kind=hinge|slider motor=speed|position",
}

// counts reports whether a field does something on any object of the
// inspector.
func (e *studio) counts(ct *world.ComponentType, f *core.FieldSchema) bool {
	rule := shownWhen[ct.Name()+"/"+f.Name]
	if rule == "" {
		return true
	}
	st := e.store()
	return slices.ContainsFunc(e.selectedObjects(), func(obj world.Entity) bool { return fieldCounts(rule, ct, st.Get(obj, ct.ID())) })
}

func fieldCounts(rule string, ct *world.ComponentType, component any) bool {
	for r := range strings.SplitSeq(rule, " or ") {
		if !slices.ContainsFunc(strings.Fields(r), func(c string) bool { return !conditionHolds(c, ct, component) }) {
			return true
		}
	}
	return false
}

func conditionHolds(condition string, ct *world.ComponentType, component any) bool {
	at := strings.IndexAny(condition, "=>")
	i := slices.IndexFunc(ct.Schema().Fields, func(f core.FieldSchema) bool { return f.Name == condition[:at] })
	if i < 0 {
		return true
	}
	f := &ct.Schema().Fields[i]
	v, _ := ct.GetField(component, f.ID)
	if condition[at] == '>' {
		return partLane(v, 0) > 0
	}
	now := map[bool]string{true: "on", false: "off"}[f.Kind == core.KindBool && v.Bool()]
	if names := strings.Split(f.Enum, "|"); f.Kind == core.KindUint && v.Uint() < uint64(len(names)) {
		now = names[v.Uint()]
	}
	return slices.Contains(strings.Split(condition[at+1:], "|"), now)
}
