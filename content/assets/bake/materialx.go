package bake

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// MaterialXSettings are the "settings" of a .mtlx file's .meta.
type MaterialXSettings struct {
	// Material names the surfacematerial that the file's own GUID stands
	// for. The default is the first. The others get GUIDs of their own.
	Material string `json:"material,omitempty"`
	// Compression and MaxTextureSize are those of [TextureSettings].
	Compression    string `json:"compression,omitempty"`
	MaxTextureSize uint32 `json:"max_texture_size,omitempty"`
	// DisplacementScale multiplies the height of the relief, which many
	// libraries give without a real size. 0 leaves the relief out. The
	// default is 1.
	DisplacementScale float64 `json:"displacement_scale"`
	// EmissionScale multiplies the emitted light. The default is 1.
	EmissionScale float64 `json:"emission_scale"`
}

// MaterialXImporter imports the surface materials of MaterialX documents.
type MaterialXImporter struct{}

// Name implements [Importer].
func (MaterialXImporter) Name() string { return "materialx" }

// Version implements [Importer].
func (MaterialXImporter) Version() int { return 2 }

// Extensions implements [Importer].
func (MaterialXImporter) Extensions() []string { return []string{".mtlx"} }

// Import implements [Importer].
func (MaterialXImporter) Import(ctx context.Context, in *ImportContext) error {
	return importMaterialX(ctx, in, nil)
}

// importMaterialX emits the materials of a document. With a listing it only
// names what it would emit, and looks into no image.
func importMaterialX(ctx context.Context, in *ImportContext, listing *Listing) error {
	s := MaterialXSettings{DisplacementScale: 1, EmissionScale: 1}
	if err := in.DecodeSettings(&s); err != nil {
		return err
	}
	if !(math.Abs(s.DisplacementScale) <= 1e6 && s.EmissionScale >= 0 && s.EmissionScale <= 1e6) {
		return fmt.Errorf("%w: %s.meta settings: a scale is out of range", assets.ErrUnsupported, in.Path)
	}
	fail := func(err error) error { return fmt.Errorf("%s: %w", in.Path, err) }
	count := 0
	root, err := parseMX(in.Source, &count)
	if err != nil {
		return fail(err)
	}
	var c codecs
	defer c.close()
	d := &mxDoc{in: in, root: root, memo: map[mxMemo]*mxValue{}, scopes: map[mxMemo]*mxScope{}, busy: map[mxMemo]bool{},
		bitmaps: map[string]*mxBitmap{}, files: map[string]*mxBitmap{}, warned: map[string]bool{},
		load: func(data []byte) ([]byte, int, int, error) { return decodeImage(ctx, &c, data, in.Limits) }}
	if listing != nil {
		d.load = func([]byte) ([]byte, int, int, error) { return []byte{255, 255, 255, 255}, 1, 1, nil }
	}
	if err := d.include(root, in.Path, map[string]bool{in.Path: true}, &count); err != nil {
		return fail(err)
	}
	var found []*mxElem
	for _, tag := range []string{"surfacematerial", "standard_surface", "open_pbr_surface", "gltf_pbr", "UsdPreviewSurface"} {
		for _, c := range root.children {
			if c.tag == tag {
				found = append(found, c)
			}
		}
		// Shaders count by themselves only in a document without materials.
		if tag == "surfacematerial" && len(found) > 0 {
			break
		}
	}
	first := 0
	if s.Material != "" {
		first = slices.IndexFunc(found, func(e *mxElem) bool { return e.name() == s.Material })
	}
	if len(found) == 0 || first < 0 {
		return fail(fmt.Errorf("%w: no surface material %q in the document", assets.ErrUnsupported, s.Material))
	}
	found[0], found[first] = found[first], found[0]
	for i, e := range found {
		if err := ctx.Err(); err != nil {
			return err
		}
		b := &mxBake{mxDoc: d, ctx: ctx, s: s, name: e.name()}
		var m *assets.Material
		var err error
		if listing == nil {
			m, err = b.material(e)
		} else {
			_, err = b.surface(e) // decides whether the engine has the material
		}
		if d.err != nil {
			err = d.err
		}
		if err != nil && i > 0 && errors.Is(err, assets.ErrUnsupported) {
			d.warn(MaterialXNode, e, "Use standard_surface, open_pbr_surface or gltf_pbr.", "the material is left out: %v", err)
			continue
		}
		if err != nil {
			return fail(err)
		}
		name := ""
		if i > 0 {
			name = e.name()
		}
		if listing == nil {
			in.Emit(name, m)
			continue
		}
		listing.Sure = append(listing.Sure, in.GUIDOf(assets.KindMaterial, name))
		for slot := range assets.NumTextureSlots {
			listing.Maybe = append(listing.Maybe, in.GUIDOf(assets.KindTexture, b.textureName(slot)))
		}
	}
	return nil
}

// mxLook is a surface in the engine's terms, still as expressions.
type mxLook struct {
	color, emission, specular, sheenTint, absorption, subsurface [3]*mxExpr

	metallic, roughness, occlusion, opacity    *mxExpr
	specularWeight, ior                        *mxExpr
	coat, coatRoughness, sheen, sheenRoughness *mxExpr
	anisotropy, rotation                       *mxExpr // rotation in radians
	film, filmThickness, filmIOR               *mxExpr // thickness in nanometres
	transmission, thickness                    *mxExpr
	height                                     *mxExpr   // in the mesh's units
	normal                                     []*mxExpr // nil for none

	thin, twoSided bool
	alpha          string // "opaque", "mask", "blend", or "" to judge by the opacity
	cutoff         float64
	vertex         bool // the colour already has the vertex colour in it
}

