package character

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"math"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
)

// ExportOptions chooses what an export bakes in.
type ExportOptions struct {
	Colors map[string]uint32 // packed sRGB by material, from [Preset.LookColors]
}

// ExportReport tells what an export wrote.
type ExportReport struct {
	Parts, Joints, Animations int
	Skipped                   []string // motions that do not fit, with the reason
}

const exportFPS = 30

// Export writes the character as one GLB: the worn parts on one skeleton in
// the preset's base pose, every motion that fits it and every dialogue line
// with its mouth, face and body, sampled 30 times a second. The sources and
// the preset stay as they are.
func (c *Cast) Export(w io.Writer, opt ExportOptions) (ExportReport, error) {
	if c.Assembly == nil {
		return ExportReport{}, errors.New("the character does not assemble")
	}
	x := &exporter{cast: c, opt: opt, out: gltf.NewDocument(), joints: map[string]int{}}
	x.out.Asset.Generator = "Trogon Studio"
	scene := &gltf.Scene{Name: c.Preset.Name()}
	x.out.Scenes = []*gltf.Scene{scene}
	var rights []string
	for _, file := range c.Preset.sources() {
		doc, err := x.source(file)
		if err != nil {
			return x.report, fmt.Errorf("%s: %w", file, err)
		}
		if r := doc.Asset.Copyright; !slices.Contains(rights, r) {
			rights = append(rights, r)
		}
	}
	for i, r := range rights {
		if i > 0 {
			x.out.Asset.Copyright += "; "
		}
		x.out.Asset.Copyright += r
	}
	for i := range x.out.Nodes {
		if x.nodes[i].parent < 0 {
			scene.Nodes = append(scene.Nodes, i)
		}
	}

	clips, err := c.Clips()
	if err != nil {
		x.report.Skipped = append(x.report.Skipped, err.Error())
	}
	for _, choice := range clips {
		clip, err := c.Clip(&choice)
		switch {
		case err != nil:
			x.report.Skipped = append(x.report.Skipped, err.Error())
			continue
		case !clip.Fits(c.Assembly):
			x.report.Skipped = append(x.report.Skipped, choice.Name+" needs other joints")
			continue
		}
		a, err := performLine(c.Assembly, c.Preset, Line{ID: "motion", FPS: motionFPS, Length: max(clip.Duration(), time.Millisecond), Clip: clip})
		if err != nil {
			return x.report, err
		}
		x.animate(choice.Name, a)
	}
	for _, l := range c.Preset.Lines {
		a, err := c.Perform(l.ID, nil)
		if err != nil {
			return x.report, err
		}
		x.animate(l.ID, a)
	}
	x.report.Animations = len(x.out.Animations)
	enc := gltf.NewEncoder(w)
	enc.AsBinary = true
	return x.report, enc.Encode(x.out)
}

type exporter struct {
	cast   *Cast
	opt    ExportOptions
	out    *gltf.Document
	nodes  []exportNode   // beside out.Nodes
	joints map[string]int // by name
	report ExportReport
}

type exportNode struct {
	parent int
	joint  string // the name, for a node that moves
	bind   mgl32.Mat4
	morphs []string
}

// source copies the worn parts of a file and what they hang on.
func (x *exporter) source(file string) (*gltf.Document, error) {
	data, err := fs.ReadFile(os.DirFS(x.cast.root), file)
	if err != nil {
		return nil, err
	}
	doc, err := decodePart(data)
	if err != nil {
		return nil, err
	}
	asm := x.cast.Assembly
	skel := asm.Skeletons[file]
	if skel == nil || len(skel.Nodes) != len(doc.Nodes) {
		return nil, errors.New("the file changed, reopen the character")
	}
	c := &copier{from: doc, x: x, nodes: map[int]int{}, skins: map[int]int{}, materials: map[int]int{}, textures: map[int]int{}, images: map[int]int{}, samplers: map[int]int{}, accessors: map[int]int{}}
	for _, part := range asm.Parts {
		if part.Source != file {
			continue
		}
		_, name, _ := SplitPart(part.ID)
		for i, n := range doc.Nodes {
			if n.Mesh == nil || n.Name != name {
				continue
			}
			if err := c.part(i, skel, part.Morphs); err != nil {
				return nil, fmt.Errorf("%s: %w", name, err)
			}
			x.report.Parts++
		}
	}
	return doc, nil
}

