package placement

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/design/placement/tool"
)

// The tool only describes objects. Assign fresh IDs here and resolve links
// after all the objects have been checked, including forward references.
func (p *Plan) populate(items []*tool.Object) error {
	if len(items) == 0 || len(items) > MaxObjects {
		return fmt.Errorf("a placement tool must create 1 to %d objects", MaxObjects)
	}
	ids := map[string]uuid.UUID{}
	objects := make([]object, len(items))
	total := 0
	for i, item := range items {
		if item == nil {
			return errors.New("expected a placement object")
		}
		total += len(item.Components) + len(item.Key)
		if total > 4<<20 {
			return errors.New("placements exceed 4 MiB")
		}
		cs, err := fieldsFor(item)
		if err != nil {
			return fmt.Errorf("object %d: %w", i+1, err)
		}
		objects[i] = object{ID: uuid.NewV7(), Components: cs}
		if item.Key != "" {
			if _, used := ids[item.Key]; used {
				return fmt.Errorf("duplicate object key %q", item.Key)
			}
			ids[item.Key] = objects[i].ID
		}
	}
	for _, obj := range objects {
		cmd, err := command(obj, ids)
		if err != nil {
			return err
		}
		if len(cmd.Name) > 255 {
			return errors.New("object name exceeds 255 bytes")
		}
		p.Commands = append(p.Commands, cmd)
	}
	return p.orderParents()
}

func fieldsFor(item *tool.Object) (components, error) {
	var cs components
	if err := json.Unmarshal([]byte(item.Components), &cs); err != nil || cs == nil {
		return nil, errors.New("use a JSON object with component names and fields")
	}
	for k, v := range cs {
		if k == "" || v == nil {
			return nil, errors.New("expected named components with fields")
		}
	}
	if item.Position != nil {
		var pos [3]float32
		if len(item.Position) != len(pos) {
			return nil, errors.New("expected three coordinates")
		}
		for i, n := range item.Position {
			if !(math.Abs(n) <= math.MaxFloat32) {
				return nil, errors.New("expected finite coordinates")
			}
			pos[i] = float32(n)
		}
		if cs["world.transform"] == nil {
			cs["world.transform"] = map[string]json.RawMessage{}
		}
		cs["world.transform"]["position"] = raw(pos)
	}
	if item.Name != "" {
		cs["world.name"] = map[string]json.RawMessage{"text": raw(item.Name)}
	}
	if len(cs) == 0 {
		return nil, errors.New("an object needs at least one component")
	}
	return cs, nil
}