// surface finds the shader node behind a material and reads it.
func (b *mxBake) surface(e *mxElem) (*mxLook, error) {
	top := &mxScope{graph: b.root}
	s, n := top, e
	if e.tag == "surfacematerial" {
		if n = e.inputs["surfaceshader"]; n == nil {
			return nil, fmt.Errorf("%w: %s has no surface shader", assets.ErrUnsupported, e.path())
		}
		if v := e.inputs["backsurfaceshader"]; v != nil {
			b.warn(MaterialXInput, e, "Use one shader for both sides.", "the shader of the back is left out")
		}
	}
	for range mxMaxDepth {
		if n.tag != "input" && n.tag != "output" {
			g, def := b.implementation(n)
			if g == nil {
				break
			}
			s = b.scope(s, g, n, def)
			if n = b.output(g, ""); n == nil {
				return nil, b.err
			}
			continue
		}
		if name := n.attrs["interfacename"]; name != "" && s.caller != nil && s.caller.inputs[name] != nil {
			s, n = s.outer, s.caller.inputs[name]
			continue
		}
		if name := n.attrs["nodegraph"]; name != "" {
			g, outer := b.findGraph(s, name)
			if g == nil {
				return nil, corrupt("%s: no node graph %q", n.path(), name)
			}
			s = b.scope(outer, g, g, nil)
			if n = b.output(g, n.attrs["output"]); n == nil {
				return nil, b.err
			}
			continue
		}
		next := s.graph.named[n.attrs["nodename"]]
		if next == nil {
			return nil, corrupt("%s: no node %q", n.path(), n.attrs["nodename"])
		}
		n = next
	}
	c := &mxCall{mxDoc: b.mxDoc, s: s, n: n, size: 1}
	var look *mxLook
	switch n.tag {
	case "standard_surface":
		look = c.standardSurface()
	case "open_pbr_surface":
		look = c.openPBR()
	case "gltf_pbr":
		look = c.gltfPBR()
	case "UsdPreviewSurface":
		look = c.usdPreview()
	default:
		return nil, fmt.Errorf("%w: %s: a surface of the kind %s; use standard_surface, open_pbr_surface or gltf_pbr", assets.ErrUnsupported, n.path(), n.tag)
	}
	if e.tag == "surfacematerial" && e.inputs["displacementshader"] != nil {
		b.displacement(top, e.inputs["displacementshader"], look)
	}
	if look.height != nil {
		look.height = b.mul(look.height, b.num(b.s.DisplacementScale))
	}
	for i := range 3 {
		look.emission[i] = b.mul(look.emission[i], b.num(b.s.EmissionScale))
	}
	return look, nil
}

func (b *mxBake) displacement(s *mxScope, e *mxElem, look *mxLook) {
	for range mxMaxDepth {
		if name := e.attrs["nodegraph"]; name != "" {
			g, outer := b.findGraph(s, name)
			if g == nil {
				b.fail("%s: no node graph %q", e.path(), name)
				return
			}
			s = b.scope(outer, g, g, nil)
			if e = b.output(g, e.attrs["output"]); e == nil {
				return
			}
			continue
		}
		n := s.graph.named[e.attrs["nodename"]]
		if n == nil {
			b.fail("%s: no node %q", e.path(), e.attrs["nodename"])
			return
		}
		if n.tag != "displacement" {
			b.warn(MaterialXNode, n, "Use a displacement node.", "a displacement of the kind %s is left out", n.tag)
			return
		}
		c := &mxCall{mxDoc: b.mxDoc, s: s, n: n, size: 1}
		v := c.input("displacement")
		if v != nil && len(v.c) > 1 {
			b.warn(MaterialXNode, n, "Use a height, which moves the surface along its normal.", "a displacement by vectors is left out")
			return
		}
		look.height = b.mul(c.one("displacement", 0), c.one("scale", 1))
		return
	}
}

func (c *mxCall) color(name string, def ...float64) [3]*mxExpr {
	return [3]*mxExpr(c.vec(name, 3, def...))
}

func (c *mxCall) scaled(a [3]*mxExpr, by *mxExpr) [3]*mxExpr {
	for i := range a {
		a[i] = c.mul(a[i], by)
	}
	return a
}

func (c *mxCall) mixed(a, b [3]*mxExpr, t *mxExpr) [3]*mxExpr {
	for i := range a {
		a[i] = c.mix(a[i], b[i], t)
	}
	return a
}

// dropped warns of inputs that the engine has nothing for, if they are set
// to something other than their neutral value.
func (c *mxCall) dropped(neutral float64, names ...string) {
	for _, name := range names {
		v := c.input(name)
		if v == nil || v.world {
			continue
		}
		if !slices.ContainsFunc(v.c, func(e *mxExpr) bool { return !e.is(neutral) }) {
			continue
		}
		c.warn(MaterialXInput, c.n, "Set the input to its default to silence this.", "%s is left out", name)
	}
}

// blank is a look without any of the extra layers.
func (c *mxCall) blank() *mxLook {
	zero, unit := c.num(0), c.num(1)
	none, white := [3]*mxExpr{zero, zero, zero}, [3]*mxExpr{unit, unit, unit}
	return &mxLook{color: white, emission: none, specular: white, sheenTint: white, absorption: none, subsurface: none,
		metallic: zero, roughness: unit, occlusion: unit, opacity: unit, specularWeight: unit, ior: c.num(1.5),
		coat: zero, coatRoughness: zero, sheen: zero, sheenRoughness: zero, anisotropy: zero, rotation: zero,
		film: zero, filmThickness: zero, filmIOR: c.num(1.5), transmission: zero, thickness: zero, cutoff: .5}
}

// direction reads the normal of a shader.
func (c *mxCall) direction(name string, look *mxLook) {
	v := c.input(name)
	switch {
	case v == nil || v.world:
	case v.tangent && len(v.c) == 3:
		look.normal = v.c
	default:
		c.warn(MaterialXInput, c.n, "Connect a normalmap node.", "%s is not relative to the surface and is left out", name)
	}
}

// glass reads how light goes through. Without a depth the colour tints the
// surface; with one it is what is left of white after that way.
func (c *mxCall) glass(look *mxLook, weight string, prefix string) {
	look.transmission = c.one(weight, 0)
	if look.transmission.is(0) {
		return
	}
	tint, depth := c.color(prefix+"color", 1), c.one(prefix+"depth", 0)
	if depth.is(0) {
		look.color = c.mixed(look.color, tint, look.transmission)
	} else {
		look.color = c.mixed(look.color, [3]*mxExpr{c.num(1), c.num(1), c.num(1)}, look.transmission)
		for i := range 3 {
			look.absorption[i] = c.div(c.sub(c.num(0), c.op(mxLn, tint[i])), depth)
		}
	}
	if !look.thin {
		look.thickness = c.num(.05)
		c.warn(MaterialXInput, c.n, "Set the thickness on a .material file.", "the document does not say how thick the glass is; it bends light like a pane of 5 cm")
	}
}

// coated darkens and tints what lies under a coloured coat.
func (c *mxCall) coated(look *mxLook, tint [3]*mxExpr) {
	for i := range 3 {
		look.color[i] = c.mul(look.color[i], c.mix(c.num(1), tint[i], look.coat))
	}
}

// sheenColor splits a sheen into its strength and its hue.
func (c *mxCall) sheenColor(look *mxLook, weight *mxExpr, color [3]*mxExpr) {
	top := c.max(color[0], c.max(color[1], color[2]))
	look.sheen = c.mul(weight, top)
	for i := range 3 {
		look.sheenTint[i] = c.div(color[i], top)
	}
}

