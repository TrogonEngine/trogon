package studio

import (
	"fmt"
	"image"
	"math"
	"slices"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/panels/character"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
)

// The engine draws characters: parts are uploaded once, then every frame
// sends joint matrices and morph weights. The software preview remains for
// hosts without the renderer, such as tests.

// figureActor is a character in a scene, posed when the scene is made.
type figureActor struct {
	asm     *character.Assembly
	mesh    *characterMesh
	pose    *character.Audition // nil for the base pose
	bind    bool                // stand in the bind pose instead
	weights map[string]float32
	colors  map[string]uint32 // sRGB, by material
	at      vec
}

// figureScene is all that a frame of the viewport depends on.
type figureScene struct {
	key     figureKey
	actors  []figureActor
	view    gfx.View // without its rectangle
	sun     gfx.DirectionalLight
	env     gfx.Environment
	lights  []gfx.Light
	props   []figureProp
	capture *figureCapture
}

type figureKey struct {
	mesh     *characterMesh
	asm      *character.Assembly
	pose     *character.Audition
	cursor   time.Duration
	mute     bool
	camera   meshCamera
	lighting meshLighting
	revision uint64 // of the stage
}

// figureProp is a set piece, uploaded when it is first used.
type figureProp struct {
	name  string
	color uint32 // sRGB
	at    mgl32.Mat4
}

// figureCapture is one picture taken besides the panel's.
type figureCapture struct {
	size image.Point
	view gfx.View
	done func(*image.RGBA, error)
	sent bool // it is in the frame being drawn
	at   int  // its view
}

type figureLayer struct {
	owner   *render.Renderer
	models  map[*character.Assembly]*figureModel
	props   map[figureProp]gfx.Instance
	key     figureKey
	capture *figureCapture
	active  bool
	frames  int // drawn since the last count
}

type figureModel struct {
	parts    []figurePart
	textures []gfx.TextureID
	err      error
}

type figurePart struct {
	source   *meshSource
	bones    []meshJoint
	targets  []string
	material string
	factor   [4]float32 // the material's own colour
	instance gfx.Instance
}

func (g *figureLayer) release() {
	for asm := range g.models {
		g.drop(asm)
	}
	for _, in := range g.props {
		_ = g.owner.DestroyMesh(in.Mesh)
		_ = g.owner.DestroyMaterial(in.Material)
	}
	*g = figureLayer{}
}

func (g *figureLayer) drop(asm *character.Assembly) {
	for _, p := range g.models[asm].parts {
		_ = g.owner.DestroyMesh(p.instance.Mesh)
		_ = g.owner.DestroyMaterial(p.instance.Material)
	}
	for _, t := range g.models[asm].textures {
		_ = g.owner.DestroyTexture(t)
	}
	delete(g.models, asm)
}

func linearColor(c uint32) [3]float32 {
	return [3]float32{meshLinear[c>>16&255], meshLinear[c>>8&255], meshLinear[c&255]}
}

// tintLook is a part's look before a material says otherwise.
func tintLook(id string) meshLook {
	c := linearColor(partTint(id))
	return meshLook{color: [4]float32{c[0], c[1], c[2], 1}, roughness: .8}
}

// model uploads the parts of a prepared mesh. A failure is kept, so that it
// is not tried again every frame.
func (g *figureLayer) model(a *figureActor) *figureModel {
	if m := g.models[a.asm]; m != nil {
		return m
	}
	m := &figureModel{}
	if g.models == nil {
		g.models = map[*character.Assembly]*figureModel{}
	}
	g.models[a.asm] = m
	images := map[*image.NRGBA]map[gfx.TextureFormat]gfx.TextureID{}
	for _, src := range a.mesh.sources {
		for i := range src.parts {
			p := &src.parts[i]
			if p.hidden {
				continue
			}
			if m.err = g.upload(m, src, p, images); m.err != nil {
				m.err = fmt.Errorf("%s: %w", p.source, m.err)
				return m
			}
		}
	}
	return m
}

