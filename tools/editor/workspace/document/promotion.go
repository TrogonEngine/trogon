package document

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// PrefabField distinguishes an inherited value from a scene override.
// Base is the immediate prefab's value after resolving its own variants.
type PrefabField struct {
	Source, Instance, Member uuid.UUID
	Base, Local, Resolved    core.Value
	Overridden, Editable     bool
}

func (d *Document) PrefabField(ref core.FieldRef) (PrefabField, bool) {
	base, ok := d.baseField(ref)
	if !ok {
		return PrefabField{}, false
	}
	l := d.leaves[ref.Entity]
	in := d.original.Instances[l.instance]
	st, _ := world.StoreOf(d.w)
	ct, _ := st.Types().ByID(ref.Component)
	if _, ok := ct.Schema().Field(ref.Field); !ok {
		return PrefabField{}, false
	}
	obj, ok := st.Lookup(ref.Entity)
	if !ok || !st.Has(obj, ref.Component) {
		return PrefabField{}, false
	}
	v, ok := ct.GetField(st.Get(obj, ref.Component), ref.Field)
	if !ok {
		return PrefabField{}, false
	}
	a := PrefabField{Source: in.Prefab, Instance: in.ID, Member: l.base.ID, Base: base, Resolved: v, Editable: !prefabReference(base)}
	if a.Overridden = d.overridden(ref, base, v); a.Overridden {
		a.Local = v
	}
	return a, true
}

// overridden reports whether the scene has a value of its own for a field of
// a prefab instance, which holds v where the prefab has base.
func (d *Document) overridden(ref core.FieldRef, base, v core.Value) bool {
	if local, touched := d.touched[ref]; touched {
		return local || v != base
	}
	l := d.leaves[ref.Entity]
	st, _ := world.StoreOf(d.w)
	ct, ok := st.Types().ByID(ref.Component)
	if !ok || l.base == nil {
		return false
	}
	field, ok := ct.Schema().Field(ref.Field)
	return ok && slices.ContainsFunc(d.original.Instances[l.instance].Overrides, func(o world.Override) bool {
		return o.Entity == l.base.ID && o.Component == ct.Name() && o.Field == field.Name
	})
}

// PrefabImpact is one use of the edited member, in scene coordinates.
// Unchanged entries include variants and instance-specific exceptions.
type PrefabImpact struct {
	Scene, Name   string
	Entity        uuid.UUID
	Before, After core.Value
	Selected      bool
}

type Promotion struct {
	Path      string
	Field     PrefabField
	Instances []PrefabImpact
	doc       *Document
	ref       core.FieldRef
	digest    [32]byte
}

// Only the prefab GUID and member are authoritative. A journal cannot
// supply a filesystem destination. Both images include sparse omissions,
// nested overrides and opaque components for exact undo after reopening.
type promotionEdit struct {
	Source, Member uuid.UUID
	Ref            core.FieldRef
	Before, After  []byte
}

func (d *Document) promotedBytes(f *prefabFiles, ref core.FieldRef, a PrefabField, data []byte) ([]byte, error) {
	sc, err := f.parse(f.assets[a.Source].path, data)
	if err != nil {
		return nil, err
	}
	ct, _ := f.types.ByID(ref.Component)
	field, _ := ct.Schema().Field(ref.Field)
	for i := range sc.Entities {
		e := &sc.Entities[i]
		if e.ID != a.Member {
			continue
		}
		for j := range e.Components {
			c := &e.Components[j]
			if c.Name != ct.Name() {
				continue
			}
			c.Fields = slices.DeleteFunc(c.Fields, func(v world.SceneField) bool { return v.ID == ref.Field })
			c.Fields = append(c.Fields, world.SceneField{ID: ref.Field, Value: a.Resolved})
			sc.Sort()
			return world.MarshalScene(sc, f.types)
		}
	}
	// A nested member belongs to the outer prefab's instance. Promote
	// into that variant's override list, leaving its own source untouched.
	tmp := Document{original: sc}
	if _, err := tmp.expand(f.source, f.types); err != nil {
		return nil, err
	}
	l, ok := tmp.leaves[a.Member]
	if !ok || l.base == nil {
		return nil, fmt.Errorf("no prefab member %s to promote", a.Member)
	}
	in := &sc.Instances[l.instance]
	in.Overrides = slices.DeleteFunc(in.Overrides, func(o world.Override) bool {
		return o.Entity == l.base.ID && o.Component == ct.Name() && o.Field == field.Name
	})
	in.Overrides = append(in.Overrides, world.Override{Entity: l.base.ID, Component: ct.Name(), Field: field.Name, Value: a.Resolved})
	sc.Sort()
	return world.MarshalScene(sc, f.types)
}