// Autodesk Standard Surface, version 1.0.1.
func (c *mxCall) standardSurface() *mxLook {
	l := c.blank()
	l.thin = c.fixed("thin_walled", 0) != 0
	l.twoSided = l.thin
	l.color = c.scaled(c.color("base_color", 1), c.one("base", .8))
	if v := c.one("subsurface", 0); !v.is(0) {
		l.color = c.mixed(l.color, c.color("subsurface_color", 1), v)
		l.subsurface = c.scaled(c.scaled(c.color("subsurface_radius", 1), c.one("subsurface_scale", 1)), v)
	}
	l.metallic, l.roughness = c.one("metalness", 0), c.one("specular_roughness", .2)
	l.specularWeight, l.specular, l.ior = c.one("specular", 1), c.color("specular_color", 1), c.one("specular_IOR", 1.5)
	l.anisotropy, l.rotation = c.one("specular_anisotropy", 0), c.mul(c.one("specular_rotation", 0), c.num(2*math.Pi))
	c.glass(l, "transmission", "transmission_")
	c.sheenColor(l, c.one("sheen", 0), c.color("sheen_color", 1))
	l.sheenRoughness = c.one("sheen_roughness", .3)
	l.coat, l.coatRoughness = c.one("coat", 0), c.one("coat_roughness", .1)
	c.coated(l, c.color("coat_color", 1))
	if l.filmThickness = c.one("thin_film_thickness", 0); !l.filmThickness.is(0) {
		l.film, l.filmIOR = c.num(1), c.one("thin_film_IOR", 1.5)
	}
	l.emission = c.scaled(c.color("emission_color", 1), c.one("emission", 0))
	o := c.color("opacity", 1)
	l.opacity = o[0]
	if o[1] != o[0] || o[2] != o[0] {
		l.opacity = c.dot(o[:], c.constant(.2126, .7152, .0722).c)
		c.warn(MaterialXInput, c.n, "Use a grey opacity.", "a coloured opacity is read as its brightness")
	}
	c.direction("normal", l)
	c.dropped(0, "diffuse_roughness", "transmission_scatter", "transmission_scatter_anisotropy", "transmission_dispersion", "transmission_extra_roughness",
		"subsurface_anisotropy", "coat_affect_color", "coat_affect_roughness")
	if !l.coat.is(0) {
		c.dropped(1.5, "coat_IOR")
		c.dropped(0, "coat_anisotropy", "coat_normal")
	}
	c.dropped(0, "tangent")
	return l
}

// OpenPBR Surface, version 1.1.
func (c *mxCall) openPBR() *mxLook {
	l := c.blank()
	l.thin = c.fixed("geometry_thin_walled", 0) != 0
	l.twoSided = l.thin
	l.color = c.scaled(c.color("base_color", .8), c.one("base_weight", 1))
	if v := c.one("subsurface_weight", 0); !v.is(0) {
		l.color = c.mixed(l.color, c.color("subsurface_color", .8), v)
		l.subsurface = c.scaled(c.scaled(c.color("subsurface_radius_scale", 1, .5, .25), c.one("subsurface_radius", 1)), v)
	}
	l.metallic, l.roughness = c.one("base_metalness", 0), c.one("specular_roughness", .3)
	l.specularWeight, l.specular, l.ior = c.one("specular_weight", 1), c.color("specular_color", 1), c.one("specular_ior", 1.5)
	l.anisotropy = c.one("specular_roughness_anisotropy", 0)
	c.glass(l, "transmission_weight", "transmission_")
	c.sheenColor(l, c.one("fuzz_weight", 0), c.color("fuzz_color", 1))
	l.sheenRoughness = c.one("fuzz_roughness", .5)
	l.coat, l.coatRoughness = c.one("coat_weight", 0), c.one("coat_roughness", 0)
	c.coated(l, c.color("coat_color", 1))
	if l.film = c.one("thin_film_weight", 0); !l.film.is(0) {
		l.filmThickness, l.filmIOR = c.mul(c.one("thin_film_thickness", .5), c.num(1000)), c.one("thin_film_ior", 1.4)
	}
	l.emission = c.scaled(c.color("emission_color", 1), c.one("emission_luminance", 0))
	l.opacity = c.one("geometry_opacity", 1)
	c.direction("geometry_normal", l)
	c.dropped(0, "base_diffuse_roughness", "transmission_scatter", "transmission_scatter_anisotropy", "transmission_dispersion_scale", "subsurface_scatter_anisotropy")
	if !l.coat.is(0) {
		c.dropped(1.6, "coat_ior")
		c.dropped(0, "coat_roughness_anisotropy", "geometry_coat_normal", "geometry_coat_tangent")
	}
	c.dropped(0, "geometry_tangent")
	return l
}

// gltfPBR reads glTF's material with its extensions.
func (c *mxCall) gltfPBR() *mxLook {
	l := c.blank()
	l.color, l.metallic, l.roughness, l.occlusion = c.color("base_color", 1), c.one("metallic", 1), c.one("roughness", 1), c.one("occlusion", 1)
	l.specularWeight, l.specular, l.ior = c.one("specular", 1), c.color("specular_color", 1), c.one("ior", 1.5)
	l.anisotropy, l.rotation = c.one("anisotropy_strength", 0), c.one("anisotropy_rotation", 0)
	l.coat, l.coatRoughness = c.one("clearcoat", 0), c.one("clearcoat_roughness", 0)
	c.sheenColor(l, c.num(1), c.color("sheen_color", 0))
	l.sheenRoughness = c.one("sheen_roughness", 0)
	if l.film = c.one("iridescence", 0); !l.film.is(0) {
		l.filmThickness, l.filmIOR = c.one("iridescence_thickness", 100), c.one("iridescence_ior", 1.3)
	}
	l.emission = c.scaled(c.color("emissive", 0), c.one("emissive_strength", 1))
	l.opacity = c.one("alpha", 1)
	l.alpha = [3]string{"opaque", "mask", "blend"}[min(2, max(0, int(c.fixed("alpha_mode", 0))))]
	l.cutoff = c.fixed("alpha_cutoff", .5)
	if l.transmission = c.one("transmission", 0); !l.transmission.is(0) {
		l.thickness = c.one("thickness", 0)
		if way := c.one("attenuation_distance", 0); !way.is(0) {
			for i, a := range c.color("attenuation_color", 1) {
				l.absorption[i] = c.div(c.sub(c.num(0), c.op(mxLn, a)), way)
			}
		}
		c.dropped(0, "dispersion")
	}
	c.direction("normal", l)
	if !l.coat.is(0) {
		c.dropped(0, "clearcoat_normal")
	}
	c.dropped(0, "tangent")
	return l
}