func (g *figureLayer) upload(m *figureModel, src *meshSource, p *meshPart, images map[*image.NRGBA]map[gfx.TextureFormat]gfx.TextureID) error {
	out := figurePart{source: src, material: p.look.name, factor: p.look.color}
	skin := p.skin
	if len(skin) == 0 {
		skin = []meshJoint{{node: p.node, inverse: mgl32.Ident4()}}
	}
	data := gfx.MeshData{Label: p.source, Indices: p.indices, Skin: make([]gfx.Influence, len(p.base))}
	// Only the bones that move the part take room in its palette.
	remap := map[int]uint16{}
	bone := func(j int) (uint16, error) {
		k, ok := remap[j]
		if !ok {
			if len(out.bones) == gfx.MaxPaletteJoints {
				return 0, meshLimit("joints of a part", len(out.bones)+1, gfx.MaxPaletteJoints)
			}
			k = uint16(len(out.bones))
			remap[j] = k
			out.bones = append(out.bones, skin[j])
		}
		return k, nil
	}
	for i := range p.base {
		in := &data.Skin[i]
		if len(p.skin) == 0 {
			in.Weights[0] = 1
			if _, err := bone(0); err != nil {
				return err
			}
			continue
		}
		for k, w := range p.weights[i] {
			if w == 0 {
				continue
			}
			j, err := bone(int(p.joints[i][k]))
			if err != nil {
				return err
			}
			in.Joints[k], in.Weights[k] = j, w
		}
	}
	p.vertices(&data)
	for _, t := range p.targets {
		out.targets = append(out.targets, t.name)
	}

	look := p.look
	desc := gfx.MaterialDesc{Label: look.name, DoubleSided: true, Params: gfx.MaterialParams{
		BaseColor: mgl32.Vec4{1, 1, 1, 1}, Emissive: look.emissive, Metallic: look.metallic, Roughness: look.roughness, NormalScale: look.normalScale, AlphaCutoff: look.cutoff}}
	if p.unlit {
		desc.Features = []string{"UNLIT"}
	}
	switch {
	case p.blend:
		desc.Alpha = gfx.AlphaBlend
		desc.NoCastShadows = true
	case look.cutoff > 0:
		desc.Alpha = gfx.AlphaMask
	}
	texture := func(img *image.NRGBA, format gfx.TextureFormat) (gfx.TextureID, error) {
		if img == nil {
			return 0, nil
		}
		if id := images[img][format]; id != 0 {
			return id, nil
		}
		id, err := g.owner.UploadTexture(textureLevels(img, format))
		if err != nil {
			return 0, err
		}
		if images[img] == nil {
			images[img] = map[gfx.TextureFormat]gfx.TextureID{}
		}
		images[img][format] = id
		m.textures = append(m.textures, id)
		return id, nil
	}
	var base *image.NRGBA
	if p.texture != nil {
		base = p.texture.img
	}
	for _, t := range []struct {
		img    *image.NRGBA
		format gfx.TextureFormat
		dst    *gfx.TextureID
	}{
		{base, gfx.FormatRGBA8UnormSRGB, &desc.Textures.BaseColor},
		{look.normal, gfx.FormatRGBA8Unorm, &desc.Textures.Normal},
		{look.metalRough, gfx.FormatRGBA8Unorm, &desc.Textures.MetallicRoughness},
		{look.occlusion, gfx.FormatRGBA8Unorm, &desc.Textures.Occlusion},
		{look.glow, gfx.FormatRGBA8UnormSRGB, &desc.Textures.Emissive},
	} {
		var err error
		if *t.dst, err = texture(t.img, t.format); err != nil {
			return err
		}
	}
	mesh, err := g.owner.CreateMesh(&data)
	if err != nil {
		return err
	}
	mat, err := g.owner.CreateMaterial(&desc)
	if err != nil {
		_ = g.owner.DestroyMesh(mesh)
		return err
	}
	out.instance = gfx.Instance{Mesh: mesh, Material: mat, Transform: mgl32.Ident4()}
	m.parts = append(m.parts, out)
	return nil
}

