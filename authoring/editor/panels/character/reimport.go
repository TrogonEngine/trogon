package character

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/qmuntal/gltf"
	"github.com/trogonengine/trogon/actors/characters"
)

// ReimportItem is a reference in the open preset, with replacement
// candidates from the current library. The full assembly decides validity.
type ReimportItem struct {
	Kind, Name string
	Uses       []string
	Choices    []string
	Missing    bool
	Changed    bool
}

// ReimportReview is read-only. Discard it to cancel, including after a
// simulation. A preview can be applied only to the reviewed files.
type ReimportReview struct {
	editor   *Editor
	revision uint64
	items    []ReimportItem
	files    map[string][32]byte
	clips    map[string]ClipChoice
}

func (r *ReimportReview) Items() []ReimportItem {
	out := slices.Clone(r.items)
	for i := range out {
		out[i].Choices = slices.Clone(out[i].Choices)
		out[i].Uses = slices.Clone(out[i].Uses)
	}
	return out
}

type importedPart struct {
	slot   string
	morphs []string
}

// Read the individual names even when a broken attachment would make a
// normal import stop before finding the other missing references.
func inspectParts(s *source, name string, parts map[string]importedPart, joints map[string]bool) {
	d := s.doc
	for _, skin := range d.Skins {
		if skin == nil {
			continue
		}
		for _, i := range skin.Joints {
			if i >= 0 && i < len(d.Nodes) && d.Nodes[i] != nil {
				joints[d.Nodes[i].Name] = true
			}
		}
	}
	for _, n := range d.Nodes {
		if n == nil || n.Mesh == nil || *n.Mesh < 0 || *n.Mesh >= len(d.Meshes) || d.Meshes[*n.Mesh] == nil {
			continue
		}
		meta, _ := n.Extras.(map[string]any)
		slot, _ := meta["slot"].(string)
		extras, _ := d.Meshes[*n.Mesh].Extras.(map[string]any)
		names, _ := extras["targetNames"].([]any)
		part := importedPart{slot: slot}
		for _, v := range names {
			if m, ok := v.(string); ok && m != "" {
				part.morphs = append(part.morphs, m)
			}
		}
		parts[name+"#"+n.Name] = part
	}
}

func visitMorphs(p *Preset, visit func(*string, string)) {
	for i := range p.Lines {
		l := &p.Lines[i]
		for j := range l.Script.Expression {
			visit(&l.Script.Expression[j].Morph, l.ID+" / expression")
		}
		for j := range l.Script.Speech.Cues {
			visit(&l.Script.Speech.Cues[j].Viseme, l.ID+" / speech")
		}
		for j := range l.Script.Speech.Mouth {
			visit(&l.Script.Speech.Mouth[j], l.ID+" / mouth")
		}
		visit(&l.Script.Blink.Morph, l.ID+" / blink")
	}
}

type references map[string][]string

func (m references) add(name, use string) {
	if name != "" && !slices.Contains(m[name], use) {
		m[name] = append(m[name], use)
	}
}