// instances maps every surviving use through its entire SubID chain.
// Expansion checks depth and cycles before this walk.
func (f *prefabFiles) instances(sc *world.Scene, source, member uuid.UUID) []uuid.UUID {
	var out []uuid.UUID
	for _, in := range sc.Instances {
		var ids []uuid.UUID
		if in.Prefab == source {
			ids = []uuid.UUID{member}
		} else if child, ok := f.source(in.Prefab); ok {
			ids = f.instances(child, source, member)
		}
		for _, id := range ids {
			if !slices.Contains(in.Removed, id) {
				out = append(out, world.SubID(in.ID, id))
			}
		}
	}
	return out
}

func (f *prefabFiles) with(id uuid.UUID, data []byte) *prefabFiles {
	next := &prefabFiles{root: f.root, assets: maps.Clone(f.assets), types: f.types, scenes: f.scenes, parsed: map[uuid.UUID]*world.Scene{}}
	asset := next.assets[id]
	asset.after = data
	next.assets[id] = asset
	return next
}

func valueAt(sc *world.Scene, ref core.FieldRef, types *world.Types) (core.Value, error) {
	ct, _ := types.ByID(ref.Component)
	for _, e := range sc.Entities {
		if e.ID != ref.Entity {
			continue
		}
		for _, c := range e.Components {
			if c.Name != ct.Name() {
				continue
			}
			for _, field := range c.Fields {
				if field.ID == ref.Field {
					return field.Value, nil
				}
			}
			if v, ok := ct.GetField(ct.New(), ref.Field); ok {
				return v, nil
			}
		}
	}
	return core.Value{}, fmt.Errorf("missing field %s", ref)
}

// ReviewPromotion reads authored scenes including unopened rooms. Live
// snapshots take precedence over their saved counterparts. Nothing is written.
func (d *Document) ReviewPromotion(ref core.FieldRef) (Promotion, error) {
	p, _, err := d.review(ref)
	return p, err
}

func (d *Document) review(ref core.FieldRef) (Promotion, *promotionEdit, error) {
	var p Promotion
	a, ok := d.PrefabField(ref)
	if !ok || !a.Editable || !a.Overridden || a.Resolved == a.Base || d.files == nil {
		return p, nil, fmt.Errorf("no local prefab change to promote for %s", ref)
	}
	f, err := d.readPrefabs()
	if err != nil {
		return p, nil, err
	}
	open := map[string]*Document{}
	for _, peer := range d.projectDocuments() {
		if err := peer.checkSources(f); err != nil {
			return p, nil, err
		}
		if peer != d && peer.prefabWrites[a.Source].path != "" {
			return p, nil, fmt.Errorf("save pending prefab in %s first", peer.path)
		}
		path, err := filepath.Abs(peer.path)
		if err != nil {
			return p, nil, err
		}
		open[path] = peer
	}
	file := f.assets[a.Source]
	if open[file.path] != nil {
		return p, nil, fmt.Errorf("prefab is open for editing: %s", file.path)
	}
	after, err := d.promotedBytes(f, ref, a, file.after)
	if err != nil {
		return p, nil, err
	}
	next := f.with(a.Source, after)
	name, _ := filepath.Rel(d.root, file.path)
	p = Promotion{Path: filepath.ToSlash(name), Field: a, doc: d, ref: ref}
	hash := sha256.New()
	fmt.Fprintf(hash, "%q %x %x", file.path, sha256.Sum256(file.after), sha256.Sum256(after))
	for _, name := range f.scenes {
		path := filepath.Join(d.root, name)
		data, err := os.ReadFile(path)
		if err != nil {
			return p, nil, err
		}
		if peer := open[path]; peer != nil {
			if sha256.Sum256(data) != peer.base {
				return p, nil, fmt.Errorf("%s: %w", name, ErrExternal)
			}
			data, err = peer.Snapshot()
			if err != nil {
				return p, nil, err
			}
		}
		sc, err := f.parse(name, data)
		if err != nil {
			return p, nil, err
		}
		if len(sc.Instances) == 0 {
			continue
		}
		before, _, err := world.Expand(sc, f.source, f.types)
		if err != nil {
			return p, nil, fmt.Errorf("%s: %w", name, err)
		}
		ids := f.instances(sc, a.Source, a.Member)
		if len(ids) == 0 {
			continue
		}
		flat, _, err := world.Expand(sc, next.source, f.types)
		if err != nil {
			return p, nil, err
		}
		fmt.Fprintf(hash, "%q %x", name, sha256.Sum256(data))
		for _, id := range ids {
			key := ref
			key.Entity = id
			old, err := valueAt(before, key, f.types)
			if err != nil {
				return p, nil, err
			}
			v, err := valueAt(flat, key, f.types)
			if err != nil {
				return p, nil, err
			}
			selected := open[path] == d && id == ref.Entity
			label := ""
			if text, err := valueAt(before, core.FieldRef{Entity: id, Component: world.NameComponentID, Field: 1}, f.types); err == nil && text.Kind() == core.KindText {
				label = text.Text().String()
			}
			p.Instances = append(p.Instances, PrefabImpact{name, label, id, old, v, selected})
			fmt.Fprintf(hash, "%s %v %v %t", id, old, v, selected)
		}
	}
	if !slices.ContainsFunc(p.Instances, func(i PrefabImpact) bool { return i.Selected }) {
		return p, nil, fmt.Errorf("selected instance missing from project")
	}
	copy(p.digest[:], hash.Sum(nil))
	return p, &promotionEdit{a.Source, a.Member, ref, file.after, after}, nil
}