// vertices writes the vertex data and morph targets. Normals the file lacks
// come from the triangles, those of a target from its own shape.
func (p *meshPart) vertices(data *gfx.MeshData) {
	n := len(p.base)
	weld := make([]int, n)
	first := make(map[[3]float32]int, n)
	for i, v := range p.base {
		j, ok := first[v]
		if !ok {
			j, first[v] = i, i
		}
		weld[i] = j
	}
	rest := faceNormals(p.base, p.indices, weld)
	normals := p.normals
	if len(normals) == 0 {
		normals = rest
	}
	var uv [][2]float32
	switch {
	case p.texture != nil:
		w, h := float32(p.texture.img.Rect.Dx()), float32(p.texture.img.Rect.Dy())
		uv = make([][2]float32, n)
		for i, c := range p.texture.coords {
			uv[i] = [2]float32{c[0] / w, c[1] / h}
		}
	case len(p.look.uv) == n:
		uv = p.look.uv
	}
	data.Format = gfx.MeshPosNormal
	if uv != nil {
		data.Format = gfx.MeshPosNormalUVTangent
	}
	if len(p.colors) == n {
		data.Format = gfx.MeshPosNormalUVTangentUV1Color
	}
	if uv == nil {
		uv = make([][2]float32, n)
	}
	var tangents [][4]float32
	if data.Format != gfx.MeshPosNormal {
		tangents = uvTangents(p.base, normals, uv, p.indices)
	}
	data.Vertices = make([]float32, 0, n*data.Format.Floats())
	for i, v := range p.base {
		data.Vertices = append(append(data.Vertices, v[:]...), normals[i][:]...)
		if tangents != nil {
			data.Vertices = append(append(data.Vertices, uv[i][:]...), tangents[i][:]...)
		}
		if data.Format == gfx.MeshPosNormalUVTangentUV1Color {
			data.Vertices = append(append(data.Vertices, uv[i][:]...), p.colors[i][:]...)
		}
	}
	for _, t := range p.targets {
		var out gfx.MorphTarget
		turned := t.normal
		if len(turned) == 0 {
			moved := make([][3]float32, n)
			for i, v := range p.base {
				moved[i] = vec(v).Add(vec(t.delta[i]))
			}
			turned = faceNormals(moved, p.indices, weld)
			for i := range turned {
				turned[i] = vec(turned[i]).Sub(vec(rest[i]))
			}
		}
		for i, d := range t.delta {
			if vec(d).LenSqr() > 1e-14 || vec(turned[i]).LenSqr() > 1e-6 {
				out.Vertices = append(out.Vertices, uint32(i))
				out.Position = append(out.Position, d)
				out.Normal = append(out.Normal, turned[i])
			}
		}
		data.Morphs = append(data.Morphs, out)
	}
}

func faceNormals(at [][3]float32, indices []uint32, weld []int) [][3]float32 {
	sum := make([]vec, len(at))
	for i := 0; i < len(indices); i += 3 {
		t := indices[i : i+3]
		a, b, c := vec(at[t[0]]), vec(at[t[1]]), vec(at[t[2]])
		face := b.Sub(a).Cross(c.Sub(a))
		for _, j := range t {
			sum[weld[j]] = sum[weld[j]].Add(face)
		}
	}
	out := make([][3]float32, len(at))
	for i := range out {
		out[i] = vec{0, 0, 1}
		if v := sum[weld[i]]; v.LenSqr() > 1e-24 {
			out[i] = v.Mul(1 / v.Len())
		}
	}
	return out
}

// uvTangents follow the first texture coordinate, as normal maps expect: V
// runs down the image and their green points up.
func uvTangents(at, normals [][3]float32, uv [][2]float32, indices []uint32) [][4]float32 {
	along, across := make([]vec, len(at)), make([]vec, len(at))
	for i := 0; i < len(indices); i += 3 {
		t := indices[i : i+3]
		a := vec(at[t[0]])
		e, f := vec(at[t[1]]).Sub(a), vec(at[t[2]]).Sub(a)
		o := uv[t[0]]
		s1, t1, s2, t2 := uv[t[1]][0]-o[0], uv[t[1]][1]-o[1], uv[t[2]][0]-o[0], uv[t[2]][1]-o[1]
		det := s1*t2 - s2*t1
		if math.Abs(float64(det)) < 1e-12 {
			continue
		}
		u, v := e.Mul(t2/det).Sub(f.Mul(t1/det)), f.Mul(s1/det).Sub(e.Mul(s2/det))
		for _, j := range t {
			along[j], across[j] = along[j].Add(u), across[j].Add(v)
		}
	}
	out := make([][4]float32, len(at))
	for i := range out {
		n := vec(normals[i])
		t := along[i].Sub(n.Mul(n.Dot(along[i])))
		if t.LenSqr() < 1e-12 {
			t = n.Cross(vec{0, 1, 0})
			if t.LenSqr() < 1e-6 {
				t = n.Cross(vec{1, 0, 0})
			}
		}
		if l := t.Len(); l > 0 {
			t = t.Mul(1 / l)
		} else {
			t = vec{1, 0, 0}
		}
		side := float32(1)
		if n.Cross(t).Dot(across[i]) > 0 {
			side = -1
		}
		out[i] = [4]float32{t[0], t[1], t[2], side}
	}
	return out
}