// ReviewReimport inventories referenced names before attempting assembly.
// A broken source can affect several dialogue lines and slots at once.
func (e *Editor) ReviewReimport() (*ReimportReview, error) {
	p := e.preset
	r := &ReimportReview{editor: e, revision: e.Revision(), files: map[string][32]byte{}, clips: map[string]ClipChoice{}}
	parts := map[string]importedPart{}
	var joints map[string]bool
	targets := map[string]bool{}
	dir := p.Library
	if dir == "" {
		dir = "."
	}
	worn := p.sources()
	files := slices.Clone(worn)
	entries, err := fs.ReadDir(e.fsys, dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for _, en := range entries {
		name := path.Join(dir, en.Name())
		if en.Type().IsRegular() && IsSource(name) && !slices.Contains(files, name) {
			files = append(files, name)
		}
	}
	for _, name := range files {
		s, err := readSource(e.fsys, name)
		if err != nil {
			continue
		}
		r.files[name] = sha256.Sum256(s.data)
		// Unworn files offer replacement parts, never evidence that a
		// reference still works in this character.
		jointSet := map[string]bool{}
		inspectParts(s, name, parts, jointSet)
		if slices.Contains(worn, name) {
			if joints == nil {
				joints = jointSet
			} else {
				maps.DeleteFunc(joints, func(k string, _ bool) bool { return !jointSet[k] })
			}
		}
	}
	wornTargets := map[string]bool{}
	for _, id := range p.Parts {
		for _, m := range parts[id].morphs {
			wornTargets[m] = true
		}
	}
	for _, id := range p.Parts {
		src, _, _ := SplitPart(id)
		slot := parts[id].slot
		if e.asm != nil {
			if old, ok := e.slotOf(id); ok {
				slot = old
			}
		}
		item := ReimportItem{Kind: "Part", Name: id, Missing: parts[id].slot == "" || parts[id].slot != slot}
		if e.asm != nil && !item.Missing {
			item.Changed = e.asm.Sources[src] != r.files[src]
		}
		if slot != "" {
			item.Uses = []string{"Slot / " + slot}
		}
		for cand, info := range parts {
			if info.slot == "" || slot != "" && info.slot != slot || cand != id && slices.Contains(p.Parts, cand) {
				continue
			}
			if slot == "" && !strings.HasPrefix(cand, src+"#") {
				continue
			}
			if cand != id {
				item.Choices = append(item.Choices, cand)
			}
			for _, m := range info.morphs {
				targets[m] = true
			}
		}
		slices.Sort(item.Choices)
		if item.Missing && len(item.Choices) == 1 {
			for _, m := range parts[item.Choices[0]].morphs {
				wornTargets[m] = true
			}
		}
		r.items = append(r.items, item)
	}
	bones, morphs := references{}, references{}
	for _, s := range p.Rig.Slots {
		bones.add(p.sourceJoint(s.Attach), "Slot / "+s.ID)
	}
	for _, name := range slices.Sorted(maps.Keys(p.Offsets)) {
		bones.add(p.sourceJoint(name), "Base pose")
	}
	for i, op := range p.Skeleton {
		before := Preset{Skeleton: p.Skeleton[:i]}
		bones.add(before.sourceJoint(op.Joint), "Skeleton edit")
		if op.Parent != nil {
			bones.add(before.sourceJoint(*op.Parent), "Parent")
		}
	}
	for m := range p.Weights {
		morphs.add(m, "Preset weight")
	}
	for _, index := range slices.Sorted(maps.Keys(p.Faces)) {
		for name := range p.Faces[index] {
			morphs.add(name, fmt.Sprintf("Face %d", index))
		}
	}
	visitMorphs(p, func(v *string, u string) { morphs.add(*v, u) })
	for _, l := range p.Lines {
		for _, tr := range l.Body {
			bones.add(p.sourceJoint(tr.Joint), l.ID+" / body")
		}
		if l.Clip != nil {
			for _, ch := range l.Clip.Channels {
				bones.add(p.sourceJoint(ch.Joint), l.ID+" / "+ch.Path)
			}
		}
	}
	if e.asm != nil {
		for _, name := range e.asm.Joints {
			bones.add(p.sourceJoint(name), "Skin")
		}
	}
	add := func(kind string, refs references, present, choices map[string]bool) {
		options := slices.Sorted(maps.Keys(choices))
		for _, v := range slices.Sorted(maps.Keys(refs)) {
			item := ReimportItem{Kind: kind, Name: v, Uses: refs[v], Missing: !present[v]}
			for _, name := range options {
				if kind == "Joint" {
					if !item.Missing {
						break
					}
					if len(refs[name]) != 0 {
						continue
					}
				}
				if name != v {
					item.Choices = append(item.Choices, name)
				}
			}
			r.items = append(r.items, item)
		}
	}
	add("Joint", bones, joints, joints)
	add("Morph", morphs, wornTargets, targets)
	choices, _ := e.Clips()
	for _, choice := range choices {
		key := fmt.Sprintf("%s #%d / %s", choice.Source, choice.Index+1, choice.Name)
		r.clips[key] = choice
		r.files[choice.Source] = choice.digest
	}
	for _, l := range p.Lines {
		if l.Clip == nil {
			continue
		}
		item := ReimportItem{Kind: "Clip", Name: l.ID, Uses: []string{l.Clip.Source, l.Clip.Name}, Missing: true}
		for _, key := range slices.Sorted(maps.Keys(r.clips)) {
			c := r.clips[key]
			if c.Source == l.Clip.Source && c.Name == l.Clip.Name {
				item.Missing = false
				imported, err := e.loadChoice(&c)
				item.Changed = err != nil || !reflect.DeepEqual(imported, l.Clip)
			}
			item.Choices = append(item.Choices, key)
		}
		r.items = append(r.items, item)
	}
	slices.SortStableFunc(r.items, func(a, b ReimportItem) int {
		if a.Missing == b.Missing {
			if a.Changed != b.Changed {
				if a.Changed {
					return -1
				}
				return 1
			}
			return 0
		}
		if a.Missing {
			return -1
		}
		return 1
	})
	return r, nil
}

// ReimportPreview is the exact preset and source selection that passed
// assembly, including every line's expression, visemes and clip channels.
type ReimportPreview struct {
	review    *ReimportReview
	candidate *Preset
	assembly  *Assembly
	files     map[string][32]byte
}

// Audition samples the reviewed copy and leaves the open character untouched.
func (v *ReimportPreview) Audition(line string) (*Audition, error) {
	return assembledAudition(v.assembly, v.candidate, line)
}

func (v *ReimportPreview) Preset() *Preset     { return v.candidate.Clone() }
func (v *ReimportPreview) Assembly() *Assembly { return v.assembly }

func (r *ReimportReview) current() error {
	e := r.editor
	disk, err := fs.ReadFile(e.fsys, filepath.ToSlash(e.name))
	if err != nil {
		return err
	}
	if r.revision != e.Revision() || !bytes.Equal(disk, e.journal.Base()) {
		return fmt.Errorf("character changed, review again")
	}
	return nil
}

func checkInputs(fsys fs.FS, files map[string][32]byte) error {
	for _, name := range slices.Sorted(maps.Keys(files)) {
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			return err
		}
		if sha256.Sum256(data) != files[name] {
			return fmt.Errorf("%s changed, review again", name)
		}
	}
	return nil
}

