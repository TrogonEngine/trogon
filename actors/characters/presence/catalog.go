package presence

import (
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	anim "github.com/trogonengine/trogon/actors/animation"
	"github.com/trogonengine/trogon/actors/characters"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Rig is a rig with the skeleton that its parts share.
type Rig struct {
	characters.Rig
	// Joints are the skeleton, each after its parent. [Joints] reads them
	// from a model. Without any, all parts are rigid and follow the
	// character.
	Joints []Joint
	// Motion has the clips that the joints play, its joint i being
	// Joints[i]: [Motion] reads them from a model. Without it, or with a
	// Still Config, the joints stay at rest for something else to move.
	Motion *anim.Rig
	// Gait names clips of Motion by speed, the slowest first. A character
	// plays the two around its Speed blended, in step, and the slowest or
	// fastest at a pace in proportion beyond them. Nil takes the clips named
	// idle, walk and run that Motion has, at 0, 1.4 and 3.5 m/s, or else
	// its first clip, standing.
	Gait []Gait
}

// Joint is a joint of a skeleton, or a node above one.
type Joint struct {
	Name   string
	Parent int // index of the parent, or -1
	// Rest is where the joint is, relative to its parent, until something
	// moves it.
	Rest world.Transform
	// InverseBind takes a vertex of a skinned part to the joint's space.
	InverseBind mgl32.Mat4
}

// Part is a part with what is drawn for it. One without a skin is rigid: it
// follows the joint its slot attaches to, or the character.
type Part struct {
	characters.Part
	Mesh     uuid.UUID // a mesh asset
	Material uuid.UUID // a material asset, or nil for the mesh's own
	// Skin is the model asset that binds Mesh to joints of the rig, by their
	// names, or nil. Its materials use the built-in shader.
	Skin uuid.UUID
	// At is where a rigid part is, relative to what it follows. The zero
	// Transform is the identity.
	At world.Transform
}

// Preset is a preset for one of the rigs.
type Preset struct {
	characters.Preset
	Rig string // its ID
}

// catalog is a Config made ready. Only performances is added to.
type catalog struct {
	moves        bool // a rig has clips
	presets      map[core.Text]*preset
	parts        map[core.Text]*part
	scripts      map[core.Text]characters.Script
	performances map[[2]core.Text]*performance // by preset and script
}

type rig struct {
	id     string
	slots  characters.Rig
	joints []joint
	motion *motion // nil without clips
}

type joint struct {
	name    core.Text
	seed    uuid.UUID
	parent  int
	rest    []write
	inverse mgl32.Mat4
}

type part struct {
	name       core.Text
	seed       uuid.UUID
	attach     int // the joint it follows, or -1
	rig        *rig
	mesh, skin uuid.UUID
	place      []write // transform
	look       []write // mesh instance
	morphs     []string
	targets    core.Array
}

// preset is an assembled preset, or the reason why there is none.
type preset struct {
	name  string
	err   error
	actor *characters.Character
	rig   *rig
	parts []member
	key   uint64 // names the set of pieces, never 0
	seeds map[pieceKey]uuid.UUID
}

// member is a part in a preset: its target i has control controls[i].
type member struct {
	*part
	controls []int
}

type pieceKey struct {
	kind uint8
	name core.Text
}

// performance is a script for a preset. With err it is the face at rest.
type performance struct {
	*characters.Performance
	err error
	end time.Duration
}

// write is the value of one field.
type write struct {
	component core.ComponentID
	field     core.FieldID
	value     core.Value
}

// writes lists the fields of a component.
func writes[T any, PT interface {
	*T
	Schema() core.ComponentSchema
	GetField(core.FieldID) (core.Value, bool)
}](c PT) []write {
	s := c.Schema()
	out := make([]write, 0, len(s.Fields))
	for _, f := range s.Fields {
		if v, ok := c.GetField(f.ID); ok {
			out = append(out, write{s.ID, f.ID, v})
		}
	}
	return out
}

func newCatalog(cfg *Config) (*catalog, error) {
	c := &catalog{presets: map[core.Text]*preset{}, parts: map[core.Text]*part{},
		scripts: map[core.Text]characters.Script{}, performances: map[[2]core.Text]*performance{}}
	var errs []error
	rigs := map[string]*rig{}
	for i := range cfg.Rigs {
		r, err := newRig(&cfg.Rigs[i])
		if err == nil && rigs[r.id] != nil {
			err = errors.New("the ID is used twice")
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("rig %q: %w", cfg.Rigs[i].ID, err))
			continue
		}
		rigs[r.id] = r
		c.moves = c.moves || r.motion != nil
	}
	var list []characters.Part
	for i := range cfg.Parts {
		p, err := newPart(&cfg.Parts[i], rigs)
		if err == nil && c.parts[p.name] != nil {
			err = errors.New("the ID is used twice")
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("part %q: %w", cfg.Parts[i].ID, err))
			continue
		}
		c.parts[p.name] = p
		list = append(list, cfg.Parts[i].Part)
	}
	if len(errs) == 0 {
		for i := range cfg.Presets {
			in := &cfg.Presets[i]
			name, err := label(in.ID)
			if err == nil && c.presets[name] != nil {
				err = errors.New("the ID is used twice")
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("preset %q: %w", in.ID, err))
				continue
			}
			c.presets[name] = c.assemble(in, rigs, list)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(cfg.Scripts)) {
		t, err := label(name)
		if err != nil {
			errs = append(errs, fmt.Errorf("script %q: %w", name, err))
			continue
		}
		c.scripts[t] = cfg.Scripts[name]
	}
	return c, errors.Join(errs...)
}

