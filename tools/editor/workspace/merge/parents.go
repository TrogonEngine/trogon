package merge

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"maps"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Entities and instances merge one by one, and each can hang from the other:
// an instance from an entity, an entity from a member of an instance. These
// passes check the parents of the whole merged scene.
//
// The scene does not list the members of its instances, and the merge must
// give the same result wherever it runs, so it reads no prefabs. A member
// that no override, removal or added entity names may belong to any instance
// that every version naming it holds. Where one of those was deleted, or
// would close a cycle, the merge asks rather than guess.

// tree indexes the parents of one version of the scene. Objects are named by
// their merge path, "/entities/<id>" or "/instances/<id>".
type tree struct {
	doc     *world.Document
	paths   []string
	objects map[string]int
	parents map[string]string  // ID of the parent, absent without one
	named   map[string]bool    // the values of parents
	added   map[string]string  // instance of an added entity
	members map[string]owner   // by scene ID, those the versions name
	unnamed map[string][]owner // cache of owners
}

// owner is an object that a parent ID stands for or belongs to: an entity,
// an instance, or one entity of an instance.
type owner struct {
	path     string
	instance string
	added    string
	member   string
}

func newTree(doc *world.Document) *tree {
	t := &tree{doc: doc, objects: map[string]int{}, parents: map[string]string{}, named: map[string]bool{}, added: map[string]string{}, unnamed: map[string][]owner{}}
	put := func(path string, i int, parent string) {
		t.paths = append(t.paths, path)
		t.objects[path] = i
		if parent != "" {
			t.parents[path] = parent
			t.named[parent] = true
		}
	}
	for i, e := range doc.Entities {
		put("/entities/"+e.ID, i, parentLink(e))
	}
	for i, in := range doc.Instances {
		put("/instances/"+in.ID, i, in.Parent)
		for _, e := range in.Added {
			t.added[e.ID] = in.ID
		}
	}
	return t
}

func parentLink(e world.DocEntity) string {
	var link struct {
		Entity uuid.UUID `json:"entity"`
	}
	if raw := e.Components[parent]; raw == nil || json.Unmarshal(raw, &link) != nil || link.Entity == (uuid.UUID{}) {
		return ""
	}
	return link.Entity.String()
}

// has reports whether the version holds the object.
func (t *tree) has(o owner) bool {
	if o.instance == "" {
		_, ok := t.objects[o.path]
		return ok
	}
	i, ok := t.objects["/instances/"+o.instance]
	switch {
	case !ok:
		return false
	case o.added != "":
		return t.added[o.added] == o.instance
	case o.member != "":
		return !slices.Contains(t.doc.Instances[i].Removed, o.member)
	}
	return true
}

// value is the object for the list of conflicts, nil without it.
func (t *tree) value(o owner) jsontext.Value {
	if o.member != "" {
		if _, ok := t.objects["/instances/"+o.instance]; !ok {
			return nil
		}
		return encoded(map[string]bool{"removed": !t.has(o)})
	}
	switch {
	case !t.has(o):
		return nil
	case o.instance == "":
		return encoded(t.doc.Entities[t.objects[o.path]])
	case o.added != "":
		return encoded(*addedEntity(t.doc.Instances[t.objects["/instances/"+o.instance]], o.added))
	}
	return encoded(t.doc.Instances[t.objects[o.path]])
}

func addedEntity(in world.DocInstance, id string) *world.DocEntity {
	i := slices.IndexFunc(in.Added, func(e world.DocEntity) bool { return e.ID == id })
	return &in.Added[i]
}

// link returns what the version stores as the parent of an object.
func (t *tree) link(path string) jsontext.Value {
	i, ok := t.objects[path]
	switch {
	case !ok || t.parents[path] == "":
		return nil
	case isInstance(path):
		return encoded(t.doc.Instances[i].Parent)
	}
	return t.doc.Entities[i].Components[parent]
}

func isInstance(path string) bool { return len(path) > 11 && path[:11] == "/instances/" }

// setLink writes what link returned for the object of another version.
func (t *tree) setLink(path string, raw jsontext.Value) {
	i := t.objects[path]
	if isInstance(path) {
		in := &t.doc.Instances[i]
		if in.Parent = ""; raw != nil {
			_ = json.Unmarshal(raw, &in.Parent)
		}
		return
	}
	e := &t.doc.Entities[i]
	e.Components = maps.Clone(e.Components)
	if raw == nil {
		delete(e.Components, parent)
	} else {
		e.Components[parent] = raw
	}
}

// versions are base, ours and theirs.
type versions struct {
	trees [3]*tree
	// ids holds the IDs of prefab entities that any version names, by prefab.
	ids map[string]map[string]bool
}