// copier renumbers what one file refers to.
type copier struct {
	from                                                           *gltf.Document
	x                                                              *exporter
	nodes, skins, materials, textures, images, samplers, accessors map[int]int
}

// node copies a node without its mesh, after its parents. Files share the
// joints of a name.
func (c *copier) node(i int, skel *Skeleton) (int, error) {
	if k, ok := c.nodes[i]; ok {
		return k, nil
	}
	x, n := c.x, skel.Nodes[i]
	if n.Joint {
		if k, ok := x.joints[n.Name]; ok {
			c.nodes[i] = k
			return k, nil
		}
	}
	parent := -1
	if n.Parent >= 0 {
		var err error
		if parent, err = c.node(n.Parent, skel); err != nil {
			return 0, err
		}
	}
	node := exportNode{parent: parent, bind: n.Bind}
	rest := n.Bind
	if n.Joint {
		node.joint = n.Name
		if o, ok := x.cast.Assembly.Offsets[n.Name]; ok {
			rest = o.Apply(rest)
		}
	}
	t, r, s, ok := splitMatrix(rest)
	if !ok {
		return 0, fmt.Errorf("node %q is sheared or flat and cannot be exported", n.Name)
	}
	k := len(x.out.Nodes)
	x.out.Nodes = append(x.out.Nodes, &gltf.Node{Name: n.Name, Translation: t, Rotation: r, Scale: s})
	x.nodes = append(x.nodes, node)
	if parent >= 0 {
		x.out.Nodes[parent].Children = append(x.out.Nodes[parent].Children, k)
	}
	if n.Joint {
		x.joints[n.Name] = k
		x.report.Joints++
	}
	c.nodes[i] = k
	return k, nil
}

func (c *copier) part(i int, skel *Skeleton, morphs []string) error {
	x, n := c.x, c.from.Nodes[i]
	k, err := c.node(i, skel)
	if err != nil {
		return err
	}
	out := x.out.Nodes[k]
	x.nodes[k].morphs, out.Extras = morphs, n.Extras // with the slot, so that it can be a part again
	src := c.from.Meshes[*n.Mesh]
	mesh := &gltf.Mesh{Name: src.Name, Extras: map[string]any{"targetNames": morphs}}
	if len(morphs) == 0 {
		mesh.Extras = nil
	}
	for _, pr := range src.Primitives {
		p := &gltf.Primitive{Mode: pr.Mode, Attributes: gltf.PrimitiveAttributes{}}
		for _, name := range slices.Sorted(maps.Keys(pr.Attributes)) {
			if p.Attributes[name], err = c.attribute(name, pr.Attributes[name]); err != nil {
				return err
			}
		}
		if pr.Indices != nil {
			id, err := c.accessor(*pr.Indices, gltf.TargetElementArrayBuffer)
			if err != nil {
				return err
			}
			p.Indices = &id
		}
		for _, t := range pr.Targets {
			target := gltf.PrimitiveAttributes{}
			for _, name := range slices.Sorted(maps.Keys(t)) {
				if target[name], err = c.attribute(name, t[name]); err != nil {
					return err
				}
			}
			p.Targets = append(p.Targets, target)
		}
		if pr.Material != nil {
			id, err := c.material(*pr.Material)
			if err != nil {
				return err
			}
			p.Material = &id
		}
		mesh.Primitives = append(mesh.Primitives, p)
	}
	for _, m := range morphs {
		mesh.Weights = append(mesh.Weights, x.cast.Preset.Weights[m])
	}
	out.Mesh = gltf.Index(len(x.out.Meshes))
	x.out.Meshes = append(x.out.Meshes, mesh)
	if n.Skin != nil {
		id, err := c.skin(*n.Skin, skel)
		if err != nil {
			return err
		}
		out.Skin = &id
	}
	return nil
}

