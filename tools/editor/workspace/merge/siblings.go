package merge

import (
	"cmp"
	"encoding/json/v2"
	"fmt"
	"maps"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

const siblingOrder = "world.sibling_order"

// Only distinct new children from opposite sides can trigger a rekey.
// In particular a UUID conflict or a pre-existing tie is not an insert.
// Run after structural choices so even an edited neighbour bounds the gap.
func fixSiblingKeys(out, b, o, t []world.DocEntity) error {
	if !hasSiblingKeys(o) || !hasSiblingKeys(t) {
		return nil
	}
	const (
		base = 1 << iota
		ours
		theirs
	)
	origin := make(map[string]int, len(out))
	for i, es := range [][]world.DocEntity{b, o, t} {
		for _, e := range es {
			origin[e.ID] |= 1 << i
		}
	}
	type child struct {
		entity *world.DocEntity
		parent uuid.UUID
		key    string
		source int
	}
	children := make([]child, 0, len(out))
	for i := range out {
		e := &out[i]
		var link struct {
			Entity uuid.UUID `json:"entity"`
		}
		if raw, ok := e.Components[parent]; ok {
			if err := json.Unmarshal(raw, &link); err != nil {
				return err
			}
		}
		var order struct {
			Key string `json:"key"`
		}
		if raw, ok := e.Components[siblingOrder]; ok {
			if err := json.Unmarshal(raw, &order); err != nil {
				return err
			}
		}
		source := origin[e.ID]
		if order.Key == "" {
			id, err := uuid.Parse(e.ID)
			if err != nil {
				return err
			}
			order.Key = world.SiblingKey(id, nil)
			source = base // a virtual key is a bound, never an insertion request
		}
		children = append(children, child{e, link.Entity, order.Key, source})
	}
	slices.SortFunc(children, func(a, b child) int {
		return cmp.Or(a.parent.Compare(b.parent), cmp.Compare(a.key, b.key), cmp.Compare(a.entity.ID, b.entity.ID))
	})
	for i := 0; i < len(children); {
		first := children[i]
		end := i + 1
		hasOurs := first.source == ours
		for end < len(children) && children[end].parent == first.parent && children[end].key == first.key {
			hasOurs = hasOurs || children[end].source == ours
			end++
		}
		if hasOurs && end-i > 1 {
			left, right := first.key, ""
			if end < len(children) && children[end].parent == first.parent {
				right = children[end].key
			}
			for _, c := range children[i:end] {
				if c.source != theirs {
					continue
				}
				key, err := world.BetweenSiblingKeys(left, right)
				if err != nil {
					return fmt.Errorf("insert child %s: %w", c.entity.ID, err)
				}
				c.entity.Components = maps.Clone(c.entity.Components)
				c.entity.Components[siblingOrder] = encoded(map[string]string{"key": key})
				left = key
			}
		}
		i = end
	}
	return nil
}

func hasSiblingKeys(es []world.DocEntity) bool {
	for _, e := range es {
		if _, ok := e.Components[siblingOrder]; ok {
			return true
		}
	}
	return false
}
