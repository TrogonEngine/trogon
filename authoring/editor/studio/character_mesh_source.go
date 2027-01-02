package studio

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"io/fs"
	"math"
	"os"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
	"github.com/trogonengine/trogon/actors/characters"
	"github.com/trogonengine/trogon/authoring/editor/panels/character"
)

// A source keeps the whole joint hierarchy, including non-joint parents.
// Only mesh nodes worn by this preset contribute triangles.
type meshSource struct {
	nodes []meshNode
	order []int
	parts []meshPart
}
type meshNode struct {
	joint       bool
	name        string
	parent      int
	bind, world mgl32.Mat4
}
type meshPart struct {
	source, slot string
	node         int
	color        uint32
	texture      *meshTexture
	hidden       bool
	unlit        bool
	blend        bool
	alpha        float32
	base         [][3]float32
	posed        []vec
	indices      []uint32
	targets      []meshMorph
	joints       [][4]uint16
	weights      [][4]float32
	skin         []meshJoint
	look         meshLook
	normals      [][3]float32 // from the file, or empty
	colors       [][4]float32 // linear vertex colours, or empty
}

// meshLook is what the engine needs of a glTF material and the software
// preview has no use for.
type meshLook struct {
	name                string
	color               [4]float32 // linear
	emissive            [3]float32
	metallic, roughness float32
	cutoff              float32      // of a masked material
	uv                  [][2]float32 // the first set, for maps without a base texture
	normalScale         float32
	normal, metalRough  *image.NRGBA
	occlusion, glow     *image.NRGBA
}
type meshJoint struct {
	node            int
	inverse, matrix mgl32.Mat4
}
type meshMorph struct {
	name   string
	delta  [][3]float32
	normal [][3]float32 // from the file, or empty
}

// Embedded buffers only. The assembly also checked the hierarchy, rig,
// inverse bind matrices and morph names. Recheck the source digest so a
// changed asset cannot be previewed against the old assembly.
type meshNoFS struct{}

func (meshNoFS) Open(string) (fs.File, error) { return nil, fs.ErrPermission }

func readCharacterMesh(root string, a *character.Assembly) ([]*meshSource, error) {
	files := make(map[string]*meshSource)
	var sources []*meshSource
	var budget meshBudget
	for _, part := range a.Parts {
		file, _, err := character.SplitPart(part.ID)
		if err != nil {
			return nil, err
		}
		if files[file] != nil {
			continue
		}
		data, err := fs.ReadFile(os.DirFS(root), file)
		if err != nil {
			return nil, err
		}
		if sha256.Sum256(data) != a.Sources[file] {
			return nil, fmt.Errorf("%s changed", file)
		}
		doc := new(gltf.Document)
		if err := gltf.NewDecoderFS(bytes.NewReader(data), meshNoFS{}).Decode(doc); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		src, err := budget.source(doc, file, a.Parts, a.Skeletons[file])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		sources = append(sources, src)
		files[file] = src
	}
	return sources, nil
}

type meshBudget struct {
	nodes, vertices, triangles, deltas int
	pixels, compressed                 int
	images                             map[*gltf.Image]*image.NRGBA
}