// label is the text of a name that a component can hold.
func label(name string) (core.Text, error) {
	if name == "" {
		return 0, errors.New("no name")
	}
	return core.NewText(name)
}

func newRig(in *Rig) (*rig, error) {
	if in.ID == "" {
		return nil, errors.New("no ID")
	}
	if len(in.Joints) > gfx.MaxPaletteJoints {
		return nil, fmt.Errorf("%d joints; a skin takes at most %d", len(in.Joints), gfx.MaxPaletteJoints)
	}
	r := &rig{id: in.ID, slots: in.Rig, joints: make([]joint, len(in.Joints))}
	for i, j := range in.Joints {
		name, err := label(j.Name)
		switch {
		case err != nil:
		case r.joint(j.Name) >= 0:
			err = errors.New("the name is used twice")
		case j.Parent < -1 || j.Parent >= i:
			err = fmt.Errorf("parent %d does not come before it", j.Parent)
		case !finite(j.InverseBind[:]...):
			err = errors.New("the inverse bind matrix is not finite")
		default:
			err = checkTransform(&j.Rest)
		}
		if err != nil {
			return nil, fmt.Errorf("joint %d %q: %w", i, j.Name, err)
		}
		r.joints[i] = joint{name: name, seed: seedOf("joint", in.ID, j.Name), parent: j.Parent, rest: writes(&j.Rest), inverse: j.InverseBind}
	}
	var err error
	if r.motion, err = newMotion(in); err != nil {
		return nil, err
	}
	if len(r.joints) > 0 {
		for _, s := range in.Slots {
			if s.Attach != "" && r.joint(s.Attach) < 0 {
				return nil, fmt.Errorf("slot %q attaches to joint %q, which is not in the skeleton", s.ID, s.Attach)
			}
		}
	}
	return r, nil
}

// joint returns the index of the named joint, or -1.
func (r *rig) joint(name string) int {
	t, err := core.NewText(name)
	if err != nil || t == 0 {
		return -1
	}
	return slices.IndexFunc(r.joints, func(j joint) bool { return j.name == t })
}

func newPart(in *Part, rigs map[string]*rig) (*part, error) {
	name, err := label(in.ID)
	if err != nil {
		return nil, err
	}
	p := &part{name: name, seed: seedOf("part", in.Rig, in.ID), attach: -1, rig: rigs[in.Rig],
		mesh: in.Mesh, skin: in.Skin, morphs: slices.Clone(in.Morphs)}
	switch {
	case p.rig == nil:
		return nil, fmt.Errorf("no rig %q", in.Rig)
	case in.Mesh == uuid.UUID{}:
		return nil, errors.New("no mesh")
	case in.Skin != uuid.UUID{} && len(p.rig.joints) == 0:
		return nil, fmt.Errorf("it has a skin, and rig %q no joints", in.Rig)
	}
	at := in.At
	if at == (world.Transform{}) {
		at = world.IdentityTransform()
	}
	if in.Skin != (uuid.UUID{}) {
		if at != world.IdentityTransform() {
			return nil, errors.New("a part with a skin follows its joints and cannot be placed")
		}
	} else if i := slices.IndexFunc(p.rig.slots.Slots, func(s characters.Slot) bool { return s.ID == in.Slot }); i >= 0 {
		p.attach = p.rig.joint(p.rig.slots.Slots[i].Attach)
	}
	if err := checkTransform(&at); err != nil {
		return nil, err
	}
	mw, err := gfx.NewMorphWeights(in.Morphs...)
	if err != nil {
		return nil, err
	}
	p.targets = mw.Targets
	mi := gfx.DefaultMeshInstance()
	mi.Mesh, mi.Material = in.Mesh, in.Material
	p.place, p.look = writes(&at), writes(&mi)
	return p, nil
}