func (c *copier) skin(i int, skel *Skeleton) (int, error) {
	if k, ok := c.skins[i]; ok {
		return k, nil
	}
	src := c.from.Skins[i]
	inverse := make([][4][4]float32, len(src.Joints))
	if src.InverseBindMatrices != nil {
		a, err := c.source(*src.InverseBindMatrices)
		if err != nil {
			return 0, err
		}
		read, err := modeler.ReadInverseBindMatrices(c.from, a, nil)
		if err != nil {
			return 0, err
		}
		if len(read) < len(src.Joints) {
			return 0, errors.New("invalid inverse bind count")
		}
		copy(inverse, read)
	} else {
		for j := range inverse {
			for k := range 4 {
				inverse[j][k][k] = 1
			}
		}
	}
	skin := &gltf.Skin{Name: src.Name}
	for j, node := range src.Joints {
		k, err := c.node(node, skel)
		if err != nil {
			return 0, err
		}
		skin.Joints = append(skin.Joints, k)
		// modeler has rows, mgl32 columns.
		var m mgl32.Mat4
		for e := range 16 {
			m[e] = inverse[j][e%4][e/4]
		}
		m = skel.Nodes[node].Rebind.Mul4(m)
		for e := range 16 {
			inverse[j][e%4][e/4] = m[e]
		}
	}
	skin.InverseBindMatrices = gltf.Index(modeler.WriteInverseBindMatrices(c.x.out, inverse))
	c.skins[i] = len(c.x.out.Skins)
	c.x.out.Skins = append(c.x.out.Skins, skin)
	return c.skins[i], nil
}

func (c *copier) source(i int) (*gltf.Accessor, error) {
	if i < 0 || i >= len(c.from.Accessors) || c.from.Accessors[i] == nil {
		return nil, fmt.Errorf("missing accessor %d", i)
	}
	return c.from.Accessors[i], nil
}

// attribute copies a vertex attribute. Core glTF has no integer positions,
// normals or tangents, and only normalized unsigned texture coordinates.
func (c *copier) attribute(name string, i int) (int, error) {
	k, err := c.accessor(i, gltf.TargetArrayBuffer)
	if err != nil {
		return 0, err
	}
	a := c.x.out.Accessors[k]
	unsigned := a.ComponentType == gltf.ComponentUbyte || a.ComponentType == gltf.ComponentUshort
	switch {
	case a.ComponentType == gltf.ComponentFloat:
	case name == gltf.POSITION, name == gltf.NORMAL, name == gltf.TANGENT,
		strings.HasPrefix(name, "TEXCOORD_") && !(unsigned && a.Normalized):
		c.x.use("KHR_mesh_quantization", true)
	}
	return k, nil
}

func (c *copier) accessor(i int, target gltf.Target) (int, error) {
	if k, ok := c.accessors[i]; ok {
		return k, nil
	}
	a, err := c.source(i)
	if err != nil {
		return 0, err
	}
	data, err := modeler.ReadAccessor(c.from, a, nil)
	if err != nil {
		return 0, err
	}
	k := modeler.WriteAccessor(c.x.out, target, data)
	out := c.x.out.Accessors[k]
	out.Normalized, out.Min, out.Max = a.Normalized, a.Min, a.Max
	c.accessors[i] = k
	return k, nil
}

func (c *copier) material(i int) (int, error) {
	if k, ok := c.materials[i]; ok {
		return k, nil
	}
	if i < 0 || i >= len(c.from.Materials) || c.from.Materials[i] == nil {
		return 0, fmt.Errorf("missing material %d", i)
	}
	m := *c.from.Materials[i]
	m.Extensions = nil
	for name, ext := range c.from.Materials[i].Extensions {
		// An extension that names textures would point at the wrong ones.
		if data, err := json.Marshal(ext); err == nil && !bytes.Contains(data, []byte(`"index"`)) {
			if m.Extensions == nil {
				m.Extensions = gltf.Extensions{}
			}
			m.Extensions[name] = ext
			c.x.use(name, false)
		}
	}
	info := func(t **gltf.TextureInfo) error {
		if *t == nil {
			return nil
		}
		v := **t
		id, err := c.texture(v.Index)
		v.Index, v.Extensions, *t = id, c.transform(v.Extensions), &v
		return err
	}
	if m.PBRMetallicRoughness != nil {
		p := *m.PBRMetallicRoughness
		m.PBRMetallicRoughness = &p
		if err := errors.Join(info(&p.BaseColorTexture), info(&p.MetallicRoughnessTexture)); err != nil {
			return 0, err
		}
	}
	if err := info(&m.EmissiveTexture); err != nil {
		return 0, err
	}
	if t := m.NormalTexture; t != nil && t.Index != nil {
		v := *t
		id, err := c.texture(*t.Index)
		if err != nil {
			return 0, err
		}
		v.Index, v.Extensions, m.NormalTexture = &id, c.transform(v.Extensions), &v
	}
	if t := m.OcclusionTexture; t != nil && t.Index != nil {
		v := *t
		id, err := c.texture(*t.Index)
		if err != nil {
			return 0, err
		}
		v.Index, v.Extensions, m.OcclusionTexture = &id, c.transform(v.Extensions), &v
	}
	if col, ok := c.x.opt.Colors[m.Name]; ok {
		p := gltf.PBRMetallicRoughness{}
		if m.PBRMetallicRoughness != nil {
			p = *m.PBRMetallicRoughness
		}
		f := p.BaseColorFactorOrDefault()
		for k := range 3 {
			f[k] = srgbToLinear(float64(col>>(16-8*k)&255) / 255)
		}
		p.BaseColorFactor = &f
		m.PBRMetallicRoughness = &p
	}
	c.materials[i] = len(c.x.out.Materials)
	c.x.out.Materials = append(c.x.out.Materials, &m)
	return c.materials[i], nil
}