// usdPreview reads USD's preview surface, version 2.6.
func (c *mxCall) usdPreview() *mxLook {
	l := c.blank()
	l.color, l.roughness, l.occlusion = c.color("diffuseColor", .18), c.one("roughness", .5), c.one("occlusion", 1)
	l.metallic, l.ior = c.one("metallic", 0), c.one("ior", 1.5)
	if c.fixed("useSpecularWorkflow", 0) != 0 {
		c.warn(MaterialXInput, c.n, "Use the metallic workflow.", "the specular workflow is replaced by a surface that is no metal")
		l.metallic = c.num(0)
	}
	l.coat, l.coatRoughness = c.one("clearcoat", 0), c.one("clearcoatRoughness", .01)
	l.emission = c.color("emissiveColor", 0)
	l.opacity = c.one("opacity", 1)
	if l.cutoff = c.fixed("opacityThreshold", 0); l.cutoff > 0 {
		l.alpha = "mask"
	}
	c.direction("normal", l)
	if v := c.one("displacement", 0); !v.is(0) {
		l.height = v
	}
	return l
}

// mxBake turns the look of one material into the engine's.
type mxBake struct {
	*mxDoc
	ctx  context.Context
	s    MaterialXSettings
	name string

	scale        float64 // repeats per unit of the UVs
	set          int     // the UV set
	wrapU, wrapV assets.Wrap
	nearest      bool
	limits       map[*mxExpr][2]float64
	out          assets.Material
	slots        [assets.NumTextureSlots][4]*mxExpr
	graph        gfx.SurfaceGraph
	nodes        map[*mxExpr]int
	free         []mxChannel
}

// mxChannel is a place in a texture that a surface graph can read.
type mxChannel struct {
	slot  assets.TextureSlot
	ch    int
	leaf  string
	color bool // stored as sRGB
}

func (l *mxLook) fields() []*[3]*mxExpr {
	return []*[3]*mxExpr{&l.color, &l.emission, &l.specular, &l.sheenTint, &l.absorption, &l.subsurface}
}

func (l *mxLook) scalars() map[string]**mxExpr {
	return map[string]**mxExpr{"metalness": &l.metallic, "roughness": &l.roughness, "occlusion": &l.occlusion, "opacity": &l.opacity,
		"specular weight": &l.specularWeight, "index of refraction": &l.ior, "coat": &l.coat, "coat roughness": &l.coatRoughness,
		"sheen": &l.sheen, "sheen roughness": &l.sheenRoughness, "anisotropy": &l.anisotropy, "rotation of the anisotropy": &l.rotation,
		"thin film": &l.film, "film thickness": &l.filmThickness, "film index of refraction": &l.filmIOR,
		"transmission": &l.transmission, "thickness": &l.thickness, "height": &l.height}
}

// all lists every expression of the look, always in the same order.
func (l *mxLook) all() []**mxExpr {
	var out []**mxExpr
	for _, f := range l.fields() {
		out = append(out, &f[0], &f[1], &f[2])
	}
	s := l.scalars()
	for _, k := range sortedKeys(s) {
		if *s[k] != nil {
			out = append(out, s[k])
		}
	}
	for i := range l.normal {
		out = append(out, &l.normal[i])
	}
	return out
}

func (b *mxBake) material(e *mxElem) (*assets.Material, error) {
	look, err := b.surface(e)
	if err != nil {
		return nil, err
	}
	if b.err != nil {
		return nil, b.err
	}
	b.place(e, look)
	// An output that does not fit in the surface graph is made simpler and
	// everything is laid out again. Each turn simplifies one more.
	for {
		again, err := b.layout(e, look)
		if err != nil {
			return nil, err
		}
		if !again {
			break
		}
	}
	return b.finish(e)
}

// place chooses the repeats, the UV set and the edges that all textures of
// the material share, and bends every image to them.
func (b *mxBake) place(e *mxElem, look *mxLook) {
	images, seen := []*mxExpr{}, map[*mxExpr]bool{}
	var sets []int
	collect := func() {
		images, sets, seen = images[:0], sets[:0], map[*mxExpr]bool{}
		for _, x := range look.all() {
			(*x).walk(seen, func(x *mxExpr) {
				if x.op == mxImage {
					images = append(images, x)
				}
				if (x.op == mxU || x.op == mxV) && !slices.Contains(sets, int(x.k)) {
					sets = append(sets, int(x.k))
				}
			})
		}
	}
	change := func(f func(*mxExpr) *mxExpr) {
		memo := map[*mxExpr]*mxExpr{}
		for _, x := range look.all() {
			*x = b.rebuild(*x, memo, f)
		}
		collect()
	}
	collect()
	if len(sets) > 0 {
		b.set = sets[0]
	}
	if len(sets) > 1 || b.set > 1 {
		b.set = min(1, b.set)
		b.warn(MaterialXInput, e, "Use one set of UVs for a material.", "only the UV set %d is used", b.set)
	}
	change(func(x *mxExpr) *mxExpr {
		if (x.op == mxU || x.op == mxV) && x.k != 0 {
			return b.intern(mxKey{op: x.op})
		}
		return nil
	})

	// How far an image moves when the UVs move by one says how often it
	// repeats; what repeats by itself adds nothing.
	type placing struct{ m [2][2]float64 }
	placings := map[[2]*mxExpr]placing{}
	b.scale = 0
	for _, x := range images {
		k := [2]*mxExpr{x.in[0], x.in[1]}
		if _, ok := placings[k]; ok {
			continue
		}
		p := placing{m: [2][2]float64{{1, 0}, {0, 1}}}
		if x.in[0].pixel || x.in[1].pixel {
			b.warn(MaterialXNode, e, "Place the image by its UVs.", "the image %s is placed by the UVs, not by positions, noise or vertex colours", x.image.name)
		} else {
			for i, in := range k {
				prog := newMXProgram(in)
				v := prog.run([]float64{.3, 1.3, .3}, []float64{.3, .3, 1.3}, nil)[prog.out[0]]
				p.m[i] = [2]float64{v[1] - v[0], v[2] - v[0]}
			}
		}
		placings[k] = p
		for _, row := range p.m {
			for _, v := range row {
				if v = math.Abs(v); v > 1e-6 {
					b.scale = mxDivisor(b.scale, v)
				}
			}
		}
	}
	if b.scale == 0 {
		b.scale = 1
	}
	b.scale = min(10000, b.scale)
	change(func(x *mxExpr) *mxExpr {
		if x.op != mxImage {
			return nil
		}
		k := [2]*mxExpr{x.in[0], x.in[1]}
		p, ok := placings[k]
		if !ok || !x.in[0].pixel && !x.in[1].pixel && b.whole(p.m) {
			return nil
		}
		if !x.in[0].pixel && !x.in[1].pixel {
			b.warn(MaterialXInput, e, "Use tilings that are multiples of each other, and turns of 90 degrees.", "the placing of the image %s does not repeat with the material; the nearest that does is used", x.image.name)
		}
		key := x.mxKey
		uv := []*mxExpr{b.intern(mxKey{op: mxU}), b.intern(mxKey{op: mxV})}
		for i := range 2 {
			key.in[i] = b.num(0)
			for j := range 2 {
				key.in[i] = b.add(key.in[i], b.mul(uv[j], b.num(math.Round(p.m[i][j]/b.scale)*b.scale)))
			}
		}
		return b.intern(key)
	})

	// A sampler does the edges only if it is the same for all images and
	// each lies on the UVs as it is.
	type edges struct{ u, v string }
	var kinds []edges
	plain, uv := true, [2]*mxExpr{b.intern(mxKey{op: mxU}), b.intern(mxKey{op: mxV})}
	b.nearest = len(images) > 0
	for _, x := range images {
		if k := (edges{x.image.wrapU, x.image.wrapV}); !slices.Contains(kinds, k) {
			kinds = append(kinds, k)
		}
		plain = plain && x.in[0] == uv[0] && x.in[1] == uv[1]
		b.nearest = b.nearest && x.image.nearest
	}
	if len(kinds) == 0 || len(kinds) == 1 && kinds[0] == (edges{"periodic", "periodic"}) {
		return
	}
	if len(kinds) == 1 && plain && !b.unrolled(look) {
		wrap := map[string]assets.Wrap{"clamp": assets.WrapClamp, "mirror": assets.WrapMirror}
		b.wrapU, b.wrapV = wrap[kinds[0].u], wrap[kinds[0].v]
	} else {
		b.warn(MaterialXInput, e, "Use the same edges for all images of a material, and no tiling with them.", "images that end at their edge repeat")
	}
	repeating := map[*mxBitmap]*mxBitmap{}
	change(func(x *mxExpr) *mxExpr {
		if x.op != mxImage {
			return nil
		}
		k := x.mxKey
		if repeating[k.image] == nil {
			m := *k.image
			m.wrapU, m.wrapV = "periodic", "periodic"
			repeating[k.image] = &m
		}
		k.image = repeating[k.image]
		return b.intern(k)
	})
}

