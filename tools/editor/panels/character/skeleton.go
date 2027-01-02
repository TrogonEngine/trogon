package character

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
	"github.com/trogonengine/trogon/actors/characters"
)

// JointEdit applies to the names in effect after the previous edit.
// Exactly one of Rename, Parent and Rest is set. An empty parent is the
// scene root. Rest is an incremental change in local bind space.
type JointEdit struct {
	// SourceAlias repairs an imported name while retaining the original
	// performance role (e.g. head and eyes) in the project.
	SourceAlias bool         `json:"source_alias,omitempty"`
	Joint       string       `json:"joint"`
	Rename      string       `json:"rename,omitempty"`
	Parent      *string      `json:"parent,omitempty"`
	KeepWorld   bool         `json:"keep_world,omitempty"`
	Rest        *JointOffset `json:"rest,omitempty"`
}

// Skeleton keeps glTF node indices, including unskinned helpers and
// attachments. Order visits every parent before its children.
type Skeleton struct {
	Nodes   []RigNode
	Order   []int
	index   map[string]int
	palette map[string][]int
}

type RigNode struct {
	Name   string
	Joint  bool
	Parent int        // -1 for a scene root
	Bind   mgl32.Mat4 // edited local rest transform
	World  mgl32.Mat4 // edited global rest transform
	Rebind mgl32.Mat4 // left multiply the glTF inverse bind by this matrix
}

func (s *Skeleton) Joint(name string) (RigNode, bool) {
	i, ok := s.index[name]
	if !ok || i < 0 {
		return RigNode{}, false
	}
	return s.Nodes[i], true
}

func localBind(n *gltf.Node) mgl32.Mat4 {
	if n.Matrix != ([16]float64{}) && n.Matrix != gltf.DefaultMatrix {
		var m mgl32.Mat4
		for i, v := range n.Matrix {
			m[i] = float32(v)
		}
		return m
	}
	t, r, s := n.TranslationOrDefault(), n.RotationOrDefault(), n.ScaleOrDefault()
	q := mgl32.Quat{W: float32(r[3]), V: mgl32.Vec3{float32(r[0]), float32(r[1]), float32(r[2])}}
	return mgl32.Translate3D(float32(t[0]), float32(t[1]), float32(t[2])).Mul4(q.Mat4()).Mul4(mgl32.Scale3D(float32(s[0]), float32(s[1]), float32(s[2])))
}

// resolveSkeleton runs after ImportGLTF validates the skin and attachments.
// Keep each part's own helper nodes, basis and original skin palette.
func resolveSkeleton(d *gltf.Document, edits []JointEdit) (*Skeleton, error) {
	s := &Skeleton{Nodes: make([]RigNode, len(d.Nodes)), index: map[string]int{}}
	for i, n := range d.Nodes {
		s.Nodes[i] = RigNode{Name: n.Name, Parent: -1, Bind: localBind(n), Rebind: mgl32.Ident4()}
	}
	for i, n := range d.Nodes {
		for _, child := range n.Children {
			s.Nodes[child].Parent = i
		}
	}
	s.palette = map[string][]int{}
	for _, n := range d.Nodes {
		if n.Mesh != nil && n.Skin != nil && *n.Skin >= 0 && *n.Skin < len(d.Skins) {
			s.palette[n.Name] = d.Skins[*n.Skin].Joints
		}
	}
	for _, skin := range d.Skins {
		for _, i := range skin.Joints {
			n := &s.Nodes[i]
			n.Joint = true
			if prev, ok := s.index[n.Name]; ok && prev != i {
				// An imported skin may instance the same bone more than once.
				// A name alone cannot choose one of these for an edit.
				s.index[n.Name] = -1
			} else {
				s.index[n.Name] = i
			}
		}
	}
	if err := s.propagate(); err != nil {
		return nil, err
	}
	if len(edits) == 0 {
		return s, nil
	}
	original := make([]mgl32.Mat4, len(s.Nodes))
	for i, n := range s.Nodes {
		original[i] = n.World
	}
	for i, op := range edits {
		if err := s.apply(op); err != nil {
			return nil, fmt.Errorf("joint edit %d (%s): %w", i+1, op.Joint, err)
		}
	}
	if err := s.propagate(); err != nil {
		return nil, err
	}
	for i := range s.Nodes {
		n := &s.Nodes[i]
		if !n.Joint || n.World == original[i] {
			continue
		}
		// newWorld * newInverse = oldWorld * oldInverse, including skins
		// whose mesh bind basis isn't identity. Descendants need this too.
		inv, err := inverseBind(n.World)
		if err != nil {
			return nil, fmt.Errorf("joint %q: %w", n.Name, err)
		}
		n.Rebind = inv.Mul4(original[i])
		if !finiteMatrix(n.Rebind) || !matrixNear(n.World.Mul4(n.Rebind), original[i], 1e-5) {
			return nil, fmt.Errorf("joint %q: unstable bind correction", n.Name)
		}
	}
	return s, nil
}