// textureLevels makes the mip chain, averaging colours in linear light.
func textureLevels(img *image.NRGBA, format gfx.TextureFormat) *gfx.TextureData {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	t := &gfx.TextureData{Width: uint32(w), Height: uint32(h), Format: format}
	pix := img.Pix
	if img.Stride != 4*w {
		pix = nil
		for y := range h {
			pix = append(pix, img.Pix[y*img.Stride:][:4*w]...)
		}
	}
	srgb := format == gfx.FormatRGBA8UnormSRGB
	for {
		t.Mips = append(t.Mips, pix)
		if w == 1 && h == 1 {
			return t
		}
		nw, nh := max(1, w/2), max(1, h/2)
		next := make([]byte, 4*nw*nh)
		for y := range nh {
			for x := range nw {
				for c := range 4 {
					var sum float32
					var whole int
					for k := range 4 {
						v := pix[4*(min(2*y+k/2, h-1)*w+min(2*x+k%2, w-1))+c]
						sum += meshLinear[v]
						whole += int(v)
					}
					out := uint8((whole + 2) / 4)
					if srgb && c < 3 {
						out = uint8(meshSRGB[int(sum*1024+.5)])
					}
					next[4*(y*nw+x)+c] = out
				}
			}
		}
		pix, w, h = next, nw, nh
	}
}

// draw fills an empty packet. It reports the first character that cannot be
// drawn.
func (g *figureLayer) draw(p *gfx.FramePacket, s *figureScene, panel image.Rectangle) error {
	for asm := range g.models {
		if !slices.ContainsFunc(s.actors, func(a figureActor) bool { return a.asm == asm }) {
			g.drop(asm)
		}
	}
	for i := range s.actors {
		if m := g.model(&s.actors[i]); m.err != nil {
			return m.err
		}
	}
	motion := uint64(1)
	for i := range s.actors {
		a := &s.actors[i]
		if len(a.mesh.sources) == 0 {
			continue
		}
		a.mesh.poseNodes(a.pose, a.bind)
		for _, part := range g.models[a.asm].parts {
			in := part.instance
			palette, joints := p.AddPalette(len(part.bones))
			for j, b := range part.bones {
				joints[j] = part.source.nodes[b.node].world.Mul4(b.inverse)
			}
			in.Palette = palette
			in.Transform = mgl32.Translate3D(a.at[0], a.at[1], a.at[2])
			if len(part.targets) > 0 {
				weights := make([]float32, len(part.targets))
				for k, name := range part.targets {
					weights[k] = a.weights[name]
				}
				in.Morphs = p.AddMorphs(weights)
			}
			in.Color = part.factor
			if c, ok := a.colors[part.material]; ok {
				rgb := linearColor(c)
				in.Color = mgl32.Vec4{rgb[0], rgb[1], rgb[2], part.factor[3]}
			}
			in.MotionID = motion
			motion++
			p.Instances = append(p.Instances, in)
		}
	}
	for _, prop := range s.props {
		in, err := g.prop(prop)
		if err != nil {
			return err
		}
		p.Instances = append(p.Instances, in)
	}
	v := s.view
	v.Target = gfx.TargetPanel
	v.X, v.Y, v.Width, v.Height = uint32(panel.Min.X), uint32(panel.Min.Y), uint32(panel.Dx()), uint32(panel.Dy())
	p.Views = append(p.Views, v)
	g.capture = s.capture
	if c := s.capture; c != nil {
		v := c.view
		v.Target, v.Width, v.Height = gfx.TargetOffscreen, uint32(c.size.X), uint32(c.size.Y)
		c.at, c.sent = len(p.Views), true
		p.Views = append(p.Views, v)
	}
	p.Sun, p.Environment = s.sun, s.env
	p.Lights = append(p.Lights, s.lights...)
	g.key = s.key
	g.frames++
	return nil
}

// readFigure hands over a picture once its frame has been drawn.
func (e *studio) readFigure(r *render.Renderer) {
	c := e.figures.capture
	if c == nil || !c.sent {
		return
	}
	e.figures.capture = nil
	img := image.NewRGBA(image.Rectangle{Max: c.size})
	c.done(img, r.ReadView(c.at, img.Pix))
}