// unrolled reports whether something reads the UVs besides the images. It
// would go on past the edge where the images stop.
func (b *mxBake) unrolled(look *mxLook) bool {
	seen, found := map[*mxExpr]bool{}, false
	for _, x := range look.all() {
		(*x).walk(seen, func(x *mxExpr) {
			if x.op == mxImage || x.op == mxU || x.op == mxV {
				return
			}
			for _, a := range x.in {
				found = found || a != nil && (a.op == mxU || a.op == mxV)
			}
		})
	}
	return found
}

// mxDivisor is the largest number that both are multiples of. It gives up
// at a sixteenth of the smaller: textures would have to be too large.
func mxDivisor(a, b float64) float64 {
	if a == 0 {
		return b
	}
	least := min(a, b) / 16
	x, y := max(a, b), min(a, b)
	for y > 1e-4*x && y > least*.999 {
		r := x - y*math.Round(x/y)
		x, y = y, math.Abs(r)
		if y <= 1e-4*x {
			return x
		}
	}
	return min(a, b)
}

func (b *mxBake) whole(m [2][2]float64) bool {
	for _, row := range m {
		for _, v := range row {
			if v /= b.scale; math.Abs(v-math.Round(v)) > 1e-3 {
				return false
			}
		}
	}
	return true
}

// texture reports whether a texture can hold e.
func (b *mxBake) texture(e *mxExpr) bool { return e.op == mxConst || e.repeats(b.scale) }

// flat gives the one value of something that cannot vary over a surface.
func (b *mxBake) flat(owner *mxElem, what string, e *mxExpr, lo, hi float64) float32 {
	v := e.k
	if e.op != mxConst {
		v = b.settle(e).mean(b.scale)
		b.warn(MaterialXInput, owner, "Use one value for the whole material.", "the %s cannot vary over a surface; its average %.3g is used", what, v)
	}
	if v < lo || v > hi {
		b.warn(MaterialXInput, owner, "Use a value within the range.", "the %s %.4g is limited to the range from %g to %g", what, v, lo, hi)
	}
	return float32(min(hi, max(lo, v)))
}