// transform keeps what a texture binding says of its UVs, of its extensions.
func (c *copier) transform(ext gltf.Extensions) gltf.Extensions {
	const name = "KHR_texture_transform"
	t, ok := ext[name]
	if !ok {
		return nil
	}
	c.x.use(name, slices.Contains(c.from.ExtensionsRequired, name))
	return gltf.Extensions{name: t}
}

// use declares an extension of the file.
func (x *exporter) use(name string, required bool) {
	if !slices.Contains(x.out.ExtensionsUsed, name) {
		x.out.ExtensionsUsed = append(x.out.ExtensionsUsed, name)
	}
	if required && !slices.Contains(x.out.ExtensionsRequired, name) {
		x.out.ExtensionsRequired = append(x.out.ExtensionsRequired, name)
	}
}

func srgbToLinear(v float64) float64 {
	if v <= .04045 {
		return v / 12.92
	}
	return math.Pow((v+.055)/1.055, 2.4)
}

func (c *copier) texture(i int) (int, error) {
	if k, ok := c.textures[i]; ok {
		return k, nil
	}
	if i < 0 || i >= len(c.from.Textures) || c.from.Textures[i] == nil || c.from.Textures[i].Source == nil {
		return 0, fmt.Errorf("missing texture %d", i)
	}
	src := c.from.Textures[i]
	image, err := c.image(*src.Source)
	if err != nil {
		return 0, err
	}
	t := &gltf.Texture{Name: src.Name, Source: &image}
	if s := src.Sampler; s != nil && *s >= 0 && *s < len(c.from.Samplers) {
		k, ok := c.samplers[*s]
		if !ok {
			k = len(c.x.out.Samplers)
			c.samplers[*s] = k
			c.x.out.Samplers = append(c.x.out.Samplers, c.from.Samplers[*s])
		}
		t.Sampler = &k
	}
	c.textures[i] = len(c.x.out.Textures)
	c.x.out.Textures = append(c.x.out.Textures, t)
	return c.textures[i], nil
}

func (c *copier) image(i int) (int, error) {
	if k, ok := c.images[i]; ok {
		return k, nil
	}
	if i < 0 || i >= len(c.from.Images) || c.from.Images[i] == nil {
		return 0, fmt.Errorf("missing image %d", i)
	}
	im := c.from.Images[i]
	var data []byte
	var err error
	mime := im.MimeType
	switch {
	case im.BufferView != nil && *im.BufferView >= 0 && *im.BufferView < len(c.from.BufferViews):
		data, err = modeler.ReadBufferView(c.from, c.from.BufferViews[*im.BufferView])
	case im.IsEmbeddedResource():
		data, err = im.MarshalData()
		if mime == "" {
			mime = "image/png"
			if bytes.HasPrefix(data, []byte{0xff, 0xd8}) {
				mime = "image/jpeg"
			}
		}
	default:
		err = fmt.Errorf("image %q is not embedded in the file", im.URI)
	}
	if err != nil {
		return 0, err
	}
	k, err := modeler.WriteImage(c.x.out, im.Name, mime, bytes.NewReader(data))
	c.images[i] = k
	return k, err
}

// splitMatrix takes a local transform apart, unless it is sheared.
func splitMatrix(m mgl32.Mat4) (t [3]float64, r [4]float64, s [3]float64, ok bool) {
	scale := mgl32.Vec3{m.Col(0).Vec3().Len(), m.Col(1).Vec3().Len(), m.Col(2).Vec3().Len()}
	if min(scale[0], scale[1], scale[2]) < 1e-8 {
		return t, r, s, false
	}
	if m.Mat3().Det() < 0 {
		scale[0] = -scale[0]
	}
	turn := m
	for i := range 3 {
		for k := range 3 {
			turn[i*4+k] /= scale[i]
		}
		t[i], s[i] = float64(m[12+i]), float64(scale[i])
		turn[12+i] = 0
	}
	q := mgl32.Mat4ToQuat(turn).Normalize()
	for i := range 3 {
		r[i] = float64(q.V[i])
	}
	r[3] = float64(q.W)
	return t, r, s, matrixNear(q.Mat4(), turn, 2e-3)
}