func newVersions(docs *[3]world.Document) *versions {
	v := &versions{ids: map[string]map[string]bool{}}
	for i := range docs {
		t := newTree(&docs[i])
		v.trees[i] = t
		for _, in := range t.doc.Instances {
			ids := v.ids[in.Prefab]
			if ids == nil {
				ids = map[string]bool{}
				v.ids[in.Prefab] = ids
			}
			for _, id := range in.Removed {
				ids[id] = true
			}
			for _, o := range in.Overrides {
				ids[o.Entity] = true
			}
			for _, e := range in.Added {
				if p := parentLink(e); p != "" && t.added[p] == "" {
					ids[p] = true
				}
			}
		}
	}
	return v
}

// member returns the named member of an instance of t with this scene ID.
func (v *versions) member(t *tree, id string) (owner, bool) {
	if t.members == nil {
		t.members = map[string]owner{}
		for _, in := range t.doc.Instances {
			root, err := uuid.Parse(in.ID)
			if err != nil {
				continue
			}
			for id := range v.ids[in.Prefab] {
				if member, err := uuid.Parse(id); err == nil {
					t.members[world.SubID(root, member).String()] = owner{path: "/instances/" + in.ID + "/removed/" + escape(id), instance: in.ID, member: id}
				}
			}
		}
	}
	o, ok := t.members[id]
	return o, ok
}

// owners returns what the parent ID named by version s stands for, or every
// instance it may belong to. It returns none for a parent in another scene.
func (v *versions) owners(s int, id string) []owner {
	t := v.trees[s]
	for _, t := range v.trees {
		if _, ok := t.doc.Links[id]; ok {
			return nil
		}
	}
	if o := (owner{path: "/entities/" + id}); t.has(o) {
		return []owner{o}
	}
	if in, ok := t.added[id]; ok {
		return []owner{{path: "/instances/" + in + "/added/" + escape(id), instance: in, added: id}}
	}
	if o, ok := v.member(t, id); ok {
		return []owner{o}
	}
	out, ok := t.unnamed[id]
	if !ok {
		for _, in := range t.doc.Instances {
			o := owner{path: "/instances/" + in.ID, instance: in.ID}
			if !slices.ContainsFunc(v.trees[:], func(t *tree) bool { return t.named[id] && !t.has(o) }) {
				out = append(out, o)
			}
		}
		t.unnamed[id] = out
	}
	return out
}

// source returns the version that alone gave an object its parent: 1 or 2,
// 0 when it is still that of the base, or 3 when both sides agree.
func (v *versions) source(path, id string) int {
	ours, theirs := v.trees[1].parents[path] == id, v.trees[2].parents[path] == id
	switch {
	case ours && theirs:
		return 3
	case ours:
		return 1
	case theirs:
		return 2
	}
	return 0
}

// parents makes sure that every parent of out exists and that none is below
// its own child, where the versions alone were sound.
func (m *merger) parents(docs *[3]world.Document, out *world.Document) {
	v := newVersions(docs)
	// They can still be the slices of one version.
	out.Entities, out.Instances = slices.Clone(out.Entities), slices.Clone(out.Instances)
	m.missingParents(v, out)
	if m.instanceCycles(v, out) {
		m.missingParents(v, out)
	}
}

// missingParents finds objects that one side hung from what the other side
// deleted. The choice is about the deleted object: it stays, or it goes and
// takes the change of its new child with it.
func (m *merger) missingParents(v *versions, out *world.Document) {
	restored, dead, reverted := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for changed := true; changed; {
		changed = false
		cur := newTree(out)
		for _, child := range cur.paths {
			id := cur.parents[child]
			if id == "" || cur.has(owner{path: "/entities/" + id}) || cur.added[id] != "" {
				continue
			}
			s := v.source(child, id)
			if s == 3 {
				continue // missing in both sides, if at all
			}
			kept, asked := false, false
			for _, o := range v.owners(s, id) {
				if cur.has(o) {
					kept = true
					continue
				}
				if o.instance != "" && !cur.has(owner{path: "/instances/" + o.instance}) {
					o = owner{path: "/instances/" + o.instance, instance: o.instance}
				}
				asked = true
				if dead[o.path] {
					continue
				}
				if restored[o.path] {
					kept = true
					continue
				}
				from := v.trees[s]
				switch m.chooseOnce(o.path, "delete versus edit", [3]jsontext.Value{v.trees[0].value(o), v.trees[1].value(o), v.trees[2].value(o)}) {
				case Ours:
					from = v.trees[1]
				case Theirs:
					from = v.trees[2]
				}
				if from.has(o) {
					restore(out, from, o)
					restored[o.path], kept, changed = true, true, true
				}
			}
			if kept || !asked {
				continue
			}
			changed = true
			other := v.trees[0]
			if s != 0 {
				other = v.trees[3-s]
			}
			_, held := other.objects[child]
			switch {
			case s != 0 && !held:
				dead[child] = true
			case s != 0 && !reverted[child]:
				reverted[child] = true
				cur.setLink(child, other.link(child))
			default: // every place it had is gone
				cur.setLink(child, nil)
			}
		}
		out.Entities = slices.DeleteFunc(out.Entities, func(e world.DocEntity) bool { return dead["/entities/"+e.ID] })
		out.Instances = slices.DeleteFunc(out.Instances, func(in world.DocInstance) bool { return dead["/instances/"+in.ID] })
	}
}