// layout gives every part of the look a place: a factor, a channel of a
// texture or an output of the surface graph. It reports whether it had to
// simplify the look and must run again.
func (b *mxBake) layout(owner *mxElem, look *mxLook) (again bool, err error) {
	b.out = assets.DefaultMaterial()
	b.out.Name, b.out.DoubleSided = b.name, look.twoSided
	b.slots = [assets.NumTextureSlots][4]*mxExpr{}
	b.graph = gfx.SurfaceGraph{Outputs: map[string]int{}}
	b.nodes, b.limits = map[*mxExpr]int{}, map[*mxExpr][2]float64{}
	m, unit := &b.out, b.num(1)
	flat := func(what string, e *mxExpr, lo, hi float64) float32 { return b.flat(owner, what, e, lo, hi) }
	const colour, rough, occ, glow = assets.SlotBaseColor, assets.SlotMetallicRoughness, assets.SlotOcclusion, assets.SlotEmissive

	// What a texture must hold cannot depend on the renderer.
	for _, x := range []struct {
		what string
		e    **mxExpr
	}{{"opacity", &look.opacity}, {"occlusion", &look.occlusion}, {"coat roughness", &look.coatRoughness}, {"specular weight", &look.specularWeight},
		{"transmission", &look.transmission}, {"thickness", &look.thickness}, {"height", &look.height}} {
		if *x.e != nil && !b.texture(*x.e) {
			b.simpler(owner, x.what, x.e)
		}
	}
	for i := range look.normal {
		if !b.texture(look.normal[i]) {
			b.simpler(owner, "normal", &look.normal[i])
		}
	}

	type output struct {
		what, name string
		e          **mxExpr
	}
	var outputs []output

	// Colour and opacity.
	all := func(e [3]*mxExpr, f func(*mxExpr) bool) bool { return f(e[0]) && f(e[1]) && f(e[2]) }
	constant := func(e *mxExpr) bool { return e.op == mxConst }
	names := [3]string{"red", "green", "blue"}
	switch {
	case all(look.color, constant):
		for i, e := range look.color {
			m.BaseColor[i] = flat("colour", e, 0, 1)
		}
	case all(look.color, b.texture):
		for i, e := range look.color {
			b.slots[colour][i] = e
		}
	default:
		if !look.vertex {
			// The renderer replaces the colour by the graph's. Keep the
			// tint of the instance, which the vertex colour carries.
			look.vertex = true
			tinted := false
			for _, e := range look.color {
				e.walk(map[*mxExpr]bool{}, func(e *mxExpr) { tinted = tinted || e.op >= mxRed && e.op <= mxBlue })
			}
			for i, tint := range b.leaves(mxRed, mxGreen, mxBlue) {
				if !tinted {
					look.color[i] = b.mul(look.color[i], tint)
				}
			}
		}
		for i := range look.color {
			outputs = append(outputs, output{"colour", names[i], &look.color[i]})
		}
	}
	if err := b.opacity(owner, look, flat); err != nil {
		return false, err
	}

	// Roughness and metal.
	inGraph := map[string]bool{}
	for _, x := range []struct {
		what   string
		e      **mxExpr
		factor *float32
		ch     int
	}{{"roughness", &look.roughness, &m.Roughness, 1}, {"metallic", &look.metallic, &m.Metallic, 2}} {
		switch e := *x.e; {
		case constant(e):
			*x.factor = flat(x.what, e, 0, 1)
		case b.texture(e):
			b.slots[rough][x.ch] = e
		default:
			inGraph[x.what] = true
			outputs = append(outputs, output{x.what, x.what, x.e})
		}
	}

	// Emitted light.
	switch {
	case all(look.emission, constant):
		for i, e := range look.emission {
			m.Emissive[i] = flat("emission", e, 0, 65504)
		}
	case all(look.emission, b.texture):
		_, top, err := b.extent(look.emission[:]...)
		if err != nil {
			return false, err
		}
		top = min(65504, max(top, 1e-6))
		for i, e := range look.emission {
			m.Emissive[i] = float32(top)
			b.slots[glow][i] = b.div(e, b.num(top))
		}
	default:
		for i := range look.emission {
			outputs = append(outputs, output{"emission", "glow." + names[i], &look.emission[i]})
		}
	}

	if !constant(look.occlusion) {
		b.slots[occ][0] = look.occlusion
	} else if !look.occlusion.is(1) {
		b.warn(MaterialXInput, owner, "Darken the ambient light with an image.", "an occlusion without an image is left out")
	}
	look.normal = b.normals(look.normal)
	for i, e := range look.normal {
		b.slots[assets.SlotNormal][i] = b.add(b.mul(e, b.num(.5)), b.num(.5))
	}

	// Reflectance at normal incidence, by Fresnel's formula.
	if !look.specularWeight.is(1) || !look.ior.is(1.5) || !all(look.specular, func(e *mxExpr) bool { return e.is(1) }) {
		ior := float64(flat("index of refraction", look.ior, 1, 5))
		f0 := (ior - 1) / (ior + 1)
		m.Optics.UseDielectricF0 = true
		weight := 1.0
		if constant(look.specularWeight) {
			weight = float64(flat("specular weight", look.specularWeight, 0, 1))
		}
		for i, e := range look.specular {
			m.Optics.DielectricF0[i] = float32(mul(mul(f0*f0, weight), float64(flat("specular colour", e, 0, 1))))
		}
	}

	// The coat, with its own three channels.
	coat := !look.coat.is(0)
	if packed := !constant(look.specularWeight) || coat && b.texture(look.coat) && (!constant(look.coat) || !constant(look.coatRoughness)); packed {
		m.Optics.PackedCoat = true
		if !b.texture(look.coat) {
			b.simpler(owner, "coat", &look.coat)
		}
		for i, x := range []*mxExpr{look.coat, look.coatRoughness, look.specularWeight} {
			b.slots[occ][i+1] = x
		}
		m.Clearcoat, m.Optics.CoatRoughness = 1, 1
		if !coat {
			b.slots[occ][1], b.slots[occ][2] = unit, unit
			m.Clearcoat, m.Optics.CoatRoughness = 0, 0
		}
	} else if coat {
		m.Optics.CoatRoughness = flat("coat roughness", look.coatRoughness, 0, 1)
		if constant(look.coat) {
			m.Clearcoat = flat("coat", look.coat, 0, 1)
		} else {
			outputs = append(outputs, output{"coat", "clearcoat", &look.coat})
		}
	}

	// Layers that are a number or an output of the graph.
	layer := func(what, name string, e **mxExpr, dst *float32, lo, hi float64) {
		if constant(*e) {
			*dst = flat(what, *e, lo, hi)
			return
		}
		outputs = append(outputs, output{what, name, e})
	}
	if !look.sheen.is(0) {
		layer("sheen", "sheen", &look.sheen, &m.Sheen, 0, 1)
		m.Optics.SheenRoughness = flat("sheen roughness", look.sheenRoughness, 0, 1)
		for i, e := range look.sheenTint {
			m.Optics.SheenTint[i] = flat("sheen colour", e, 0, 1)
		}
	}
	if !look.anisotropy.is(0) {
		layer("anisotropy", "anisotropy", &look.anisotropy, &m.Anisotropy, -1, 1)
		m.Optics.AnisotropyRotation = flat("rotation of the anisotropy", look.rotation, -1e6, 1e6)
	}
	if !look.film.is(0) {
		layer("thin film", "film", &look.film, &m.Optics.Film, 0, 1)
		layer("film thickness", "film_thickness", &look.filmThickness, &m.Optics.FilmThickness, 0, 10000)
		m.Optics.FilmIOR = flat("film index of refraction", look.filmIOR, 1, 3)
		// A film that only the graph turns on still needs its material to
		// have one.
		if !constant(look.film) {
			m.Optics.Film = 1
		}
		if !constant(look.filmThickness) {
			m.Optics.FilmThickness = float32(min(10000, max(0, b.settle(look.filmThickness).mean(b.scale))))
		}
	}
	for i, e := range look.subsurface {
		m.Subsurface[i] = flat("subsurface radius", e, 0, 1e6)
	}

	if err := b.glass(owner, look, flat); err != nil {
		return false, err
	}
	if look.height != nil && !constant(look.height) {
		lo, hi, err := b.extent(look.height)
		if err != nil {
			return false, err
		}
		lo, hi = min(0, lo), max(0, hi)
		if m.Optics.PackedGlass {
			b.warn(MaterialXInput, owner, "Use one transmission and thickness for the whole material.", "the relief is left out, because the texture of the glass takes its place")
		} else if depth := hi - lo; depth > 1e-9 {
			b.slots[rough][0] = b.div(b.sub(look.height, b.num(lo)), b.num(depth))
			b.graph.Displacement = float32(min(1000, depth))
			b.graph.Midlevel = float32(-lo / depth)
			if depth > .25 {
				b.warn(MaterialXInput, owner, "Set displacement_scale in the .meta file if the relief is too deep.", "the relief is %.3g units of the mesh deep", depth)
			}
		}
	}

	// Channels that are still free can carry images for the graph.
	if len(outputs) == 0 {
		return false, nil
	}
	b.free = nil
	if outputs[0].name == "red" {
		b.free = append(b.free, mxChannel{colour, 0, "base_r", true}, mxChannel{colour, 1, "base_g", true}, mxChannel{colour, 2, "base_b", true})
	}
	if !m.Optics.PackedCoat {
		b.free = append(b.free, mxChannel{occ, 1, "mask_g", false}, mxChannel{occ, 2, "mask_b", false}, mxChannel{occ, 3, "mask_a", false})
	}
	if inGraph["roughness"] {
		b.free = append(b.free, mxChannel{rough, 1, "roughness_map", false})
	}
	if inGraph["metallic"] {
		b.free = append(b.free, mxChannel{rough, 2, "metallic_map", false})
	}
	if b.graph.Displacement == 0 && !m.Optics.PackedGlass {
		b.free = append(b.free, mxChannel{rough, 0, "height", false})
	}
	for _, o := range outputs {
		n, err := b.emit(*o.e, strings.HasPrefix(o.name, "glow") || o.name == names[0] || o.name == names[1] || o.name == names[2])
		if err != nil {
			return false, err
		}
		if n == 0 || len(b.graph.Nodes) > 128 {
			if o.what == "colour" || o.what == "emission" {
				f := &look.color
				if o.what == "emission" {
					f = &look.emission
				}
				for i := range f {
					b.simpler(owner, o.what, &f[i])
				}
				return true, nil
			}
			if b.texture(*o.e) {
				// No channel is left. One number stands for the image.
				*o.e = b.num(float64(flat(o.what, *o.e, -1e30, 1e30)))
			} else {
				b.simpler(owner, o.what, o.e)
			}
			return true, nil
		}
		b.graph.Outputs[o.name] = n
	}
	return false, nil
}

