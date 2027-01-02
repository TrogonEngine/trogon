package document

import (
	"fmt"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

type fieldReader interface {
	world.Schemed
	GetField(core.FieldID) (core.Value, bool)
}

// ComponentClipboard stores authored fields by value. No store pointer
// survives archetype changes, removal or unloading the source scene.
type ComponentClipboard struct {
	component core.ComponentID
	fields    []componentField
}

type componentField struct {
	id    core.FieldID
	value core.Value
}

func (c ComponentClipboard) Component() core.ComponentID { return c.component }

func componentValues(src fieldReader) ComponentClipboard {
	schema := src.Schema()
	c := ComponentClipboard{component: schema.ID}
	for _, f := range schema.Fields {
		if f.Class == core.Authored {
			v, _ := src.GetField(f.ID)
			c.fields = append(c.fields, componentField{f.ID, v})
		}
	}
	return c
}

// CopyComponent currently accepts value-only components. Parent links
// and asset references need their own destination-specific validation.
func (d *Document) CopyComponent(id uuid.UUID, component core.ComponentID) (ComponentClipboard, error) {
	if component != world.TransformComponentID && component != gfx.SceneLightComponentID {
		return ComponentClipboard{}, fmt.Errorf("unsupported component %d", component)
	}
	st, _ := world.StoreOf(d.w)
	obj, ok := st.Lookup(id)
	if !ok {
		return ComponentClipboard{}, fmt.Errorf("missing entity %s", id)
	}
	src, ok := st.Get(obj, component).(fieldReader)
	if !ok {
		return ComponentClipboard{}, fmt.Errorf("missing component %d on %s", component, id)
	}
	return componentValues(src), nil
}

func (d *Document) ResetTransforms(ids []uuid.UUID) error {
	return d.PasteComponent(ids, componentValues(new(world.IdentityTransform())), "Reset transform")
}

// PasteComponent changes only existing components, as a single undo step.
func (d *Document) PasteComponent(ids []uuid.UUID, c ComponentClipboard, label string) error {
	if len(c.fields) == 0 || len(ids) == 0 {
		return fmt.Errorf("empty component or selection")
	}
	st, _ := world.StoreOf(d.w)
	var batch []core.Command
	for _, id := range ids {
		obj, ok := st.Lookup(id)
		if !ok {
			return fmt.Errorf("missing entity %s", id)
		}
		if info, ok := st.Get(obj, world.EditorInfoComponentID).(*world.EditorInfo); ok && info.Locked {
			return fmt.Errorf("locked entity %s", id)
		}
		dst, ok := st.Get(obj, c.component).(fieldReader)
		if !ok {
			return fmt.Errorf("missing component %d on %s", c.component, id)
		}
		for _, f := range c.fields {
			if old, _ := dst.GetField(f.id); old != f.value {
				batch = append(batch, core.SetField(id, c.component, f.id, f.value))
			}
		}
	}
	if len(batch) == 0 {
		return nil
	}
	return d.Edit(label, batch...)
}
