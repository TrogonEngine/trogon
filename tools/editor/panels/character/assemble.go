package character

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/qmuntal/gltf"
	"github.com/trogonengine/trogon/actors/characters"
)

// Assembly is a preset resolved against its sources: the rig with its
// bind pose, the assembled character and what it was built from.
type Assembly struct {
	Rig       characters.Rig
	Character *characters.Character
	// Parts are the selected parts in rig slot order.
	Parts []characters.Part
	// Sources are the SHA-256 digests of the source files as read.
	Sources map[string][32]byte
	// Joints are the skeleton's joint names, for body tracks.
	Joints  []string
	Offsets map[string]JointOffset
	// Skeletons are keyed by library file and preserve that file's node indices.
	Skeletons map[string]*Skeleton
}

// Controls are the character's morph controls with the preset's values,
// in name order.
func (a *Assembly) Controls() []characters.Weight {
	clip, err := a.Character.Compile(nil)
	if err != nil {
		panic(err) // no tracks cannot fail
	}
	return clip.Sample(0, nil)
}

// Slot returns the part in a slot, if any.
func (a *Assembly) Slot(slot string) (characters.Part, bool) {
	i := slices.IndexFunc(a.Parts, func(p characters.Part) bool { return p.Slot == slot })
	if i < 0 {
		return characters.Part{}, false
	}
	return a.Parts[i], true
}

// source is one part file as read.
type source struct {
	data   []byte
	rights string // the glTF asset copyright
	doc    *gltf.Document
	nodes  []node // mesh nodes in file order
}

type node struct{ name, slot string }

// Decoder and importer code can encounter null entries in a half-written
// library file. Keep other choices accessible during a reimport.
func decodePart(data []byte) (doc *gltf.Document, err error) {
	defer func() {
		if recover() != nil {
			doc = nil
			err = fmt.Errorf("invalid glTF structure")
		}
	}()
	doc = new(gltf.Document)
	if err = gltf.NewDecoderFS(bytes.NewReader(data), noFS{}).Decode(doc); err != nil {
		return nil, err
	}
	for i, n := range doc.Nodes {
		if n == nil {
			return nil, fmt.Errorf("null node %d", i)
		}
	}
	for i, s := range doc.Skins {
		if s == nil {
			return nil, fmt.Errorf("null skin %d", i)
		}
	}
	return doc, nil
}

func importPart(data []byte, opt characters.ImportOptions) (imp characters.Import, err error) {
	defer func() {
		if recover() != nil {
			imp = characters.Import{}
			err = fmt.Errorf("%s: invalid glTF structure", opt.Source)
		}
	}()
	return characters.ImportGLTF(data, opt)
}

// readSource reads and inspects a project-relative part source. Rights
// come from the file's asset copyright.
func readSource(fsys fs.FS, name string) (*source, error) {
	if !IsSource(name) || !fs.ValidPath(name) {
		return nil, fmt.Errorf("%s: not a project-relative glTF or GLB file", name)
	}
	data, err := fs.ReadFile(fsys, name)
	if err != nil {
		return nil, err
	}
	doc, err := decodePart(data)
	if err != nil {
		return nil, fmt.Errorf("%s: decode glTF: %w", name, err)
	}
	s := &source{data: data, doc: doc, rights: doc.Asset.Copyright}
	if strings.TrimSpace(s.rights) == "" {
		return nil, fmt.Errorf("%s: no asset copyright to record as the part's rights", name)
	}
	for _, n := range doc.Nodes {
		if n.Mesh != nil {
			slot, _ := n.Extras.(map[string]any)["slot"].(string)
			s.nodes = append(s.nodes, node{name: n.Name, slot: slot})
		}
	}
	return s, nil
}

// importSource imports a source with the characters module against rig.
func importSource(fsys fs.FS, rig characters.Rig, name string) (characters.Import, *source, error) {
	s, err := readSource(fsys, name)
	if err != nil {
		return characters.Import{}, nil, err
	}
	imp, err := importPart(s.data, characters.ImportOptions{Rig: rig, Source: name, Rights: s.rights})
	return imp, s, err
}