func (b *mxBake) simpler(owner *mxElem, what string, e **mxExpr) {
	b.warn(MaterialXNode, owner, "Bake it to an image, or use fewer nodes.", "the %s is simplified: positions, noise and vertex colours in it are left out", what)
	*e = b.settle(*e)
	if !b.texture(*e) {
		// A ramp over the UVs, say. One number stands for it.
		*e = b.num((*e).mean(b.scale))
	}
}

// opacity chooses how the surface lets see what is behind it.
func (b *mxBake) opacity(owner *mxElem, look *mxLook, flat func(string, *mxExpr, float64, float64) float32) error {
	m, e := &b.out, look.opacity
	m.AlphaCutoff = float32(look.cutoff)
	if look.alpha == "opaque" || e.is(1) {
		return nil
	}
	if e.op == mxConst {
		m.BaseColor[3] = flat("opacity", e, 0, 1)
	} else {
		b.slots[assets.SlotBaseColor][3] = e
	}
	switch look.alpha {
	case "mask":
		m.AlphaMode = assets.AlphaMask
		return nil
	case "blend":
		m.AlphaMode = assets.AlphaBlend
		return nil
	}
	// Leaves and fences are cut out. Blending them would lose their order
	// and their shadows.
	m.AlphaMode = assets.AlphaBlend
	if e.op != mxConst {
		w, h, _ := b.size(e)
		between := make([]int, h)
		if err := newMXProgram(e).texels(b.ctx, w, h, 1, b.scale, func(y int, values [][]float64) {
			for _, x := range values[0] {
				if x > .1 && x < .9 {
					between[y]++
				}
			}
		}); err != nil {
			return err
		}
		sum := 0
		for _, n := range between {
			sum += n
		}
		if sum < w*h/10 {
			m.AlphaMode = assets.AlphaMask
		}
	}
	return nil
}

func (b *mxBake) glass(owner *mxElem, look *mxLook, flat func(string, *mxExpr, float64, float64) float32) error {
	m := &b.out
	if look.transmission.is(0) {
		return nil
	}
	if m.AlphaMode == assets.AlphaMask {
		b.warn(MaterialXInput, owner, "Use an opacity without holes for glass.", "the transmission is left out, because the surface is cut out by its opacity")
		return nil
	}
	m.AlphaMode = assets.AlphaBlend
	m.GlassIOR = flat("index of refraction", look.ior, 1, 3)
	for i, e := range look.absorption {
		m.Absorption[i] = flat("absorption", e, 0, 1e6)
	}
	if look.transmission.op == mxConst && look.thickness.op == mxConst {
		m.Optics.Transmission, m.Thickness = flat("transmission", look.transmission, 0, 1), flat("thickness", look.thickness, 0, 1e6)
		return nil
	}
	m.Optics.PackedGlass, m.Optics.Transmission = true, 1
	b.slots[assets.SlotMetallicRoughness][0] = look.transmission
	_, top, err := b.extent(look.thickness)
	if err != nil {
		return err
	}
	m.Thickness = float32(min(1e6, max(0, top)))
	if top > 0 {
		b.slots[assets.SlotMetallicRoughness][3] = b.div(look.thickness, b.num(top))
	}
	return nil
}

// normals makes the direction one unit long. A flat one needs no map.
func (b *mxBake) normals(v []*mxExpr) []*mxExpr {
	if len(v) != 3 || v[0].is(0) && v[1].is(0) {
		return nil
	}
	length := b.sqrt(b.dot(v, v))
	return []*mxExpr{b.div(v[0], length), b.div(v[1], length), b.div(v[2], length)}
}

// size is that of a texture that keeps every texel of the images in e, as
// far as the limits allow. n by n points of it belong in each texel.
func (b *mxBake) size(exprs ...*mxExpr) (w, h, n int) {
	seen := map[*mxExpr]bool{}
	images := false
	for _, e := range exprs {
		e.walk(seen, func(e *mxExpr) {
			if e.op != mxImage {
				return
			}
			images = true
			times := [2]float64{1, 1}
			if !e.in[0].pixel && !e.in[1].pixel {
				for i, in := range e.in[:2] {
					p := newMXProgram(in)
					v := p.run([]float64{.3, .3 + 1/b.scale, .3}, []float64{.3, .3, .3 + 1/b.scale}, nil)[p.out[0]]
					n := [2]float64{float64(e.image.w), float64(e.image.h)}[i]
					for j := range times {
						times[j] = max(times[j], n*math.Round(math.Abs(v[j+1]-v[0])))
					}
				}
			}
			w, h = max(w, int(min(1e6, times[0]))), max(h, int(min(1e6, times[1])))
		})
	}
	n = 1
	if !images { // a pattern, with hard edges
		w, h, n = 1024, 1024, 4
	}
	limit := int(b.in.Limits.MaxTextureSize)
	if b.s.MaxTextureSize > 0 {
		limit = min(limit, int(b.s.MaxTextureSize))
	}
	for max(w, h) > limit {
		w, h, n = max(1, w/2), max(1, h/2), min(8, 2*n)
	}
	return w, h, n
}