// animate samples a performance and keeps the channels that move.
func (x *exporter) animate(name string, a *Audition) {
	frames := max(1, int(math.Ceil(a.Line().Length.Seconds()*exportFPS-1e-6))) + 1
	times := make([]float32, frames)
	moves := make([][][3]float32, len(x.nodes))
	turns := make([][][4]float32, len(x.nodes))
	sizes := make([][][3]float32, len(x.nodes))
	shapes := make([][]float32, len(x.nodes))
	for f := range frames {
		at := min(time.Duration(f)*time.Second/exportFPS, a.Line().Length)
		times[f] = float32(at.Seconds())
		a.Seek(at)
		weights := map[string]float32{}
		for _, w := range a.Face.Weights {
			weights[w.Morph] = float32(w.Value)
		}
		for i, n := range x.nodes {
			if n.joint != "" {
				t, r, s, _ := splitMatrix(a.JointTransform(n.joint, n.bind))
				q := [4]float32{float32(r[0]), float32(r[1]), float32(r[2]), float32(r[3])}
				if f > 0 {
					p := turns[i][f-1]
					if p[0]*q[0]+p[1]*q[1]+p[2]*q[2]+p[3]*q[3] < 0 {
						q = [4]float32{-q[0], -q[1], -q[2], -q[3]}
					}
				}
				moves[i] = append(moves[i], [3]float32{float32(t[0]), float32(t[1]), float32(t[2])})
				turns[i] = append(turns[i], q)
				sizes[i] = append(sizes[i], [3]float32{float32(s[0]), float32(s[1]), float32(s[2])})
			}
			for _, m := range n.morphs {
				shapes[i] = append(shapes[i], weights[m])
			}
		}
	}
	anim := &gltf.Animation{Name: name}
	input := -1
	add := func(node int, path gltf.TRSProperty, data any) {
		if input < 0 {
			input = modeler.WriteAccessor(x.out, gltf.TargetNone, times)
			x.out.Accessors[input].Min, x.out.Accessors[input].Max = []float64{0}, []float64{float64(times[len(times)-1])}
		}
		anim.Channels = append(anim.Channels, &gltf.AnimationChannel{Sampler: len(anim.Samplers), Target: gltf.AnimationChannelTarget{Node: gltf.Index(node), Path: path}})
		anim.Samplers = append(anim.Samplers, &gltf.AnimationSampler{Input: input, Output: modeler.WriteAccessor(x.out, gltf.TargetNone, data)})
	}
	for i, n := range x.nodes {
		if n.joint != "" {
			rest := x.out.Nodes[i]
			t, r, s := rest.Translation, rest.Rotation, rest.Scale
			if differs(moves[i], [3]float32{float32(t[0]), float32(t[1]), float32(t[2])}) {
				add(i, gltf.TRSTranslation, moves[i])
			}
			if differs(turns[i], [4]float32{float32(r[0]), float32(r[1]), float32(r[2]), float32(r[3])}) {
				add(i, gltf.TRSRotation, turns[i])
			}
			if differs(sizes[i], [3]float32{float32(s[0]), float32(s[1]), float32(s[2])}) {
				add(i, gltf.TRSScale, sizes[i])
			}
		}
		if k := len(n.morphs); k > 0 {
			mesh := x.out.Meshes[*x.out.Nodes[i].Mesh]
			if slices.ContainsFunc(slices.Collect(slices.Chunk(shapes[i], k)), func(w []float32) bool {
				for j, v := range w {
					if math.Abs(float64(v)-mesh.Weights[j]) > 1e-4 {
						return true
					}
				}
				return false
			}) {
				add(i, gltf.TRSWeights, shapes[i])
			}
		}
	}
	if len(anim.Channels) > 0 {
		x.out.Animations = append(x.out.Animations, anim)
	}
}

func differs[V [3]float32 | [4]float32](keys []V, rest V) bool {
	return slices.ContainsFunc(keys, func(k V) bool {
		for i := range len(k) {
			if math.Abs(float64(k[i]-rest[i])) > 1e-5 {
				return true
			}
		}
		return false
	})
}
