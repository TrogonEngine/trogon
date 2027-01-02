package characters

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io/fs"
	"maps"
	"math"
	"slices"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
)

// ImportOptions describe one glTF or GLB source of character parts.
type ImportOptions struct {
	// Rig gives the slots and the rig ID. An empty BindPose adopts the
	// file's; a set one must match it.
	Rig Rig
	// Source names the file. Part IDs are derived from it, so keep it
	// stable across reimports.
	Source string
	Rights string
	// Previous holds the parts of the last import of Source. Reimport fails
	// if one of them, or one of their morphs, disappears.
	Previous []Part
}

// Import is the result of [ImportGLTF]: the rig with its bind pose set and
// the parts in file node order.
type Import struct {
	Rig   Rig
	Parts []Part
}

// bindQuantum is the precision at which inverse bind matrices are compared.
const bindQuantum = 1e-4

// ImportGLTF reads self-contained glTF 2.0 (embedded buffers) or GLB data.
// Every node with a mesh becomes one part: its "slot" extra names a rig slot
// and its node name gives the stable part ID Source#name. Morph names come
// from the mesh's "targetNames" extra, in file order.
//
// The bind pose is a hash of every skin's joint names and inverse bind
// matrices. Skins must agree on shared joints. A slot with Attach requires
// its parts to be skinned to that joint, or, if unskinned, to be nested
// under it.
func ImportGLTF(data []byte, opts ImportOptions) (Import, error) {
	rig := opts.Rig
	rig.Slots = slices.Clone(rig.Slots)
	if !validID(rig.ID) || len(rig.Slots) == 0 {
		return Import{}, fmt.Errorf("invalid rig %q or slots", rig.ID)
	}
	if !validID(opts.Source) || !validID(opts.Rights) {
		return Import{}, fmt.Errorf("import needs source and rights metadata")
	}
	slots := make(map[string]Slot, len(rig.Slots))
	for _, s := range rig.Slots {
		if _, dup := slots[s.ID]; !validID(s.ID) || dup || s.Attach != "" && !validID(s.Attach) {
			return Import{}, fmt.Errorf("invalid or duplicate slot %q", s.ID)
		}
		slots[s.ID] = s
	}
	doc := new(gltf.Document)
	if err := gltf.NewDecoderFS(bytes.NewReader(data), noFS{}).Decode(doc); err != nil {
		return Import{}, fmt.Errorf("%s: decode glTF: %w", opts.Source, err)
	}
	pose, joints, err := bindPose(doc)
	if err != nil {
		return Import{}, fmt.Errorf("%s: %w", opts.Source, err)
	}
	switch {
	case pose == "":
		return Import{}, fmt.Errorf("%s: no skin, so no bind pose", opts.Source)
	case rig.BindPose == "":
		rig.BindPose = pose
	case rig.BindPose != pose:
		return Import{}, fmt.Errorf("%s: bind pose %q is incompatible with rig %q bind pose %q", opts.Source, pose, rig.ID, rig.BindPose)
	}
	parent := make([]int, len(doc.Nodes))
	for i := range parent {
		parent[i] = -1
	}
	for i, n := range doc.Nodes {
		for _, c := range n.Children {
			if c < 0 || c >= len(doc.Nodes) || parent[c] != -1 {
				return Import{}, fmt.Errorf("%s: node %d has an invalid or shared child %d", opts.Source, i, c)
			}
			parent[c] = i
		}
	}
	var parts []Part
	ids := make(map[string]bool)
	for i, n := range doc.Nodes {
		if n.Mesh == nil {
			continue
		}
		p := Part{ID: opts.Source + "#" + n.Name, Rig: rig.ID, BindPose: rig.BindPose, Source: opts.Source, Rights: opts.Rights}
		if !validID(n.Name) || ids[p.ID] {
			return Import{}, fmt.Errorf("%s: mesh node %d needs a unique name, got %q", opts.Source, i, n.Name)
		}
		ids[p.ID] = true
		slot, ok := slots[stringExtra(n.Extras, "slot")]
		if !ok {
			return Import{}, fmt.Errorf("%s: mesh node %q has no slot extra naming a rig slot", opts.Source, n.Name)
		}
		p.Slot = slot.ID
		if slot.Attach != "" && !joints[slot.Attach] {
			return Import{}, fmt.Errorf("%s: slot %q attachment joint %q is not in the skeleton", opts.Source, slot.ID, slot.Attach)
		}
		if slot.Attach == "" && n.Skin == nil {
			return Import{}, fmt.Errorf("%s: part %q is not skinned and slot %q declares no attachment", opts.Source, p.ID, slot.ID)
		}
		if slot.Attach != "" && !attached(doc, parent, i, slot.Attach) {
			return Import{}, fmt.Errorf("%s: part %q in slot %q is missing required attachment to joint %q", opts.Source, p.ID, slot.ID, slot.Attach)
		}
		if p.Morphs, err = morphNames(doc, *n.Mesh); err != nil {
			return Import{}, fmt.Errorf("%s: part %q: %w", opts.Source, p.ID, err)
		}
		parts = append(parts, p)
	}
	if len(parts) == 0 {
		return Import{}, fmt.Errorf("%s: no mesh nodes", opts.Source)
	}
	if err := checkReimport(opts, parts); err != nil {
		return Import{}, err
	}
	return Import{Rig: rig, Parts: parts}, nil
}