func finiteMatrix(m mgl32.Mat4) bool {
	for _, v := range m {
		if !(v >= -math.MaxFloat32 && v <= math.MaxFloat32) {
			return false
		}
	}
	return true
}

// A single absolute tolerance also applies to entries whose target is zero.
func matrixNear(a, b mgl32.Mat4, tolerance float32) bool {
	for i, v := range a {
		if !(mgl32.Abs(v-b[i]) <= tolerance) {
			return false
		}
	}
	return true
}

func inverseBind(m mgl32.Mat4) (mgl32.Mat4, error) {
	inv := m.Inv()
	if !finiteMatrix(inv) || !matrixNear(m.Mul4(inv), mgl32.Ident4(), 1e-5) {
		return mgl32.Mat4{}, fmt.Errorf("singular or unstable rest transform")
	}
	return inv, nil
}

func (s *Skeleton) propagate() error {
	children := make([][]int, len(s.Nodes))
	s.Order = s.Order[:0]
	for i, n := range s.Nodes {
		if n.Parent < 0 {
			s.Order = append(s.Order, i)
		} else {
			children[n.Parent] = append(children[n.Parent], i)
		}
	}
	for k := 0; k < len(s.Order); k++ {
		i := s.Order[k]
		n := &s.Nodes[i]
		n.World = n.Bind
		if n.Parent >= 0 {
			n.World = s.Nodes[n.Parent].World.Mul4(n.Bind)
		}
		s.Order = append(s.Order, children[i]...)
	}
	if len(s.Order) != len(s.Nodes) {
		return fmt.Errorf("cyclic skeleton hierarchy")
	}
	return nil
}

// Only the ancestor chains are needed between successive operations.
func (s *Skeleton) world(i int) mgl32.Mat4 {
	var chain []int
	for ; i >= 0; i = s.Nodes[i].Parent {
		chain = append(chain, i)
	}
	m := mgl32.Ident4()
	for _, j := range slices.Backward(chain) {
		m = m.Mul4(s.Nodes[j].Bind)
	}
	return m
}

func (s *Skeleton) apply(op JointEdit) error {
	i, ok := s.index[op.Joint]
	if !ok || i < 0 {
		return fmt.Errorf("missing or ambiguous joint")
	}
	n := &s.Nodes[i]
	if op.SourceAlias && op.Rename == "" {
		return fmt.Errorf("source alias requires a name")
	}
	switch {
	case op.Rename != "" && op.Parent == nil && op.Rest == nil && !op.KeepWorld:
		name := op.Rename
		if !utf8.ValidString(name) || strings.TrimSpace(name) != name || strings.IndexFunc(name, unicode.IsControl) >= 0 {
			return fmt.Errorf("invalid joint name %q", name)
		}
		if _, dup := s.index[name]; dup {
			return fmt.Errorf("joint %q already exists", name)
		}
		delete(s.index, n.Name)
		n.Name = name
		s.index[name] = i
	case op.Parent != nil && op.Rename == "" && op.Rest == nil:
		parent := -1
		if *op.Parent != "" {
			parent, ok = s.index[*op.Parent]
			if !ok || parent < 0 {
				return fmt.Errorf("missing or ambiguous parent %q", *op.Parent)
			}
		}
		for j := parent; j >= 0; j = s.Nodes[j].Parent {
			if i == j {
				return fmt.Errorf("parent %q creates a cycle", *op.Parent)
			}
		}
		if parent == n.Parent {
			return nil
		}
		if op.KeepWorld {
			inv, err := inverseBind(s.world(parent))
			if err != nil {
				return err
			}
			n.Bind = inv.Mul4(s.world(i))
		}
		n.Parent = parent
	case op.Rest != nil && op.Parent == nil && op.Rename == "" && !op.KeepWorld:
		if !op.Rest.valid() {
			return fmt.Errorf("invalid rest transform")
		}
		n.Bind = op.Rest.Apply(n.Bind)
	default:
		return fmt.Errorf("expected one rename, parent or rest edit")
	}
	if !finiteMatrix(n.Bind) {
		return fmt.Errorf("non-finite rest transform")
	}
	return nil
}

// sourceJoint maps a project name back to the immutable library, including
// chained renames and reuse of an old name.
func (p *Preset) sourceJoint(name string) string {
	for _, op := range slices.Backward(p.Skeleton) {
		if op.Rename != "" && op.Rename == name {
			name = op.Joint
		}
	}
	return name
}