func (b *meshBudget) source(d *gltf.Document, file string, parts []characters.Part, skel *character.Skeleton) (*meshSource, error) {
	if err := chargeMesh("nodes", &b.nodes, len(d.Nodes), maxMeshNodes); err != nil {
		return nil, err
	}
	if skel == nil || len(skel.Nodes) != len(d.Nodes) {
		return nil, errors.New("missing resolved skeleton")
	}
	s := &meshSource{nodes: make([]meshNode, len(d.Nodes)), order: skel.Order}
	for i, n := range skel.Nodes {
		s.nodes[i] = meshNode{name: n.Name, parent: n.Parent, joint: n.Joint, bind: n.Bind}
	}
	for _, part := range parts {
		if part.Source != file {
			continue
		}
		_, name, _ := character.SplitPart(part.ID)
		for i, n := range d.Nodes {
			if n.Mesh == nil || n.Name != name {
				continue
			}
			var skin []meshJoint
			if n.Skin != nil {
				if *n.Skin < 0 || *n.Skin >= len(d.Skins) || d.Skins[*n.Skin] == nil {
					return nil, errors.New("invalid skin")
				}
				sk := d.Skins[*n.Skin]
				if err := meshLimit("skin joints", len(sk.Joints), maxSkinJoints); err != nil {
					return nil, fmt.Errorf("%s: %w", name, err)
				}
				skin = make([]meshJoint, len(sk.Joints))
				for j, node := range sk.Joints {
					if node < 0 || node >= len(s.nodes) {
						return nil, fmt.Errorf("%s: joint outside skeleton", name)
					}
					skin[j] = meshJoint{node: node, inverse: mgl32.Ident4()}
				}
				if sk.InverseBindMatrices != nil {
					a, err := meshAccessor(d, *sk.InverseBindMatrices, len(skin))
					if err != nil || a.Count != len(skin) {
						return nil, fmt.Errorf("%s: invalid inverse bind count", name)
					}
					matrices, err := modeler.ReadInverseBindMatrices(d, a, nil)
					if err != nil {
						return nil, err
					}
					for j, m := range matrices {
						for k := range 16 {
							skin[j].inverse[k] = m[k%4][k/4] // modeler rows to mgl32 columns
						}
					}
				}
				for j := range skin {
					bone := &skin[j]
					bone.inverse = skel.Nodes[bone.node].Rebind.Mul4(bone.inverse)
				}
			}
			if *n.Mesh < 0 || *n.Mesh >= len(d.Meshes) || d.Meshes[*n.Mesh] == nil {
				return nil, fmt.Errorf("%s: invalid mesh", name)
			}
			for _, primitive := range d.Meshes[*n.Mesh].Primitives {
				p := meshPart{source: part.ID, slot: part.Slot, node: i, color: partTint(part.ID), skin: skin, look: tintLook(part.ID)}
				if err := b.primitive(d, primitive, part.Morphs, &p); err != nil {
					return nil, fmt.Errorf("%s: %w", name, err)
				}
				s.parts = append(s.parts, p)
			}
		}
	}
	if len(s.parts) == 0 {
		return nil, errors.New("no preview triangles")
	}
	return s, nil
}

func meshAccessor(d *gltf.Document, i, limit int) (*gltf.Accessor, error) {
	if i < 0 || i >= len(d.Accessors) || d.Accessors[i] == nil || d.Accessors[i].Count <= 0 || d.Accessors[i].Count > limit {
		return nil, fmt.Errorf("invalid or oversized accessor %d", i)
	}
	return d.Accessors[i], nil
}