// A bone rename changes the importer's bind hash. Prove the old fingerprint
// still matches when only the selected names are restored on a private copy.
// Never make an incompatible rest palette pass by just clearing BindPose.
func verifyRenamedBind(fsys fs.FS, p *Preset, aliases []JointEdit) error {
	if p.Rig.BindPose == "" {
		return nil
	}
	rig := p.sourceRig()
	for _, name := range p.sources() {
		src, err := readSource(fsys, name)
		if err != nil {
			return err
		}
		d := src.doc
		seen := map[int]bool{}
		for _, skin := range d.Skins {
			for _, i := range skin.Joints {
				if seen[i] {
					continue
				}
				seen[i] = true
				if i < 0 || i >= len(d.Nodes) {
					return fmt.Errorf("%s: invalid joint", name)
				}
				d.Nodes[i].Name = (&Preset{Skeleton: aliases}).ProjectJoint(d.Nodes[i].Name)
			}
		}
		var data bytes.Buffer
		enc := gltf.NewEncoder(&data)
		enc.AsBinary = bytes.HasPrefix(src.data, []byte("glTF"))
		if err := enc.Encode(d); err != nil {
			return err
		}
		if _, err := importPart(data.Bytes(), characters.ImportOptions{Rig: rig, Source: name, Rights: src.rights}); err != nil {
			return err
		}
	}
	return nil
}