// Promote accepts exactly the reviewed effects and stages the prefab
// alongside the owning scene. Save publishes both with the normal guards.
func (d *Document) Promote(plan Promotion) error {
	if plan.doc != d {
		return errors.New("review this prefab first")
	}
	fresh, change, err := d.review(plan.ref)
	if err != nil {
		return err
	}
	if fresh.digest != plan.digest {
		return fmt.Errorf("prefab impact changed, review again: %w", ErrExternal)
	}
	if err := d.applyPromotion(change, false); err != nil {
		return err
	}
	d.current = uint64(d.journal.end) + 1
	return d.appendRecord(record{Label: "Promote prefab field", Promotion: change})
}

type refreshPrefab struct {
	doc           *Document
	files         *prefabFiles
	leaves        map[uuid.UUID]leaf
	apply, revert []core.Command
}

func (d *Document) refreshInherited(label string, commands []core.Command) error {
	d.refreshing = true
	defer func() { d.refreshing = false; d.changes = nil }()
	return d.apply(label, commands)
}

// refreshPrefabs gives every document its new prefab sources and the values
// it inherits from them, or changes none.
func refreshPrefabs(changes []refreshPrefab) error {
	for i, b := range changes {
		if len(b.apply) == 0 {
			continue
		}
		if err := b.doc.refreshInherited("Refresh inherited prefab field", b.apply); err != nil {
			for j := i - 1; j >= 0; j-- {
				if len(changes[j].revert) > 0 {
					err = errors.Join(err, changes[j].doc.refreshInherited("Restore inherited prefab field", changes[j].revert))
				}
			}
			return err
		}
	}
	for _, b := range changes {
		b.doc.leaves, b.doc.prefabs, b.doc.files = b.leaves, b.files.source, b.files
		b.doc.structural++
	}
	return nil
}

