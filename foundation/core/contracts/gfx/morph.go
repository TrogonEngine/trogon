package gfx

import (
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
)

// MorphTarget is a shape a mesh can be blended towards (a blend shape): at
// weight w, vertex Vertices[i] moves by w*Position[i], and its normal and
// tangent change by w*Normal[i] and w*Tangent[i] before they are normalised
// again. Targets add up, and all of them apply before skinning.
type MorphTarget struct {
	// Vertices are the vertices that move, ascending.
	Vertices []uint32
	// Position, Normal and Tangent have one delta per entry of Vertices, in
	// object units, or are empty. The renderer stores a component to within
	// 1/65534 of the largest one in its slice.
	Position, Normal, Tangent [][3]float32
}

// MorphAttributes displaces texture coordinates and linear vertex color.
// Each nonempty channel follows the corresponding MorphTarget.Vertices.
// Color (including alpha) is clamped once after blending all deltas.
// UV[1] and Color require MeshPosNormalUVTangentUV1Color.
type MorphAttributes struct {
	UV    [2][][2]float32
	Color [][4]float32
}

// Validate checks channel lengths and values for a target with count
// affected vertices. Empty channels contribute zero.
func (a *MorphAttributes) Validate(format MeshFormat, count int) error {
	if (len(a.UV[1]) != 0 || len(a.Color) != 0) && format != MeshPosNormalUVTangentUV1Color {
		return fmt.Errorf("UV1 and color require extra vertex attributes")
	}
	for i, n := range [...]int{len(a.UV[0]), len(a.UV[1]), len(a.Color)} {
		if n != 0 && n != count {
			return fmt.Errorf("%d %s deltas for %d vertices", n, [...]string{"UV0", "UV1", "color"}[i], count)
		}
	}
	valid := func(x float32) bool { return x >= -math.MaxFloat32 && x <= math.MaxFloat32 }
	for set, uv := range a.UV {
		for i, v := range uv {
			if !valid(v[0]) || !valid(v[1]) {
				return fmt.Errorf("invalid UV%d delta %d", set, i)
			}
		}
	}
	for i, c := range a.Color {
		for _, v := range c {
			if !valid(v) {
				return fmt.Errorf("invalid color delta %d", i)
			}
		}
	}
	return nil
}

// MaxActiveMorphs is the most morph targets that shape one instance. Of more
// the renderer takes those with the largest weights, whatever their sign,
// and of equal ones the lower targets. [RenderStats.Morphs] counts the rest.
const MaxActiveMorphs = 16

// MorphWeight is how far an instance is blended towards a target of its mesh
// ([MeshData.Morphs]). 0 is not at all and 1 is fully; other values, also
// negative ones, continue the line. Weights that are not finite count as 0.
type MorphWeight struct {
	Target uint32
	Weight float32
}

// MorphRange is a range of [FramePacket.Morphs]: Count weights from First.
// Instances may share one. It names a target at most once.
type MorphRange struct{ First, Count uint32 }

// AddMorphs appends the weights that are not 0, where weights[i] is that of
// target i, and returns their range for [Instance.Morphs].
func (p *FramePacket) AddMorphs(weights []float32) MorphRange {
	first := len(p.Morphs)
	for i, w := range weights {
		if w != 0 {
			p.Morphs = append(p.Morphs, MorphWeight{Target: uint32(i), Weight: w})
		}
	}
	return MorphRange{First: uint32(first), Count: uint32(len(p.Morphs) - first)}
}

// MorphStats count the morph targets of the last frame.
type MorphStats struct {
	Instances int // instances drawn in a morphed shape
	Weights   int // weights uploaded for them
	Overflow  int // weights left out past [MaxActiveMorphs]
}

// MaxMorphWeights is the most targets a [MorphWeights] sets.
const MaxMorphWeights = 64