// restore puts an object of a version back into out.
func restore(out *world.Document, from *tree, o owner) {
	if o.instance == "" {
		out.Entities = append(out.Entities, from.doc.Entities[from.objects[o.path]])
		return
	}
	source := from.doc.Instances[from.objects["/instances/"+o.instance]]
	i := slices.IndexFunc(out.Instances, func(in world.DocInstance) bool { return in.ID == o.instance })
	switch {
	case o.added != "":
		out.Instances[i].Added = append(slices.Clone(out.Instances[i].Added), *addedEntity(source, o.added))
	case o.member != "":
		out.Instances[i].Removed = slices.DeleteFunc(slices.Clone(out.Instances[i].Removed), func(id string) bool { return id == o.member })
	default:
		out.Instances = append(out.Instances, source)
	}
}

// chooseOnce is choose for an object that may be in the list already.
func (m *merger) chooseOnce(path, reason string, vals [3]jsontext.Value) Side {
	if slices.ContainsFunc(m.conflicts, func(c Conflict) bool { return c.Path == path }) {
		return ""
	}
	return m.choose(path, reason, vals)
}

// instanceCycles finds moves of both sides that together hang an object from
// itself by way of a prefab instance, and reports whether it changed any.
// Cycles of entities alone are resolved in [merger.entities].
func (m *merger) instanceCycles(v *versions, out *world.Document) bool {
	if len(out.Instances) == 0 {
		return false
	}
	before := len(m.conflicts)
	cur := newTree(out)
	var moves []Conflict
	moved := v.instanceCycles(cur)
	for _, path := range moved {
		c := Conflict{path + "/cycle", "parent cycle", v.trees[0].link(path), v.trees[1].link(path), v.trees[2].link(path)}
		moves = append(moves, c)
		switch m.choose(c.Path, c.Reason, [3]jsontext.Value{c.Base, c.Ours, c.Theirs}) {
		case Ours:
			cur.setLink(path, c.Ours)
		case Theirs:
			cur.setLink(path, c.Theirs)
		default:
			cur.setLink(path, c.Base)
		}
	}
	if len(moved) == 0 {
		return false
	}
	if len(v.instanceCycles(newTree(out))) > 0 {
		// The choices still contradict each other: ask again.
		m.conflicts = append(m.conflicts[:before], moves...)
		for _, c := range moves {
			cur.setLink(c.Path[:len(c.Path)-len("/cycle")], c.Base)
		}
	}
	return true
}

// instanceCycles returns the moved objects of cur that are on a cycle with
// moves from both sides. Each side alone is a tree, so a cycle without
// those is only a member whose instance is not certain.
func (v *versions) instanceCycles(cur *tree) []string {
	source := make(map[string]int, len(cur.parents))
	sides := 0
	for path, id := range cur.parents {
		if id == v.trees[0].parents[path] {
			continue
		}
		s := v.source(path, id)
		if source[path] = s; s != 3 {
			sides |= s
		}
	}
	if sides != 3 {
		return nil
	}
	above := func(path string) []string {
		id := cur.parents[path]
		if id == "" {
			return nil
		}
		if o := (owner{path: "/entities/" + id}); cur.has(o) {
			return []string{o.path}
		}
		if in := cur.added[id]; in != "" {
			return []string{"/instances/" + in}
		}
		s := v.source(path, id)
		if s == 3 {
			s = 1
		}
		var up []string
		for _, o := range v.owners(s, id) {
			if p := "/instances/" + o.instance; o.instance != "" && p != path && cur.has(o) {
				up = append(up, p)
			}
		}
		return up
	}
	// Tarjan's strongly connected components.
	type mark struct {
		index, low int
		open       bool
	}
	marks := make(map[string]*mark, len(cur.paths))
	var stack, out []string
	var visit func(string) *mark
	visit = func(path string) *mark {
		k := &mark{len(marks), len(marks), true}
		marks[path] = k
		stack = append(stack, path)
		for _, up := range above(path) {
			if o := marks[up]; o == nil {
				k.low = min(k.low, visit(up).low)
			} else if o.open {
				k.low = min(k.low, o.index)
			}
		}
		if k.low == k.index {
			i := len(stack) - 1
			for ; stack[i] != path; i-- {
			}
			sides := 0
			for _, p := range stack[i:] {
				marks[p].open = false
				if s := source[p]; s != 3 {
					sides |= s
				}
			}
			if sides == 3 {
				for _, p := range stack[i:] {
					if source[p] != 0 {
						out = append(out, p)
					}
				}
			}
			stack = stack[:i]
		}
		return k
	}
	for _, path := range cur.paths {
		if marks[path] == nil {
			visit(path)
		}
	}
	slices.Sort(out)
	return out
}