// extent finds the lowest and the highest value over the surface.
func (b *mxBake) extent(exprs ...*mxExpr) (lo, hi float64, err error) {
	lo, hi = math.Inf(1), math.Inf(-1)
	var open []*mxExpr
	for _, e := range exprs {
		if e.op == mxConst {
			lo, hi = min(lo, e.k), max(hi, e.k)
		} else {
			open = append(open, e)
		}
	}
	if len(open) == 0 {
		return lo, hi, nil
	}
	w, h, _ := b.size(open...)
	lows, highs := make([]float64, h), make([]float64, h)
	err = newMXProgram(open...).texels(b.ctx, w, h, 1, b.scale, func(y int, values [][]float64) {
		lows[y], highs[y] = math.Inf(1), math.Inf(-1)
		for _, row := range values {
			lows[y], highs[y] = min(lows[y], slices.Min(row)), max(highs[y], slices.Max(row))
		}
	})
	return min(lo, slices.Min(lows)), max(hi, slices.Max(highs)), err
}

func (b *mxBake) pixel(op string, value float64, in ...int) int {
	b.graph.Nodes = append(b.graph.Nodes, gfx.PixelNode{Op: op, Value: float32(value), Inputs: in})
	return len(b.graph.Nodes)
}

// emit adds e to the surface graph and returns its node, or 0 if the graph
// cannot have it. Parts that only read images go to a texture.
func (b *mxBake) emit(e *mxExpr, color bool) (int, error) {
	if n := b.nodes[e]; n != 0 {
		return n, nil
	}
	n := 0
	switch {
	case e.op == mxConst:
		n = b.pixel("parameter", e.k)
	case (e.op == mxU || e.op == mxV) && b.set != 0:
		return 0, nil
	case e.op == mxU || e.op == mxV:
		n = b.pixel([]string{"u", "v"}[e.op-mxU], 0)
		if b.scale != 1 {
			n = b.pixel("divide", 0, n, b.pixel("parameter", b.scale))
		}
		if e.op == mxV {
			n = b.pixel("invert", 0, n)
		}
	case e.images && b.texture(e):
		lo, hi := e.bounds(b.limits)
		if lo < 0 || hi > 1 {
			var err error
			if lo, hi, err = b.extent(e); err != nil {
				return 0, err
			}
			if lo >= 0 && hi <= 1 {
				lo, hi = 0, 1
			}
		} else {
			lo, hi = 0, 1
		}
		if len(b.free) == 0 {
			return 0, nil
		}
		at := b.free[0]
		b.free = b.free[1:]
		stored := e
		if hi > lo && (lo != 0 || hi != 1) {
			stored = b.div(b.sub(e, b.num(lo)), b.num(hi-lo))
		}
		root := color && !at.color
		if root { // dark colours need finer steps than a linear byte has
			stored = b.sqrt(stored)
		}
		b.slots[at.slot][at.ch] = stored
		n = b.pixel(at.leaf, 0)
		if root {
			n = b.pixel("square", 0, n)
		}
		if lo != 0 || hi != 1 {
			n = b.pixel("mix", 0, b.pixel("parameter", lo), b.pixel("parameter", hi), n)
		}
	default:
		name, ok := mxPixel[e.op]
		if !ok {
			return 0, nil
		}
		var in []int
		for _, a := range e.in[:e.op.arity()] {
			k, err := b.emit(a, color)
			if k == 0 || err != nil {
				return 0, err
			}
			in = append(in, k)
		}
		n = b.pixel(name, 0, in...)
	}
	b.nodes[e] = n
	return n, nil
}

func (b *mxBake) textureName(slot assets.TextureSlot) string { return b.name + "/" + slot.String() }

// finish bakes the textures.
func (b *mxBake) finish(owner *mxElem) (*assets.Material, error) {
	m := &b.out
	for slot, channels := range b.slots {
		slot := assets.TextureSlot(slot)
		var exprs []*mxExpr
		var at []int
		for i, e := range channels {
			if e != nil {
				exprs, at = append(exprs, e), append(at, i)
			}
		}
		if len(exprs) == 0 {
			continue
		}
		s := TextureSettings{Compression: b.s.Compression, MaxSize: b.s.MaxTextureSize, Target: b.in.Target, NormalMap: slot == assets.SlotNormal, ColorSpace: "linear"}
		srgb := slot == assets.SlotBaseColor || slot == assets.SlotEmissive
		if srgb {
			s.ColorSpace = "srgb"
		}
		w, h, n := b.size(exprs...)
		rgba := bytes.Repeat([]byte{255}, 4*w*h)
		err := newMXProgram(exprs...).texels(b.ctx, w, h, n, b.scale, func(y int, values [][]float64) {
			for i, row := range values {
				for x, v := range row {
					v = min(1, max(0, v))
					dst := &rgba[4*(y*w+x)+at[i]]
					if srgb && at[i] < 3 {
						*dst = toSRGB(int(v*65535 + .5))
					} else {
						*dst = byte(v*255 + .5)
					}
				}
			}
		})
		if err != nil {
			return nil, err
		}
		key := b.textureName(slot)
		t, warnings, err := BakeTexture(key, rgba, w, h, s, b.in.Limits)
		if err != nil {
			return nil, err
		}
		for _, text := range warnings {
			b.warn(MaterialXFile, owner, "Use images whose size is a multiple of four.", "%s: %s", slot, text)
		}
		ref := assets.TextureRef{Texture: b.in.Emit(key, t), TexCoord: uint8(b.set)}
		ref.Sampler.WrapU, ref.Sampler.WrapV = b.wrapU, b.wrapV
		if b.nearest {
			ref.Sampler.Mag, ref.Sampler.Min = assets.FilterNearest, assets.FilterNearest
		}
		m.Textures[slot] = ref
	}
	if b.scale != 1 {
		b.graph.UVScale = float32(b.scale)
	}
	if len(b.graph.Outputs) == 0 {
		b.graph.Outputs, b.graph.Nodes = nil, nil
	}
	if b.graph.Displacement > 0 || b.graph.UVScale > 0 || len(b.graph.Outputs) > 0 {
		g := b.graph
		m.Surface = &g
	}
	m.Features = m.DerivedFeatures()
	return m, m.Validate()
}