// MorphWeights blends the gfx.mesh_instance of the same entity towards the
// morph targets of its mesh. Targets names them, and weight i of W0 to W15
// (four to a field) is that of name i. Names the mesh does not have are
// ignored, and targets that are not named keep the mesh's default weight.
//
// Use [NewMorphWeights], Set and At instead of the fields. Set and SetAt do
// not allocate, so animation may call them every tick. Keep Targets for the
// life of the entity: the process never forgets a list of names.
//
//god3:component name=gfx.morph_weights id=17 version=1
type MorphWeights struct {
	Targets core.Array `god3:"id=1,name=targets,class=authored,element=text,items=64"`
	W0      mgl32.Vec4 `god3:"id=2,name=w0,class=authored"`
	W1      mgl32.Vec4 `god3:"id=3,name=w1,class=authored"`
	W2      mgl32.Vec4 `god3:"id=4,name=w2,class=authored"`
	W3      mgl32.Vec4 `god3:"id=5,name=w3,class=authored"`
	W4      mgl32.Vec4 `god3:"id=6,name=w4,class=authored"`
	W5      mgl32.Vec4 `god3:"id=7,name=w5,class=authored"`
	W6      mgl32.Vec4 `god3:"id=8,name=w6,class=authored"`
	W7      mgl32.Vec4 `god3:"id=9,name=w7,class=authored"`
	W8      mgl32.Vec4 `god3:"id=10,name=w8,class=authored"`
	W9      mgl32.Vec4 `god3:"id=11,name=w9,class=authored"`
	W10     mgl32.Vec4 `god3:"id=12,name=w10,class=authored"`
	W11     mgl32.Vec4 `god3:"id=13,name=w11,class=authored"`
	W12     mgl32.Vec4 `god3:"id=14,name=w12,class=authored"`
	W13     mgl32.Vec4 `god3:"id=15,name=w13,class=authored"`
	W14     mgl32.Vec4 `god3:"id=16,name=w14,class=authored"`
	W15     mgl32.Vec4 `god3:"id=17,name=w15,class=authored"`
}

// DefaultMorphWeights is a new MorphWeights, which names no target.
func DefaultMorphWeights() MorphWeights {
	none, _ := core.NewArray(core.KindText, nil) // an empty array cannot fail
	return MorphWeights{Targets: none}
}

// NewMorphWeights returns a component for the named targets, all at weight 0.
// It fails for more than [MaxMorphWeights] names, and for empty, repeated and
// invalid ones (see [core.NewText]).
func NewMorphWeights(names ...string) (MorphWeights, error) {
	if len(names) > MaxMorphWeights {
		return MorphWeights{}, fmt.Errorf("gfx: %d morph targets (limit %d)", len(names), MaxMorphWeights)
	}
	seen := make(map[string]bool, len(names))
	for i, n := range names {
		if n == "" || seen[n] {
			return MorphWeights{}, fmt.Errorf("gfx: morph target %d: name %q is empty or repeated", i, n)
		}
		seen[n] = true
	}
	targets, err := core.NewTextArray(names)
	if err != nil {
		return MorphWeights{}, fmt.Errorf("gfx: morph targets: %w", err)
	}
	return MorphWeights{Targets: targets}, nil
}

// field returns the field that holds weights 4i to 4i+3.
func (m *MorphWeights) field(i int) *mgl32.Vec4 {
	return [...]*mgl32.Vec4{&m.W0, &m.W1, &m.W2, &m.W3, &m.W4, &m.W5, &m.W6, &m.W7,
		&m.W8, &m.W9, &m.W10, &m.W11, &m.W12, &m.W13, &m.W14, &m.W15}[i]
}

// Len returns the number of targets.
func (m *MorphWeights) Len() int { return min(m.Targets.Len(), MaxMorphWeights) }

// Index returns the index of the named target, or -1.
func (m *MorphWeights) Index(name string) int {
	t, err := core.NewText(name)
	if err != nil {
		return -1
	}
	for i := range m.Len() {
		if m.Targets.At(i) == core.TextValue(t) {
			return i
		}
	}
	return -1
}

// At returns the weight of target i.
func (m *MorphWeights) At(i int) float32 { return m.field(i / 4)[i%4] }

// SetAt sets the weight of target i.
func (m *MorphWeights) SetAt(i int, weight float32) { m.field(i / 4)[i%4] = weight }

// Set sets the weight of the named target. It reports whether there is one.
func (m *MorphWeights) Set(name string, weight float32) bool {
	i := m.Index(name)
	if i < 0 {
		return false
	}
	m.SetAt(i, weight)
	return true
}