func (p *Preset) jointRole(name string) string {
	for _, op := range slices.Backward(p.Skeleton) {
		if op.SourceAlias {
			break
		}
		if op.Rename != "" && op.Rename == name {
			name = op.Joint
		}
	}
	return name
}

func (p *Preset) sourceRig() characters.Rig {
	r := p.Rig
	r.Slots = slices.Clone(r.Slots)
	for i, s := range r.Slots {
		r.Slots[i].Attach = p.sourceJoint(s.Attach)
	}
	return r
}

// RenameJoint updates the attachment constraints, base pose and all
// performances together with the joint name in a single journal record.
func (e *Editor) RenameJoint(joint, name string) error {
	return e.Edit("Rename "+joint, func(p *Preset) error {
		if name == joint {
			return nil
		}
		p.Skeleton = append(p.Skeleton, JointEdit{Joint: joint, Rename: name})
		replace := func(v *string) {
			if *v == joint {
				*v = name
			}
		}
		for i := range p.Rig.Slots {
			replace(&p.Rig.Slots[i].Attach)
		}
		if o, ok := p.Offsets[joint]; ok {
			p.Offsets[name] = o
			delete(p.Offsets, joint)
		}
		for _, l := range p.Lines {
			for i := range l.Body {
				replace(&l.Body[i].Joint)
			}
			if l.Clip != nil {
				for i := range l.Clip.Channels {
					replace(&l.Clip.Channels[i].Joint)
				}
			}
		}
		return nil
	})
}

func (e *Editor) ReparentJoint(joint, parent string, keepWorld bool) error {
	return e.Edit("Reparent "+joint, func(p *Preset) error {
		p.Skeleton = append(p.Skeleton, JointEdit{Joint: joint, Parent: &parent, KeepWorld: keepWorld})
		return nil
	})
}

// AdjustRest modifies the skin binding. SetJointOffset remains a separate
// performance layer and does not change the bind matrices.
func (e *Editor) AdjustRest(joint string, delta JointOffset) error {
	return e.Edit("Edit rest pose "+joint, func(p *Preset) error {
		p.Skeleton = append(p.Skeleton, JointEdit{Joint: joint, Rest: &delta})
		return nil
	})
}

// ProjectJoint maps a joint in imported motion to its current project name.
func (p *Preset) ProjectJoint(name string) string {
	for _, op := range p.Skeleton {
		if op.Rename != "" && op.Joint == name {
			name = op.Rename
		}
	}
	return name
}

// JointUse identifies a reference to a selected bone or its descendants.
// Skin entries cover all joints listed in a skin's palette, including
// entries that happen to have zero weight on the current mesh.
type JointUse struct{ Kind, Name string }

func (a *Assembly) JointUses(p *Preset, joint string) []JointUse {
	affected := map[string]bool{joint: true}
	skin := map[string]bool{}
	for _, part := range a.Parts {
		s := a.Skeletons[part.Source]
		if s == nil {
			continue
		}
		_, node, _ := SplitPart(part.ID)
		for _, i := range s.palette[node] {
			for ; i >= 0; i = s.Nodes[i].Parent {
				if s.Nodes[i].Joint && s.Nodes[i].Name == joint {
					skin[part.Slot] = true
					break
				}
			}
		}
	}
	for _, s := range a.Skeletons {
		if i, ok := s.index[joint]; !ok || i < 0 {
			continue
		}
		under := make([]bool, len(s.Nodes))
		for _, i := range s.Order {
			n := s.Nodes[i]
			under[i] = (n.Joint && n.Name == joint) || (n.Parent >= 0 && under[n.Parent])
			if n.Joint && under[i] {
				affected[n.Name] = true
			}
		}
	}
	var uses []JointUse
	for _, s := range a.Rig.Slots {
		if affected[s.Attach] {
			uses = append(uses, JointUse{"Slot", s.ID})
		} else if skin[s.ID] {
			uses = append(uses, JointUse{"Skin", s.ID})
		}
	}
	for _, l := range p.Lines {
		for _, tr := range l.Body {
			if affected[tr.Joint] {
				uses = append(uses, JointUse{"Body", l.ID + " / " + tr.Joint})
			}
		}
		if l.Clip != nil {
			for _, ch := range l.Clip.Channels {
				if affected[ch.Joint] {
					uses = append(uses, JointUse{"Clip", l.ID + " / " + ch.Joint + " / " + ch.Path})
				}
			}
		}
	}
	for _, j := range a.Joints {
		if !affected[j] {
			continue
		}
		if j != joint {
			uses = append(uses, JointUse{"Child", j})
		}
		if _, ok := a.Offsets[j]; ok {
			uses = append(uses, JointUse{"Offset", j})
		}
	}
	return uses
}