// Simulate substitutes the selected candidate values by review row number.
// No journal or asset writes occur. Unchanged clips keep all authored keys.
func (r *ReimportReview) Simulate(changes map[int]string) (*ReimportPreview, error) {
	if err := r.current(); err != nil {
		return nil, err
	}
	for i, replacement := range changes {
		if i < 0 || i >= len(r.items) || !slices.Contains(r.items[i].Choices, replacement) {
			return nil, fmt.Errorf("invalid replacement for row %d", i)
		}
	}
	e := r.editor
	p := e.preset.Clone()
	v := &ReimportPreview{review: r, candidate: p, files: map[string][32]byte{}}
	morphs := map[string]string{}
	var aliases []JointEdit
	for i, item := range r.items {
		next, selected := changes[i]
		if !selected {
			if item.Missing && item.Kind == "Part" {
				return nil, fmt.Errorf("choose a replacement for %s %q", item.Kind, item.Name)
			}
			continue
		}
		switch item.Kind {
		case "Part":
			for j, id := range e.preset.Parts {
				if id == item.Name {
					p.Parts[j] = next
				}
			}
		case "Morph":
			morphs[item.Name] = next
		case "Joint":
			aliases = append(aliases, JointEdit{Joint: next, Rename: item.Name, SourceAlias: true})
		}
	}
	for _, name := range p.sources() {
		digest, ok := r.files[name]
		if !ok {
			return nil, fmt.Errorf("%s was not reviewed", name)
		}
		v.files[name] = digest
	}
	if err := checkInputs(e.fsys, v.files); err != nil {
		return nil, err
	}
	if len(aliases) > 0 {
		if err := verifyRenamedBind(e.fsys, p, aliases); err != nil {
			return nil, err
		}
		p.Skeleton = append(aliases, p.Skeleton...)
		p.Rig.BindPose = ""
	}
	replace := func(value *string, _ string) {
		if next, ok := morphs[*value]; ok {
			*value = next
		}
	}
	visitMorphs(p, replace)
	remap := func(src map[string]float64) (map[string]float64, error) {
		weights := map[string]float64{}
		for _, key := range slices.Sorted(maps.Keys(src)) {
			value := src[key]
			replace(&key, "")
			if _, exists := weights[key]; exists {
				return nil, fmt.Errorf("duplicate mapped weight %q", key)
			}
			weights[key] = value
		}
		return weights, nil
	}
	if p.Weights != nil {
		weights, err := remap(p.Weights)
		if err != nil {
			return nil, err
		}
		p.Weights = weights
	}
	for _, index := range slices.Sorted(maps.Keys(p.Faces)) {
		weights, err := remap(p.Faces[index])
		if err != nil {
			return nil, fmt.Errorf("face %d: %w", index, err)
		}
		p.Faces[index] = weights
	}
	for i, item := range r.items {
		next, ok := changes[i]
		if !ok || item.Kind != "Clip" {
			continue
		}
		choice := r.clips[next]
		loader := *e
		loader.preset = p
		clip, err := loader.loadChoice(&choice)
		if err != nil {
			return nil, err
		}
		v.files[choice.Source] = choice.digest
		for j := range p.Lines {
			if p.Lines[j].ID == item.Name {
				p.Lines[j].Clip = clip
			}
		}
	}
	p.invalidateCheckpoint(e.preset)
	if err := p.check(); err != nil {
		return nil, err
	}
	asm, err := Assemble(e.fsys, p)
	if err != nil {
		return nil, err
	}
	for file, digest := range asm.Sources {
		if digest != v.files[file] {
			return nil, fmt.Errorf("%s changed during simulation", file)
		}
	}
	p.Rig, p.Parts = asm.Rig, asm.Character.Preset().Parts
	v.assembly = asm
	return v, nil
}

// Confirm saves the entire simulated character in one undoable edit.
// The input models and animation files are always read-only.
func (v *ReimportPreview) Confirm() error {
	r := v.review
	e := r.editor
	if err := r.current(); err != nil {
		return err
	}
	if err := checkInputs(e.fsys, v.files); err != nil {
		return err
	}
	if err := e.Edit("Reimport character", func(p *Preset) error { *p = *v.candidate.Clone(); return nil }); err != nil {
		return err
	}
	return e.Save()
}