// Assemble imports the preset's sources from fsys, the project root, and
// assembles the character. Every source must share the rig's bind pose,
// every part must meet its slot's attachment, and every dialogue line
// must perform on the result. Errors are the characters module's
// diagnostics.
func Assemble(fsys fs.FS, p *Preset) (*Assembly, error) {
	a := &Assembly{Rig: p.Rig, Sources: map[string][32]byte{}, Skeletons: map[string]*Skeleton{}}
	raw := p.sourceRig()
	var catalog []characters.Part
	joints := map[string]bool{}
	for _, name := range p.sources() {
		imp, s, err := importSource(fsys, raw, name)
		if err != nil {
			return nil, err
		}
		raw = imp.Rig
		a.Rig.BindPose = raw.BindPose
		sk, err := resolveSkeleton(s.doc, p.Skeleton)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if len(p.Skeleton) > 0 {
			for i, n := range s.doc.Nodes {
				if n.Mesh == nil || n.Skin != nil {
					continue
				}
				extras, _ := n.Extras.(map[string]any)
				slot, _ := extras["slot"].(string)
				k := slotIndex(p, slot)
				if k < 0 || p.Rig.Slots[k].Attach == "" {
					continue
				}
				attach := p.Rig.Slots[k].Attach
				j := sk.Nodes[i].Parent
				for j >= 0 && (!sk.Nodes[j].Joint || sk.Nodes[j].Name != attach) {
					j = sk.Nodes[j].Parent
				}
				if j < 0 {
					return nil, fmt.Errorf("%s: edit detaches slot %q from %q", name, slot, attach)
				}
			}
		}
		a.Skeletons[name] = sk
		catalog = append(catalog, imp.Parts...)
		a.Sources[name] = sha256.Sum256(s.data)
		for j := range sk.index {
			joints[j] = true
		}
	}
	a.Joints = slices.Sorted(maps.Keys(joints))
	if len(p.Skeleton) > 0 {
		if len(joints) == 0 {
			return nil, fmt.Errorf("skeleton edits require skin joints")
		}
		for _, slot := range p.Rig.Slots {
			if slot.Attach != "" && !joints[slot.Attach] {
				return nil, fmt.Errorf("slot %q: missing edited joint %q", slot.ID, slot.Attach)
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(p.Offsets)) {
		if _, ok := slices.BinarySearch(a.Joints, name); !ok || name == "" {
			return nil, fmt.Errorf("base pose: joint %q is not in the skeleton", name)
		}
		if !p.Offsets[name].valid() {
			return nil, fmt.Errorf("base pose: invalid offset for joint %q", name)
		}
	}
	a.Offsets = maps.Clone(p.Offsets)
	actor, err := characters.Assemble(a.Rig, catalog, characters.Preset{ID: p.ID, Parts: p.Parts, Weights: p.Weights})
	if err != nil {
		return nil, err
	}
	a.Character, a.Parts = actor, actor.Parts()
	for _, l := range p.Lines {
		if _, err := l.Clip.compile(a.Joints); err != nil {
			return nil, fmt.Errorf("line %q: %w", l.ID, err)
		}
		if _, err := a.perform(l); err != nil {
			return nil, err
		}
	}
	if p.Machine != nil {
		if _, err := p.Machine.Preview(p, a); err != nil {
			return nil, fmt.Errorf("animation graph: %w", err)
		}
	}
	return a, nil
}

// perform compiles a line for the character, face and body.
func (a *Assembly) perform(l Line) (characters.Performer[Pose], error) {
	face, err := a.Character.Perform(l.Script)
	if err != nil {
		return characters.Performer[Pose]{}, fmt.Errorf("line %q: %w", l.ID, err)
	}
	for _, tr := range l.Body {
		if _, ok := slices.BinarySearch(a.Joints, tr.Joint); !ok {
			return characters.Performer[Pose]{}, fmt.Errorf("line %q: body track joint %q is not in the skeleton", l.ID, tr.Joint)
		}
	}
	return characters.Performer[Pose]{Face: face, Body: Motion(l.Body)}, nil
}

// Candidate is a part a slot can take, from the preset's library.
type Candidate struct {
	ID     string // empty for no part, in an optional slot
	Source string
}

// Candidates lists the library's parts for a slot by their glTF slot
// extra, in part ID order, after "none" when the slot is optional. A
// listed part is not checked: [Editor.Swap] checks it.
func Candidates(fsys fs.FS, p *Preset, slot string) ([]Candidate, error) {
	return new(library).candidates(fsys, p, slot)
}

func (l *library) candidates(fsys fs.FS, p *Preset, slot string) ([]Candidate, error) {
	i := slices.IndexFunc(p.Rig.Slots, func(s characters.Slot) bool { return s.ID == slot })
	if i < 0 {
		return nil, fmt.Errorf("no slot %q", slot)
	}
	var out []Candidate
	if p.Rig.Slots[i].Optional {
		out = append(out, Candidate{})
	}
	err := l.visit(fsys, p, func(name string, n node) {
		if n.slot == slot {
			out = append(out, Candidate{ID: name + "#" + n.name, Source: name})
		}
	})
	if err != nil {
		return nil, err
	}
	// "none" has the empty ID, so it stays first.
	slices.SortFunc(out, func(a, b Candidate) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

// library remembers what the part files hold. Studio lists them on every
// repaint, and to read and decode them all takes far longer than that.
type library struct{ files map[string]libraryFile }

type libraryFile struct {
	size  int64
	time  time.Time
	nodes []node // none in a broken file
}

// visit calls visit for each mesh node of the preset's part files. It reads a
// file again only when its size or its time changed.
func (l *library) visit(fsys fs.FS, p *Preset, visit func(string, node)) error {
	dir := p.Library
	if dir == "" {
		dir = "."
	}
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return err
	}
	files := make(map[string]libraryFile, len(l.files))
	for _, en := range entries {
		name := path.Join(dir, en.Name())
		if en.IsDir() || !IsSource(name) {
			continue
		}
		info, err := fs.Stat(fsys, name) // before it is read: a later change shows again
		if err != nil {
			continue
		}
		f, ok := l.files[name]
		if !ok || f.size != info.Size() || !f.time.Equal(info.ModTime()) {
			f = libraryFile{size: info.Size(), time: info.ModTime()}
			if s, err := readSource(fsys, name); err == nil { // a broken file offers no parts
				f.nodes = s.nodes
			}
		}
		files[name] = f
		for _, n := range f.nodes {
			visit(name, n)
		}
	}
	l.files = files
	return nil
}

// noFS refuses external buffers: sources must be self-contained.
type noFS struct{}

func (noFS) Open(name string) (fs.File, error) {
	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrPermission}
}