func (b *meshBudget) primitive(d *gltf.Document, pr *gltf.Primitive, names []string, p *meshPart) error {
	if pr == nil || pr.Mode != gltf.PrimitiveTriangles {
		return errors.New("preview needs triangles")
	}
	id, ok := pr.Attributes[gltf.POSITION]
	if !ok {
		return errors.New("missing positions")
	}
	a, err := meshAccessor(d, id, math.MaxInt)
	if err != nil {
		return err
	}
	n := a.Count
	if err := chargeMesh("vertices", &b.vertices, n, maxMeshVertices); err != nil {
		return err
	}
	if p.base, err = modeler.ReadPosition(d, a, nil); err != nil {
		return err
	}
	p.posed = make([]vec, n)
	indexCount := n
	if pr.Indices != nil {
		a, err = meshAccessor(d, *pr.Indices, math.MaxInt)
		if err != nil {
			return err
		}
		indexCount = a.Count
	}
	if indexCount%3 != 0 {
		return errors.New("invalid triangle count")
	}
	if err := chargeMesh("triangles", &b.triangles, indexCount/3, maxMeshTriangles); err != nil {
		return err
	}
	if pr.Indices != nil {
		if p.indices, err = modeler.ReadIndices(d, a, nil); err != nil {
			return err
		}
		for _, v := range p.indices {
			if v >= uint32(n) {
				return errors.New("index outside mesh")
			}
		}
	} else {
		p.indices = make([]uint32, n)
		for i := range n {
			p.indices[i] = uint32(i)
		}
	}
	if pr.Material != nil {
		i := *pr.Material
		if i < 0 || i >= len(d.Materials) || d.Materials[i] == nil {
			return errors.New("invalid material")
		}
		if err := b.material(d, pr, d.Materials[i], p); err != nil {
			return err
		}
		b.maps(d, pr, d.Materials[i], p)
	}
	for j, target := range pr.Targets {
		id, ok := target[gltf.POSITION]
		if !ok {
			continue
		}
		if err := chargeMesh("position deltas", &b.deltas, n, maxMeshDeltas); err != nil {
			return err
		}
		a, err = meshAccessor(d, id, n)
		if j >= len(names) || err != nil || a.Count != n {
			return errors.New("invalid morph size")
		}
		v, err := modeler.ReadPosition(d, a, nil)
		if err != nil {
			return err
		}
		m := meshMorph{name: names[j], delta: v}
		if m.normal, err = meshVectors(d, target, gltf.NORMAL, n); err != nil {
			return err
		}
		p.targets = append(p.targets, m)
	}
	if p.normals, err = meshVectors(d, pr.Attributes, gltf.NORMAL, n); err != nil {
		return err
	}
	if p.colors, err = meshColors(d, pr.Attributes, n); err != nil {
		return err
	}
	if len(p.skin) == 0 {
		return nil
	}
	ja, j := pr.Attributes[gltf.JOINTS_0]
	wa, w := pr.Attributes[gltf.WEIGHTS_0]
	if !j || !w {
		return errors.New("missing joint weights")
	}
	a, err = meshAccessor(d, ja, n)
	if err != nil || a.Count != n {
		return errors.New("invalid joints")
	}
	if p.joints, err = modeler.ReadJoints(d, a, nil); err != nil {
		return err
	}
	a, err = meshAccessor(d, wa, n)
	if err != nil || a.Count != n {
		return errors.New("invalid weights")
	}
	if p.weights, err = modeler.ReadWeights(d, a, nil); err != nil {
		return err
	}
	for i, ws := range p.weights {
		var sum float32
		for k, v := range ws {
			if !(v >= 0 && v <= 1) || v != 0 && int(p.joints[i][k]) >= len(p.skin) {
				return errors.New("invalid joint influence")
			}
			sum += v
		}
		if sum == 0 {
			return errors.New("unweighted vertex")
		}
		for k := range ws {
			p.weights[i][k] /= sum
		}
	}
	return nil
}

// meshVectors reads an optional vector attribute of n vertices.
func meshVectors(d *gltf.Document, attrs gltf.PrimitiveAttributes, name string, n int) ([][3]float32, error) {
	id, ok := attrs[name]
	if !ok {
		return nil, nil
	}
	a, err := meshAccessor(d, id, n)
	if err != nil || a.Count != n {
		return nil, fmt.Errorf("invalid %s count", name)
	}
	return modeler.ReadNormal(d, a, nil)
}

// meshColors reads the vertex colours, which glTF stores linear.
func meshColors(d *gltf.Document, attrs gltf.PrimitiveAttributes, n int) ([][4]float32, error) {
	id, ok := attrs[gltf.COLOR_0]
	if !ok {
		return nil, nil
	}
	a, err := meshAccessor(d, id, n)
	if err != nil || a.Count != n {
		return nil, errors.New("invalid vertex color count")
	}
	raw, err := modeler.ReadColor64(d, a, nil)
	if err != nil {
		return nil, err
	}
	out := make([][4]float32, n)
	for i, c := range raw {
		for k, v := range c {
			out[i][k] = float32(v) / 65535
		}
	}
	return out, nil
}
