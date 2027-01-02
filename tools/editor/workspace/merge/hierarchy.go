package merge

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"maps"
	"slices"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

const parent = "world.parent"

func (m *merger) entities(p string, b, o, t []world.DocEntity) []world.DocEntity {
	out := combine(m, p, b, o, t, func(v world.DocEntity) string { return v.ID }, func(path string, a [3]world.DocEntity) world.DocEntity {
		return world.DocEntity{ID: a[0].ID, Components: m.object(path+"/components", [3]map[string]jsontext.Value{a[0].Components, a[1].Components, a[2].Components}, m.component)}
	})
	// The merged graph can contain cycles even if each input is a tree.
	// Restore the original links for unresolved moves, preserving other fields.
	links := map[string][3]jsontext.Value{}
	for i, list := range [][]world.DocEntity{b, o, t} {
		for _, e := range list {
			v := links[e.ID]
			v[i] = e.Components[parent]
			links[e.ID] = v
		}
	}
	before := len(m.conflicts)
	var moves []Conflict
	for _, cycle := range cycles(out) {
		for _, i := range cycle {
			e := &out[i]
			vals := links[e.ID]
			if bytes.Equal(e.Components[parent], vals[0]) {
				continue
			}
			path := p + "/" + e.ID + "/cycle"
			moves = append(moves, Conflict{path, "parent cycle", vals[0], vals[1], vals[2]})
			side := m.choose(path, "parent cycle", vals)
			replacement := vals[0]
			if side == Ours {
				replacement = vals[1]
			} else if side == Theirs {
				replacement = vals[2]
			}
			e.Components = maps.Clone(e.Components)
			if replacement == nil {
				delete(e.Components, parent)
			} else {
				e.Components[parent] = replacement
			}
		}
	}
	if len(cycles(out)) > 0 {
		if len(moves) == 0 {
			moves = append(moves, Conflict{Path: p, Reason: "base hierarchy contains a cycle"})
		}
		m.conflicts = append(m.conflicts[:before], moves...)
		return o
	}
	if ct, ok := m.types.ByName(siblingOrder); ok && ct.ID() == world.SiblingOrderComponentID && m.orderErr == nil {
		m.orderErr = fixSiblingKeys(out, b, o, t)
	}
	return out
}

// Walk each edge at most once, including very deep input hierarchies.
func cycles(es []world.DocEntity) [][]int {
	index := map[string]int{}
	for i, e := range es {
		index[e.ID] = i
	}
	done := make([]bool, len(es))
	var result [][]int
	for i := range es {
		if done[i] {
			continue
		}
		var path []int
		for j := i; ; {
			if done[j] {
				if start := slices.Index(path, j); start >= 0 {
					result = append(result, path[start:])
				}
				break
			}
			done[j] = true
			path = append(path, j)
			raw := es[j].Components[parent]
			if raw == nil {
				break
			}
			var link struct {
				Entity string `json:"entity"`
			}
			if json.Unmarshal(raw, &link) != nil {
				break
			}
			next, ok := index[link.Entity]
			if !ok {
				break
			}
			j = next
		}
	}
	return result
}