// inspectScene shows a character as the editing panels do: orthographic,
// under one lamp.
func inspectScene(a figureActor, panel image.Rectangle) *figureScene {
	m := a.mesh
	w, h := float32(panel.Dx()), float32(panel.Dy())
	m.poseNodes(a.pose, a.bind)
	m.target = m.posedPivot()
	pr := m.projection(w, h)
	depth := max(1000, 4*m.extent.Len())
	view := mgl32.Translate3D(0, 0, -depth).Mul4(pr.rotation.Mat4()).Mul4(mgl32.Translate3D(-m.target[0], -m.target[1], -m.target[2]))
	proj := mgl32.Scale3D(2*pr.scale/w, 2*pr.scale/h, .5/depth)
	proj[14] = 1
	l := m.lighting.settings().light()
	return &figureScene{
		actors: []figureActor{a},
		view:   gfx.View{View: view, Proj: proj, Clear: gfx.Color{R: .017, G: .02, B: .024, A: 1}},
		sun:    gfx.DirectionalLight{Direction: vec{-l.key[0], l.key[1], -l.key[2]}, Color: vec{1, 1, 1}, Ambient: l.ambient},
		env:    gfx.Environment{NoBloom: true, NoContactShadows: true},
	}
}

func poseWeights(asm *character.Assembly, pose *character.Audition) map[string]float32 {
	list := asm.Controls
	out := map[string]float32{}
	if pose != nil {
		for _, w := range pose.Face.Weights {
			out[w.Morph] = float32(w.Value)
		}
		return out
	}
	for _, w := range list() {
		out[w.Morph] = float32(w.Value)
	}
	return out
}

// figureShown is the character the front view inspects.
func (e *studio) figureShown() (a figureActor, ok bool) {
	c := &e.char
	if !c.on || c.ed == nil || e.panelOpen || e.design.on || e.assetPanel != nil || e.closing != nil || e.previewDoc != nil || e.surfaceEditor != nil || e.frameReport.open {
		return a, false
	}
	a = figureActor{asm: c.ed.Assembly(), mesh: &c.mesh, pose: c.displayedPose()}
	switch {
	case c.machine != nil:
		if c.machine.preview != nil {
			a.pose = c.machine.preview.Pose
		}
	case c.reimport != nil:
		v := c.reimport
		if v.preview == nil {
			return a, false
		}
		a.asm, a.mesh, a.pose = v.preview.Assembly(), &v.mesh, v.sample
	}
	return a, a.asm != nil
}

func (e *studio) figureKey() figureKey {
	a, ok := e.figureShown()
	if !ok {
		return figureKey{}
	}
	if e.stageOn() {
		return figureKey{mesh: a.mesh, asm: a.asm, revision: e.char.stage.revision}
	}
	k := figureKey{mesh: a.mesh, asm: a.asm, pose: a.pose, camera: a.mesh.camera, lighting: a.mesh.lighting.settings()}
	if a.pose != nil {
		k.cursor, k.mute = a.pose.Cursor(), a.pose.MuteBody
	}
	if v := e.char.machine; v != nil && v.preview != nil {
		k.cursor = time.Duration(v.preview.Tick)
	}
	return k
}

func (e *studio) renderFigures(r *render.Renderer, p *gfx.FramePacket, panel image.Rectangle) bool {
	g := &e.figures
	was := g.active
	defer func() {
		if g.active != was {
			e.painted = image.Point{}
		}
	}()
	if g.owner != nil && g.owner != r {
		*g = figureLayer{} // the lost device took its resources along
	}
	key := e.figureKey()
	g.active = false
	if key == (figureKey{}) || r == nil {
		if g.owner != nil {
			g.release()
		}
		return false
	}
	if panel.Empty() || len(p.Views)+len(p.Instances) != 0 {
		return false
	}
	g.owner = r
	a, _ := e.figureShown()
	if !a.mesh.prepare(e.root, a.asm) {
		g.key = key
		return false
	}
	var s *figureScene
	if e.stageOn() {
		s = e.char.stage.scene(e, a, panel)
	} else {
		a.weights = poseWeights(a.asm, a.pose)
		s = inspectScene(a, panel)
	}
	key = e.figureKey()
	s.key = key
	if err := g.draw(p, s, panel); err != nil {
		p.Views, p.Instances, p.Palettes, p.Joints, p.Morphs, p.Lights = p.Views[:0], p.Instances[:0], p.Palettes[:0], p.Joints[:0], p.Morphs[:0], p.Lights[:0]
		g.key, g.capture = key, nil
		if s.capture != nil {
			s.capture.done(image.NewRGBA(image.Rectangle{Max: s.capture.size}), err)
		}
		if a.mesh.issue == nil {
			e.fail(fmt.Errorf("the engine cannot draw the character: %w", err))
			e.painted = image.Point{}
		}
		return false
	}
	g.active = true
	return true
}
