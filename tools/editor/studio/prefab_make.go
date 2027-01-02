package studio

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"unicode"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// isPrefabRoot reports whether id heads a prefab that stands in the scene.
func (e *studio) isPrefabRoot(id uuid.UUID) bool {
	root, ok := e.scene.Document.PrefabRoot(id)
	return ok && root == id
}

func (e *studio) anyPrefab(ids []uuid.UUID) bool {
	return e.scene != nil && slices.ContainsFunc(ids, e.scene.Document.IsInstance)
}

// canMakePrefab says why the selection cannot become a prefab.
func (e *studio) canMakePrefab() error {
	if err := e.editObjects(true); err != nil {
		return err
	}
	ids := e.selection()
	if len(ids) == 1 && e.scene.Document.IsInstance(ids[0]) {
		return errors.New("this object is a prefab already")
	}
	if err := e.deletable(); err != nil {
		return err // it is replaced, which a lock forbids too
	}
	switch _, _, sun, land := e.withParts(ids); {
	case sun:
		return errors.New("a scene has one sun: leave it out of the prefab")
	case land:
		return errors.New("a scene has one terrain: leave it out of the prefab")
	}
	return nil
}

func (e *studio) prefabItems() []popupItem {
	return []popupItem{{action{icon: assetKinds[prefabKind].icon, label: "Make a prefab", off: e.canMakePrefab() != nil}, e.askPrefab}}
}

// prefabName makes a file name of the name of an object.
func prefabName(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == ' ' {
			return r
		}
		return -1
	}, name)
	if name = strings.TrimSpace(name); name == "" {
		return "Prefab"
	}
	return name
}

// askPrefab asks for the name of the new prefab and makes it.
func (e *studio) askPrefab() {
	if err := e.canMakePrefab(); err != nil {
		e.fail(err)
		return
	}
	doc, ids := e.scene.Document, slices.Clone(e.selection())
	name, title := "Prefab", "Make a prefab of "+count(len(ids))
	if len(ids) == 1 {
		name = strings.TrimLeft(e.current().name, "~*! ")
		title = "Make a prefab of " + name
	}
	free := prefabName(name)
	for i := 2; ; i++ {
		if taken, err := e.nameTaken("assets/" + free + ".prefab"); err != nil || taken == "" {
			break
		}
		free = fmt.Sprintf("%s %d", prefabName(name), i)
	}
	e.showSheet(&sheet{name: "prefab", title: title, note: "Goes into assets/. The scene then uses the prefab, and you can place more of them",
		ask: "Name of the prefab", text: free, done: "Make prefab",
		foot: []popupItem{{action{label: "Cancel", key: "Esc"}, e.closeSheet}},
		enter: func(text string) error {
			if e.scene == nil || e.scene.Document != doc {
				return errors.New("the scene changed. Close this and try again")
			}
			name, err := assetName(text, "assets", ".prefab")
			if err != nil {
				return err
			}
			if taken, err := e.nameTaken(name); err != nil {
				return err
			} else if taken != "" {
				return fmt.Errorf("%s exists already", taken)
			}
			if err := e.makePrefab(name, ids); err != nil {
				return err
			}
			e.closeSheet()
			return nil
		}})
}

func (e *studio) makePrefab(name string, ids []uuid.UUID) error {
	id, err := e.scene.Document.MakePrefab(name, ids)
	if err != nil {
		return err
	}
	e.group = nil
	e.refresh(id)
	e.remember()
	e.assetsChanged()
	e.status = "Made " + name + "    /    Drag it from the assets to place more"
	e.redraw()
	return nil
}

// duplicatePrefabs places every selected prefab once more, beside the first,
// with its own changes. The copies stay uses of the prefab.
func (e *studio) duplicatePrefabs() (uuid.UUID, error) {
	id := e.current().id
	if err := e.editObjects(true); err != nil {
		return id, err
	}
	doc, picked := e.scene.Document, e.selection()
	if slices.ContainsFunc(picked, func(id uuid.UUID) bool { return !doc.IsInstance(id) }) {
		return id, errors.New("duplicate prefabs and other objects one after the other")
	}
	if _, _, sun, _ := e.withParts(picked); sun {
		return id, errors.New("a scene has one sun")
	}
	step := e.besides(picked)
	var copies []world.Instance
	fresh, seen := map[uuid.UUID]uuid.UUID{}, map[uuid.UUID]bool{}
	for _, id := range picked {
		n, _ := e.find(id)
		in, _, _ := doc.InstanceOf(id)
		if seen[in] {
			return id, errors.New("select one object of the prefab")
		}
		seen[in] = true
		c, err := doc.CopyInstance(in, func(p [3]float32) [3]float32 { return vec(p).Add(e.stepUnder(n.parent, step)) })
		if err != nil {
			return id, err
		}
		copies = append(copies, c)
		fresh[id] = c.ID
	}
	if err := doc.AddInstances("Duplicate", copies); err != nil {
		return id, err
	}
	e.group = nil
	var last uuid.UUID
	for _, old := range picked {
		for _, m := range doc.InstanceMembers(fresh[old]) {
			if root, _ := doc.PrefabRoot(m); root == m {
				fresh[old] = m
				break
			}
		}
		if old == id {
			last = fresh[old]
		}
		if len(picked) > 1 {
			e.group = append(e.group, fresh[old])
		}
	}
	e.status = "Duplicated    /    Drag the copy into place"
	return last, nil
}

// stepUnder turns a step in world axes into one in the space of a parent.
func (e *studio) stepUnder(parent uuid.UUID, step vec) vec {
	p, ok := e.find(parent)
	if !ok {
		return step
	}
	by := p.pose.Rotation.Conjugate().Rotate(step)
	for axis := range 3 {
		if s := p.pose.Scale[axis]; s != 0 {
			by[axis] /= s
		}
	}
	return by
}

func prefabFileName(file string) string { return strings.TrimSuffix(path.Base(file), path.Ext(file)) }