// checkReimport fails if a previously imported part changes slot or loses a
// morph, so presets and tracks that reference them keep resolving.
func checkReimport(opts ImportOptions, parts []Part) error {
	byID := make(map[string]Part, len(parts))
	for _, p := range parts {
		byID[p.ID] = p
	}
	for _, old := range opts.Previous {
		if old.Source != opts.Source {
			continue
		}
		p, ok := byID[old.ID]
		switch {
		case !ok:
			return fmt.Errorf("%s: reimport drops part %q", opts.Source, old.ID)
		case p.Slot != old.Slot:
			return fmt.Errorf("%s: reimport moves part %q from slot %q to %q", opts.Source, old.ID, old.Slot, p.Slot)
		}
		for _, m := range old.Morphs {
			if !slices.Contains(p.Morphs, m) {
				return fmt.Errorf("%s: reimport drops morph %q from part %q", opts.Source, m, old.ID)
			}
		}
	}
	return nil
}

// bindPose hashes every joint's name and quantized inverse bind matrix in
// name order. It returns the set of joint names.
func bindPose(doc *gltf.Document) (string, map[string]bool, error) {
	ibm := make(map[string][16]int64)
	for si, s := range doc.Skins {
		var mats [][4][4]float32
		if s.InverseBindMatrices != nil {
			a := *s.InverseBindMatrices
			if a < 0 || a >= len(doc.Accessors) {
				return "", nil, fmt.Errorf("skin %d has an invalid inverse bind matrix accessor", si)
			}
			var err error
			if mats, err = modeler.ReadInverseBindMatrices(doc, doc.Accessors[a], nil); err != nil {
				return "", nil, fmt.Errorf("skin %d inverse bind matrices: %w", si, err)
			}
			if len(mats) < len(s.Joints) { // more are allowed, and unused
				return "", nil, fmt.Errorf("skin %d has %d joints but %d inverse bind matrices", si, len(s.Joints), len(mats))
			}
		}
		for ji, j := range s.Joints {
			if j < 0 || j >= len(doc.Nodes) || !validID(doc.Nodes[j].Name) {
				return "", nil, fmt.Errorf("skin %d joint %d needs a valid named node", si, ji)
			}
			m := [4][4]float32{{1, 0, 0, 0}, {0, 1, 0, 0}, {0, 0, 1, 0}, {0, 0, 0, 1}}
			if mats != nil {
				m = mats[ji]
			}
			var q [16]int64
			for k := range q {
				v := float64(m[k/4][k%4])
				if math.IsNaN(v) || math.IsInf(v, 0) {
					return "", nil, fmt.Errorf("skin %d joint %q has a non-finite bind matrix", si, doc.Nodes[j].Name)
				}
				q[k] = int64(math.Round(v / bindQuantum))
			}
			name := doc.Nodes[j].Name
			if prev, ok := ibm[name]; ok && prev != q {
				return "", nil, fmt.Errorf("skins disagree on the bind pose of joint %q", name)
			}
			ibm[name] = q
		}
	}
	if len(ibm) == 0 {
		return "", nil, nil
	}
	h := sha256.New()
	joints := make(map[string]bool, len(ibm))
	for _, name := range slices.Sorted(maps.Keys(ibm)) {
		joints[name] = true
		h.Write([]byte(name))
		h.Write([]byte{0})
		q := ibm[name]
		binary.Write(h, binary.LittleEndian, q[:])
	}
	return "gltf-bind:" + hex.EncodeToString(h.Sum(nil)[:16]), joints, nil
}

// attached reports whether node i is skinned to the joint, or, if unskinned,
// nested under a node of that name.
func attached(doc *gltf.Document, parent []int, i int, joint string) bool {
	if s := doc.Nodes[i].Skin; s != nil {
		if *s < 0 || *s >= len(doc.Skins) {
			return false
		}
		return slices.ContainsFunc(doc.Skins[*s].Joints, func(j int) bool {
			return j >= 0 && j < len(doc.Nodes) && doc.Nodes[j].Name == joint
		})
	}
	for p, depth := parent[i], 0; p >= 0 && depth < len(parent); p, depth = parent[p], depth+1 {
		if doc.Nodes[p].Name == joint {
			return true
		}
	}
	return false
}

// morphNames reads targetNames and checks that every primitive has as many
// morph targets.
func morphNames(doc *gltf.Document, mesh int) ([]string, error) {
	if mesh < 0 || mesh >= len(doc.Meshes) {
		return nil, fmt.Errorf("invalid mesh %d", mesh)
	}
	m := doc.Meshes[mesh]
	var names []string
	if ex, ok := m.Extras.(map[string]any); ok {
		if raw, ok := ex["targetNames"].([]any); ok {
			for _, v := range raw {
				s, _ := v.(string)
				if !validID(s) || slices.Contains(names, s) {
					return nil, fmt.Errorf("invalid or duplicate morph name %q", s)
				}
				names = append(names, s)
			}
		}
	}
	for pi, p := range m.Primitives {
		if len(p.Targets) != len(names) {
			return nil, fmt.Errorf("primitive %d has %d morph targets but %d target names", pi, len(p.Targets), len(names))
		}
	}
	return names, nil
}

func stringExtra(extras any, key string) string {
	m, _ := extras.(map[string]any)
	s, _ := m[key].(string)
	return s
}

// noFS refuses external buffers: imports must be self-contained.
type noFS struct{}

func (noFS) Open(name string) (fs.File, error) {
	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrPermission}
}