// assemble makes a preset ready. What is wrong with one is for the
// characters that name it.
func (c *catalog) assemble(in *Preset, rigs map[string]*rig, list []characters.Part) *preset {
	p := &preset{name: in.ID, rig: rigs[in.Rig], seeds: map[pieceKey]uuid.UUID{}}
	refuse := func(err error) *preset {
		p.err = fmt.Errorf("preset %q: %w", in.ID, err)
		return p
	}
	if p.rig == nil {
		return refuse(fmt.Errorf("unknown rig %q", in.Rig))
	}
	var err error
	if p.actor, err = characters.Assemble(p.rig.slots, list, in.Preset); err != nil {
		return refuse(err)
	}
	clip, err := p.actor.Compile(nil)
	if err != nil {
		return refuse(err)
	}
	controls := clip.Sample(0, nil)
	h := sha256.New()
	add := func(kind uint8, name core.Text, seed uuid.UUID) {
		p.seeds[pieceKey{kind, name}] = seed
		h.Write(seed[:])
	}
	for _, j := range p.rig.joints {
		add(JointPiece, j.name, j.seed)
	}
	for _, in := range p.actor.Parts() {
		m := member{part: c.parts[core.MustText(in.ID)], controls: make([]int, len(in.Morphs))}
		for i, name := range in.Morphs {
			m.controls[i], _ = slices.BinarySearchFunc(controls, name, func(w characters.Weight, name string) int { return cmp.Compare(w.Morph, name) })
		}
		p.parts = append(p.parts, m)
		add(PartPiece, m.name, m.seed)
	}
	p.key = max(binary.BigEndian.Uint64(h.Sum(nil)), 1)
	return p
}

// preset returns the named preset. It is nil for none, when no preset is
// named or err says why.
func (c *catalog) preset(name core.Text) (*preset, error) {
	if name == 0 {
		return nil, nil
	}
	p := c.presets[name]
	if p == nil {
		return nil, fmt.Errorf("unknown preset %q", name)
	}
	if p.err != nil {
		return nil, p.err
	}
	return p, nil
}

// performance returns the script for the preset, compiled the first time.
func (c *catalog) performance(p *preset, preset, script core.Text) *performance {
	k := [2]core.Text{preset, script}
	if f := c.performances[k]; f != nil {
		return f
	}
	f := &performance{}
	s, ok := c.scripts[script]
	if !ok && script != 0 {
		f.err = fmt.Errorf("unknown script %q", script)
	} else if f.Performance, f.err = p.actor.Perform(s); f.err != nil {
		f.err = fmt.Errorf("preset %q: script %q: %w", p.name, script, f.err)
	}
	if f.err != nil {
		f.Performance, _ = p.actor.Perform(characters.Script{}) // an empty script has nothing to refuse
	}
	f.end = f.Length()
	c.performances[k] = f
	return f
}

// seedOf names a piece within any character that has it.
func seedOf(kind, rig, name string) uuid.UUID {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s %q %q", kind, rig, name))
	return uuid.UUID(sum[:16])
}

// tags start the stable IDs of the pieces, by kind, so that the instances of
// parts are told from others at a glance.
var tags = [2][6]byte{PartPiece: {'c', 'h', 'r', 'p', 'r', 't'}, JointPiece: {'c', 'h', 'r', 'j', 'n', 't'}}

func pieceID(kind uint8, character, seed uuid.UUID) uuid.UUID {
	id := world.SubID(character, seed)
	copy(id[:], tags[kind][:])
	return id
}

// PartID returns the stable ID of a part's entity.
func PartID(character uuid.UUID, rig, part string) uuid.UUID {
	return pieceID(PartPiece, character, seedOf("part", rig, part))
}

// JointID returns the stable ID of a joint's entity.
func JointID(character uuid.UUID, rig, joint string) uuid.UUID {
	return pieceID(JointPiece, character, seedOf("joint", rig, joint))
}

func checkTransform(t *world.Transform) error {
	if !finite(t.Position[:]...) || !finite(t.Scale[:]...) || !finite(t.Rotation.W, t.Rotation.V[0], t.Rotation.V[1], t.Rotation.V[2]) {
		return errors.New("the transform is not finite")
	}
	if l := t.Rotation.Len(); l < .999 || l > 1.001 {
		return fmt.Errorf("the rotation has length %v, not 1", l)
	}
	return nil
}

func finite(v ...float32) bool {
	for _, x := range v {
		if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
			return false
		}
	}
	return true
}
