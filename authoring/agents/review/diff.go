package review

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"maps"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// diff lists field-level changes between two canonical scenes: entity
// component fields, whole entities and components that were added or
// removed, prefab instances and links. Paths match merge conflict paths.
func diff(before, after []byte) ([]Change, error) {
	var docs [2]world.Document
	for i, data := range [][]byte{before, after} {
		if err := json.Unmarshal(data, &docs[i]); err != nil {
			return nil, err
		}
	}
	var out []Change
	add := func(path string, b, a jsontext.Value) {
		b, a = compact(b), compact(a)
		if !bytes.Equal(b, a) {
			out = append(out, Change{path, b, a})
		}
	}
	var ents [2]map[string]world.DocEntity
	for i, doc := range docs {
		ents[i] = map[string]world.DocEntity{}
		for _, e := range doc.Entities {
			ents[i][e.ID] = e
		}
	}
	for _, id := range keys(ents[0], ents[1]) {
		b, inB := ents[0][id]
		a, inA := ents[1][id]
		p := "/entities/" + escape(id)
		if !inB || !inA {
			add(p, encode(inB, b.Components), encode(inA, a.Components))
			continue
		}
		for _, name := range keys(b.Components, a.Components) {
			cb, ca := b.Components[name], a.Components[name]
			cp := p + "/components/" + escape(name)
			var fields [2]map[string]jsontext.Value
			if cb == nil || ca == nil || json.Unmarshal(cb, &fields[0]) != nil || json.Unmarshal(ca, &fields[1]) != nil {
				add(cp, cb, ca)
				continue
			}
			for _, f := range keys(fields[0], fields[1]) {
				add(cp+"/"+escape(f), fields[0][f], fields[1][f])
			}
		}
	}
	var insts [2]map[string]world.DocInstance
	for i, doc := range docs {
		insts[i] = map[string]world.DocInstance{}
		for _, in := range doc.Instances {
			insts[i][in.ID] = in
		}
	}
	for _, id := range keys(insts[0], insts[1]) {
		b, inB := insts[0][id]
		a, inA := insts[1][id]
		add("/instances/"+escape(id), encode(inB, b), encode(inA, a))
	}
	for _, id := range keys(docs[0].Links, docs[1].Links) {
		b, inB := docs[0].Links[id]
		a, inA := docs[1].Links[id]
		add("/links/"+escape(id), encode(inB, b), encode(inA, a))
	}
	return out, nil
}

// keys returns the sorted union of both maps' keys.
func keys[V any](a, b map[string]V) []string {
	set := map[string]bool{}
	for _, m := range []map[string]V{a, b} {
		for k := range m {
			set[k] = true
		}
	}
	return slices.Sorted(maps.Keys(set))
}

func encode(present bool, v any) jsontext.Value {
	if !present {
		return nil
	}
	b, err := json.Marshal(v, json.Deterministic(true))
	if err != nil {
		panic(err) // v came from a validated document
	}
	return b
}

func escape(s string) string { return strings.NewReplacer("~", "~0", "/", "~1").Replace(s) }