// showSources moves the other open documents that use one of the prefabs in
// sources from its before bytes to its after bytes. Their own changes stay.
func (d *Document) showSources(sources map[uuid.UUID]sceneWrite) error {
	var changes []refreshPrefab
	for _, peer := range d.projectDocuments() {
		if peer == d || peer.files == nil {
			continue
		}
		next := peer.files
		for id, w := range sources {
			if peer.files.parsed[id] != nil && bytes.Equal(peer.files.assets[id].after, w.before) {
				next = next.with(id, w.after)
			}
		}
		if next == peer.files {
			continue
		}
		tmp := Document{w: peer.w, original: peer.original}
		flat, err := tmp.expand(next.source, next.types)
		if err != nil {
			return errors.Join(err, next.err)
		}
		batch := refreshPrefab{doc: peer, leaves: tmp.leaves, files: next}
		for _, e := range flat.Entities {
			l := tmp.leaves[e.ID]
			if l.base == nil {
				continue
			}
			for _, c := range l.base.Components {
				ct, ok := next.types.ByName(c.Name)
				if !ok || !c.Known() {
					continue
				}
				for _, f := range ct.Schema().Fields {
					ref := core.FieldRef{Entity: e.ID, Component: ct.ID(), Field: f.ID}
					v, _ := tmp.baseField(ref)
					if was, ok := peer.baseField(ref); !ok || was == v {
						continue
					}
					field, ok := peer.PrefabField(ref)
					if !ok || field.Overridden || field.Resolved == v {
						continue
					}
					batch.apply = append(batch.apply, core.Command{Field: ref, Value: v})
					batch.revert = append(batch.revert, core.Command{Field: ref, Value: field.Resolved})
				}
			}
		}
		changes = append(changes, batch)
	}
	return refreshPrefabs(changes)
}

// withdrawPromotions takes the prefab changes that d has not saved out of
// the other open documents, before d goes.
func (d *Document) withdrawPromotions() error {
	if len(d.prefabWrites) == 0 {
		return nil
	}
	sources := make(map[uuid.UUID]sceneWrite, len(d.prefabWrites))
	for id, w := range d.prefabWrites {
		sources[id] = sceneWrite{path: w.path, before: w.after, after: w.before}
	}
	return d.showSources(sources)
}

func (d *Document) applyPromotion(change *promotionEdit, undo bool) error {
	a, ok := d.PrefabField(change.Ref)
	if !ok || !a.Editable || a.Source != change.Source || a.Member != change.Member || d.files == nil {
		return ErrExternal
	}
	f, err := d.readPrefabs()
	if err != nil {
		return err
	}
	file, err := f.file(a.Source)
	if err != nil {
		return err
	}
	before, after := change.Before, change.After
	if undo {
		before, after = after, before
	}
	if !bytes.Equal(file.after, before) {
		return fmt.Errorf("prefab %s: %w", a.Source, ErrExternal)
	}
	// Rebuild from the approved field. A replay may not smuggle unrelated
	// scene contents into the source file.
	regenerated, err := d.promotedBytes(f, change.Ref, a, change.Before)
	if err != nil {
		return err
	}
	if !bytes.Equal(regenerated, change.After) {
		return fmt.Errorf("stale promotion for %s: %w", change.Ref, ErrExternal)
	}
	var changes []refreshPrefab
	for _, peer := range d.projectDocuments() {
		if peer.files == nil || peer.files.parsed[a.Source] == nil {
			continue
		}
		if peer != d && peer.prefabWrites[a.Source].path != "" {
			return ErrExternal
		}
		if err := peer.checkSources(f); err != nil {
			return err
		}
		next := f.with(a.Source, after)
		tmp := Document{w: peer.w, original: peer.original}
		if _, err := tmp.expand(next.source, next.types); err != nil {
			return err
		}
		batch := refreshPrefab{doc: peer, leaves: tmp.leaves, files: next}
		for _, id := range f.instances(peer.original, a.Source, a.Member) {
			if peer == d && id == change.Ref.Entity {
				continue
			}
			ref := change.Ref
			ref.Entity = id
			field, ok := peer.PrefabField(ref)
			if !ok {
				return fmt.Errorf("missing prefab value %s", ref)
			}
			if field.Overridden {
				continue
			}
			v, ok := tmp.baseField(ref)
			if !ok {
				return fmt.Errorf("missing new prefab base %s", ref)
			}
			if field.Resolved != v {
				batch.apply = append(batch.apply, core.SetField(id, ref.Component, ref.Field, v))
				batch.revert = append(batch.revert, core.SetField(id, ref.Component, ref.Field, field.Resolved))
			}
		}
		changes = append(changes, batch)
	}
	if err := refreshPrefabs(changes); err != nil {
		return err
	}
	d.touched[change.Ref] = undo
	if d.prefabWrites == nil {
		d.prefabWrites = map[uuid.UUID]sceneWrite{}
	}
	if bytes.Equal(after, file.before) {
		delete(d.prefabWrites, a.Source)
	} else {
		file.after = after
		d.prefabWrites[a.Source] = file
	}
	return nil
}
