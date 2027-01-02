package bake

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// mtlx is an imported document.
type mtlx struct {
	in        *ImportContext
	materials []*assets.Material
	textures  map[assets.GUID]*assets.Texture
}

func importMTLX(t *testing.T, body, settings string, files map[string][]byte) (*mtlx, error) {
	t.Helper()
	if !strings.Contains(body, "<materialx") {
		body = `<?xml version="1.0"?><materialx version="1.39" colorspace="lin_rec709">` + body + `</materialx>`
	}
	if settings == "" {
		settings = `{"compression": "none"}`
	}
	in := NewImportContext("mat/wall.mtlx", assets.MustParseGUID("4c949a24-9da1-5350-8bc0-ad4fcf84e211"), []byte(body), []byte(settings), assets.Limits{}, func(p string) ([]byte, error) {
		if b, ok := files[p]; ok {
			return b, nil
		}
		return nil, &fs.PathError{Op: "open", Path: p, Err: fs.ErrNotExist}
	})
	if err := (MaterialXImporter{}).Import(context.Background(), in); err != nil {
		return nil, err
	}
	CheckListing(t, MaterialXImporter{}, in)
	out := &mtlx{in: in, textures: map[assets.GUID]*assets.Texture{}}
	for _, o := range in.Outputs() {
		switch o.Kind {
		case assets.KindMaterial:
			_, m, err := assets.DecodeMaterial(o.Data, in.Limits)
			if err != nil {
				t.Fatal(err)
			}
			out.materials = append(out.materials, m)
		case assets.KindTexture:
			_, x, err := assets.DecodeTexture(o.Data, in.Limits)
			if err != nil {
				t.Fatal(err)
			}
			out.textures[o.GUID] = x
		}
	}
	return out, nil
}

func mustMTLX(t *testing.T, body string, files map[string][]byte) *mtlx {
	t.Helper()
	m, err := importMTLX(t, body, "", files)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// at reads a texel of the first material, by texture and by position.
func (m *mtlx) at(t *testing.T, slot assets.TextureSlot, x, y int) [4]byte {
	t.Helper()
	tex := m.textures[m.materials[0].Textures[slot].Texture]
	if tex == nil {
		t.Fatalf("no %s texture; warnings: %q", slot, m.in.Warnings())
	}
	return [4]byte(tex.Mips[0][4*(y*int(tex.Width)+x):])
}

func (m *mtlx) warns(text string) bool {
	return slices.ContainsFunc(m.in.Warnings(), func(s string) bool { return strings.Contains(s, text) })
}

func picture(t *testing.T, w, h int, at func(x, y int) color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, at(x, y))
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func mxPattern(x, y int) color.NRGBA {
	return color.NRGBA{uint8(17 * x), uint8(17 * y), uint8(8 * (x + y)), 255}
}

func near(a, b, tolerance float64) bool { return math.Abs(a-b) <= tolerance }

const mxSurface = `
<surfacematerial name="Wall" type="material">
  <input name="surfaceshader" type="surfaceshader" nodename="S"/>
</surfacematerial>`

// Images that need no work arrive texel by texel, each in its channel.
func TestMaterialXImages(t *testing.T) {
	files := map[string][]byte{
		"mat/tex/color.png": picture(t, 16, 16, mxPattern),
		"mat/tex/rough.png": picture(t, 16, 16, func(x, y int) color.NRGBA { v := uint8(10*x + y); return color.NRGBA{v, v, v, 255} }),
		"mat/tex/high.png":  picture(t, 16, 16, func(x, y int) color.NRGBA { v := uint8(255 * (x / 8)); return color.NRGBA{v, v, v, 255} }),
		"mat/tex/dir.png":   picture(t, 16, 16, func(x, y int) color.NRGBA { return color.NRGBA{218, 128, 218, 255} }),
	}
	m := mustMTLX(t, `<materialx version="1.39" fileprefix="tex/">
<tiledimage name="C" type="color3"><input name="file" type="filename" value="color.png" colorspace="srgb_texture"/></tiledimage>
<tiledimage name="R" type="float"><input name="file" type="filename" value="rough.png"/></tiledimage>
<tiledimage name="H" type="float"><input name="file" type="filename" value="high.png"/></tiledimage>
<image name="D" type="vector3"><input name="file" type="filename" value="dir.png"/></image>
<normalmap name="N" type="vector3"><input name="in" type="vector3" nodename="D"/></normalmap>
<displacement name="U" type="displacementshader"><input name="displacement" type="float" nodename="H"/><input name="scale" type="float" value="0.1"/></displacement>
<open_pbr_surface name="S" type="surfaceshader">
  <input name="base_color" type="color3" nodename="C"/>
  <input name="base_metalness" type="float" value="0.5"/>
  <input name="specular_roughness" type="float" nodename="R"/>
  <input name="geometry_normal" type="vector3" nodename="N"/>
</open_pbr_surface>
<surfacematerial name="Wall" type="material">
  <input name="surfaceshader" type="surfaceshader" nodename="S"/>
  <input name="displacementshader" type="displacementshader" nodename="U"/>
</surfacematerial></materialx>`, files)
	mat := m.materials[0]
	if w := m.in.Warnings(); len(w) != 0 {
		t.Errorf("warnings: %q", w)
	}
	if mat.Name != "Wall" || mat.BaseColor != [4]float32{1, 1, 1, 1} || mat.Metallic != .5 || mat.Roughness != 1 {
		t.Errorf("%+v", mat)
	}
	for _, p := range [][2]int{{0, 0}, {15, 0}, {3, 12}, {9, 9}} {
		x, y := p[0], p[1]
		c := mxPattern(x, y)
		if got := m.at(t, assets.SlotBaseColor, x, y); got != [4]byte{c.R, c.G, c.B, 255} {
			t.Errorf("colour at %v is %v, want %v", p, got, c)
		}
		if got := m.at(t, assets.SlotMetallicRoughness, x, y); got != [4]byte{byte(255 * (x / 8)), byte(10*x + y), 255, 255} {
			t.Errorf("height, roughness and metal at %v are %v", p, got)
		}
	}
	if n := m.at(t, assets.SlotNormal, 4, 4); n[0] < 216 || n[0] > 220 || n[1] != 128 {
		t.Errorf("normal %v", n)
	}
	if s := mat.Surface; s == nil || !near(float64(s.Displacement), .1, 1e-6) || s.Midlevel != 0 || len(s.Nodes) != 0 {
		t.Errorf("surface %+v", s)
	}
	if deps := m.in.Deps(); len(deps) != 4 {
		t.Errorf("dependencies %q", deps)
	}
	// Without a relief in the settings.
	flat, err := importMTLX(t, string(m.in.Source), `{"compression": "none", "displacement_scale": 0}`, files)
	if err != nil || flat.materials[0].Surface != nil {
		t.Errorf("displacement_scale 0: %v", err)
	}
}

// Constants are worked out down to a factor.
func TestMaterialXNodes(t *testing.T) {
	in := func(name, typ, value string) string {
		return fmt.Sprintf(`<input name="%s" type="%s" value="%s"/>`, name, typ, value)
	}
	f := func(name string, v float64) string { return in(name, "float", fmt.Sprint(v)) }
	for _, c := range []struct {
		node, inputs string
		want         float64
	}{
		{"add", f("in1", .25) + f("in2", .5), .75},
		{"subtract", f("in1", .75) + f("in2", .5), .25},
		{"multiply", f("in1", .5) + f("in2", .5), .25},
		{"divide", f("in1", .25) + f("in2", .5), .5},
		{"divide", f("in1", .25) + f("in2", 0), 0},
		{"modulo", f("in1", -.25) + f("in2", 1), .75},
		{"power", f("in1", .5) + f("in2", 2), .25},
		{"safepower", f("in1", .5) + f("in2", 3), .125},
		{"sqrt", f("in", .25), .5},
		{"absval", f("in", -.5), .5},
		{"sign", f("in", 7), 1},
		{"floor", f("in", 1.7), 1},
		{"ceil", f("in", .2), 1},
		{"round", f("in", .6), 1},
		{"sin", f("in", math.Pi/6), .5},
		{"cos", f("in", math.Pi/3), .5},
		{"atan2", f("iny", .5) + f("inx", .5), math.Pi / 4},
		{"exp", f("in", -1), 1 / math.E},
		{"ln", f("in", 2), math.Ln2},
		{"invert", f("in", .2), .8},
		{"min", f("in1", .2) + f("in2", .4), .2},
		{"max", f("in1", .2) + f("in2", .4), .4},
		{"clamp", f("in", 3) + f("high", .5), .5},
		{"remap", f("in", 3) + f("inlow", 2) + f("inhigh", 4) + f("outhigh", .5), .25},
		{"range", f("in", .25) + f("gamma", 2), .5},
		{"smoothstep", f("in", .25), .15625},
		{"contrast", f("in", .6) + f("amount", 2), .7},
		{"mix", f("fg", 1) + f("bg", 0) + f("mix", .3), .3},
		{"screen", f("fg", .5) + f("bg", .5), .75},
		{"overlay", f("fg", .25) + f("bg", .5), .25},
		{"burn", f("fg", .75) + f("bg", .5), 1. / 3},
		{"burn", f("fg", .01) + f("bg", .5), 0},
		{"burn", f("fg", 0) + f("bg", .5), 0},
		{"burn", f("fg", 0) + f("bg", 1), 1},
		{"difference", f("fg", .25) + f("bg", .5), .25},
		{"ifgreater", f("value1", 1) + f("value2", 1) + f("in1", .1) + f("in2", .9), .9},
		{"ifgreatereq", f("value1", 1) + f("value2", 1) + f("in1", .1) + f("in2", .9), .1},
		{"ifequal", f("value1", 1) + f("value2", 1) + f("in1", .1) + f("in2", .9), .1},
		{"switch", f("in1", .1) + f("in2", .2) + f("in3", .3) + f("which", 1), .2},
		{"extract", in("in", "color3", ".1, .2, .3") + in("index", "integer", "2"), .3},
		{"swizzle", in("in", "color3", ".1, .2, .3") + in("channels", "string", "g"), .2},
		{"dotproduct", in("in1", "vector3", "1, 2, 3") + in("in2", "vector3", ".1, .1, .1"), .6},
		{"magnitude", in("in", "vector2", ".3, .4"), .5},
		{"trianglewave", f("in", .25), .5},
	} {
		m := mustMTLX(t, fmt.Sprintf(`<%s name="X" type="float">%s</%[1]s>
<standard_surface name="S" type="surfaceshader"><input name="metalness" type="float" nodename="X"/></standard_surface>`+mxSurface, c.node, c.inputs), nil)
		if got := float64(m.materials[0].Metallic); !near(got, c.want, 1e-5) || len(m.in.Warnings()) > 0 {
			t.Errorf("%s of %s gives %v, want %v; warnings %q", c.node, c.inputs, got, c.want, m.in.Warnings())
		}
	}
	for _, c := range []struct {
		node, inputs string
		want         [3]float64
	}{
		{"saturate", in("in", "color3", "1, 0, 0") + f("amount", 0) + in("lumacoeffs", "color3", ".2, .7, .1"), [3]float64{.2, .2, .2}},
		{"luminance", in("in", "color3", "0, 1, 0") + in("lumacoeffs", "color3", ".2, .7, .1"), [3]float64{.7, .7, .7}},
		{"combine3", f("in1", .1) + f("in2", .2) + f("in3", .3), [3]float64{.1, .2, .3}},
		{"hsvadjust", in("in", "color3", ".8, .4, .4") + in("amount", "vector3", "0, .5, .5"), [3]float64{.4, .3, .3}},
		{"colorcorrect", in("in", "color3", ".1, .2, .3") + f("gain", 2) + f("exposure", -1) + f("lift", .5), [3]float64{.55, .6, .65}},
		{"convert", f("in", .4), [3]float64{.4, .4, .4}},
	} {
		m := mustMTLX(t, fmt.Sprintf(`<%s name="X" type="color3">%s</%[1]s>
<gltf_pbr name="S" type="surfaceshader"><input name="base_color" type="color3" nodename="X"/></gltf_pbr>`+mxSurface, c.node, c.inputs), nil)
		for i, want := range c.want {
			if got := float64(m.materials[0].BaseColor[i]); !near(got, want, 1e-5) {
				t.Errorf("%s of %s gives %v, want %v", c.node, c.inputs, m.materials[0].BaseColor, c.want)
				break
			}
		}
	}
}

func TestMaterialXColorSpaces(t *testing.T) {
	for space, want := range map[string][3]float64{
		"lin_rec709":     {.5, .25, 0},
		"srgb_texture":   {.21404, .05088, 0},
		"gamma22":        {.21764, .04737, 0},
		"acescg":         {.69708, .22007, 0},
		"srgb_displayp3": {.25074, .04402, 0},
	} {
		m := mustMTLX(t, `<materialx colorspace="`+space+`"><gltf_pbr name="S" type="surfaceshader"><input name="base_color" type="color3" value="0.5, 0.25, 0"/></gltf_pbr></materialx>`, nil)
		for i, w := range want {
			if got := float64(m.materials[0].BaseColor[i]); !near(got, w, 2e-4) {
				t.Errorf("%s: %v, want %v", space, m.materials[0].BaseColor, want)
				break
			}
		}
	}
}

// Maths between images ends up in the texture, not in the shader.
func TestMaterialXBakes(t *testing.T) {
	files := map[string][]byte{
		"mat/a.png": picture(t, 8, 8, func(x, y int) color.NRGBA { return color.NRGBA{uint8(30 * x), 0, 0, 255} }),
		"mat/b.png": picture(t, 8, 8, func(x, y int) color.NRGBA { return color.NRGBA{0, uint8(30 * y), 0, 255} }),
	}
	m := mustMTLX(t, `
<image name="A" type="color3"><input name="file" type="filename" value="a.png"/></image>
<image name="B" type="color3"><input name="file" type="filename" value="b.png"/></image>
<add name="Sum" type="color3"><input name="in1" type="color3" nodename="A"/><input name="in2" type="color3" nodename="B"/></add>
<extract name="R" type="float"><input name="in" type="color3" nodename="A"/></extract>
<invert name="I" type="float"><input name="in" type="float" nodename="R"/></invert>
<gltf_pbr name="S" type="surfaceshader">
  <input name="base_color" type="color3" nodename="Sum"/>
  <input name="roughness" type="float" nodename="I"/>
  <input name="metallic" type="float" value="0"/>
  <input name="emissive" type="color3" nodename="Sum"/>
  <input name="emissive_strength" type="float" value="10"/>
</gltf_pbr>`+mxSurface, files)
	mat := m.materials[0]
	if mat.Surface != nil || len(m.in.Warnings()) != 0 {
		t.Fatalf("surface %+v, warnings %q", mat.Surface, m.in.Warnings())
	}
	c := m.at(t, assets.SlotBaseColor, 5, 2)
	if r, g := float64(toLinear(c[0]))/65535, float64(toLinear(c[1]))/65535; !near(r, 150./255, .01) || !near(g, 60./255, .01) || c[2] != 0 {
		t.Errorf("the sum is %v", c)
	}
	if c := m.at(t, assets.SlotMetallicRoughness, 5, 2); c[1] != 105 {
		t.Errorf("the inverted red is %v", c)
	}
	// The strongest light gets the whole range.
	if e := mat.Emissive[0]; !near(float64(e), 10*210./255, 1e-3) || m.at(t, assets.SlotEmissive, 7, 0)[0] != 255 {
		t.Errorf("emission %v, texel %v", mat.Emissive, m.at(t, assets.SlotEmissive, 7, 0))
	}
}

// Images of several tilings share the largest repeat that fits all.
func TestMaterialXTiling(t *testing.T) {
	files := map[string][]byte{"mat/a.png": picture(t, 8, 8, func(x, y int) color.NRGBA { return color.NRGBA{uint8(30 * x), uint8(30 * y), 0, 255} })}
	doc := func(first, second string) string {
		return `
<tiledimage name="A" type="vector3"><input name="file" type="filename" value="a.png"/><input name="uvtiling" type="vector2" value="` + first + `"/></tiledimage>
<tiledimage name="B" type="vector3"><input name="file" type="filename" value="a.png"/><input name="uvtiling" type="vector2" value="` + second + `"/></tiledimage>
<extract name="AX" type="float"><input name="in" type="vector3" nodename="A"/></extract>
<extract name="BY" type="float"><input name="in" type="vector3" nodename="B"/><input name="index" type="integer" value="1"/></extract>
<gltf_pbr name="S" type="surfaceshader"><input name="roughness" type="float" nodename="AX"/><input name="metallic" type="float" nodename="BY"/></gltf_pbr>` + mxSurface
	}
	m := mustMTLX(t, doc("3, 3", "6, 6"), files)
	if s := m.materials[0].Surface; s == nil || s.UVScale != 3 {
		t.Fatalf("surface %+v", s)
	}
	tex := m.textures[m.materials[0].Textures[assets.SlotMetallicRoughness].Texture]
	if tex.Width != 16 || tex.Height != 16 {
		t.Fatalf("%dx%d", tex.Width, tex.Height)
	}
	// The second image fits twice in one repeat, and the document's V goes up.
	if a, b := m.at(t, assets.SlotMetallicRoughness, 4, 3), m.at(t, assets.SlotMetallicRoughness, 4, 11); a[2] != 90 || b[2] != 90 {
		t.Errorf("metal %v and %v", a, b)
	}
	if c := m.at(t, assets.SlotMetallicRoughness, 13, 0); c[1] != 187 {
		t.Errorf("roughness %v", c)
	}
	m = mustMTLX(t, doc("1, 1", "1.37, 1.37"), files)
	if !m.warns("does not repeat") {
		t.Errorf("warnings %q", m.in.Warnings())
	}

	// A quarter turn: what was at the right is now on top or below.
	turned := func(degrees string) [4]byte {
		m := mustMTLX(t, `<texcoord name="T" type="vector2"/>
<place2d name="P" type="vector2"><input name="texcoord" type="vector2" nodename="T"/><input name="pivot" type="vector2" value="0.5, 0.5"/><input name="rotate" type="float" value="`+degrees+`"/></place2d>
<image name="A" type="float"><input name="file" type="filename" value="a.png"/><input name="texcoord" type="vector2" nodename="P"/></image>
<gltf_pbr name="S" type="surfaceshader"><input name="roughness" type="float" nodename="A"/></gltf_pbr>`+mxSurface, files)
		if len(m.in.Warnings()) != 0 {
			t.Errorf("warnings %q", m.in.Warnings())
		}
		return m.at(t, assets.SlotMetallicRoughness, 3, 0)
	}
	// By place2d's formula, u' = .5 + (v - .5) for 90 degrees: the largest
	// value lies at the top, where v is 1.
	if a, b := turned("90"), turned("-90"); a[1] != 210 || b[1] != 0 {
		t.Errorf("turned: %v and %v", a, b)
	}
}

// walkGraph runs a surface graph as the shader does.
func walkGraph(g *gfx.SurfaceGraph, leaves map[string]float64) map[string]float64 {
	v := make([]float64, len(g.Nodes)+1)
	ops := map[string]mxOp{}
	for op, name := range mxPixel {
		ops[name] = op
	}
	for i, n := range g.Nodes {
		var in [3]float64
		for k, j := range n.Inputs {
			in[k] = v[j]
		}
		switch n.Op {
		case "parameter":
			v[i+1] = float64(n.Value)
		case "square":
			v[i+1] = in[0] * in[0]
		case "invert":
			v[i+1] = 1 - in[0]
		default:
			if len(n.Inputs) == 0 {
				v[i+1] = leaves[n.Op]
			} else {
				v[i+1] = mxEval(ops[n.Op], in[0], in[1], in[2])
			}
		}
	}
	out := map[string]float64{}
	for name, n := range g.Outputs {
		out[name] = v[n]
	}
	return out
}

// What depends on the place in the world is left to the shader, which reads
// the images from free channels.
func TestMaterialXSurfaceGraph(t *testing.T) {
	files := map[string][]byte{
		"mat/a.png": picture(t, 8, 8, func(x, y int) color.NRGBA { return color.NRGBA{200, 100, 50, 255} }),
		"mat/b.png": picture(t, 8, 8, func(x, y int) color.NRGBA { return color.NRGBA{20, 40, 60, 255} }),
	}
	m := mustMTLX(t, `
<image name="A" type="color3"><input name="file" type="filename" value="a.png" colorspace="srgb_texture"/></image>
<image name="B" type="color3"><input name="file" type="filename" value="b.png" colorspace="srgb_texture"/></image>
<normal name="N" type="vector3"><input name="space" type="string" value="world"/></normal>
<extract name="Up" type="float"><input name="in" type="vector3" nodename="N"/><input name="index" type="integer" value="1"/></extract>
<smoothstep name="Snow" type="float"><input name="in" type="float" nodename="Up"/><input name="low" type="float" value="0.5"/></smoothstep>
<mix name="M" type="color3"><input name="fg" type="color3" nodename="B"/><input name="bg" type="color3" nodename="A"/><input name="mix" type="float" nodename="Snow"/></mix>
<mix name="R" type="float"><input name="fg" type="float" value="0.9"/><input name="bg" type="float" value="0.3"/><input name="mix" type="float" nodename="Snow"/></mix>
<gltf_pbr name="S" type="surfaceshader"><input name="base_color" type="color3" nodename="M"/><input name="roughness" type="float" nodename="R"/></gltf_pbr>`+mxSurface, files)
	if len(m.in.Warnings()) != 0 {
		t.Errorf("warnings %q", m.in.Warnings())
	}
	s := m.materials[0].Surface
	if s == nil {
		t.Fatal("no surface graph")
	}
	base, occ, rough := m.at(t, assets.SlotBaseColor, 1, 1), m.at(t, assets.SlotOcclusion, 1, 1), [4]byte{}
	if !m.materials[0].Textures[assets.SlotMetallicRoughness].Texture.IsZero() {
		rough = m.at(t, assets.SlotMetallicRoughness, 1, 1)
	}
	lin := func(b byte) float64 { return float64(toLinear(b)) / 65535 }
	for _, c := range []struct {
		up   float64
		want [3]float64
		r    float64
	}{{0, [3]float64{lin(200), lin(100), lin(50)}, .3}, {1, [3]float64{lin(20), lin(40), lin(60)}, .9}} {
		got := walkGraph(s, map[string]float64{"surface_y": c.up, "vertex_r": 1, "vertex_g": 1, "vertex_b": 1,
			"base_r": lin(base[0]), "base_g": lin(base[1]), "base_b": lin(base[2]),
			"mask_g": float64(occ[1]) / 255, "mask_b": float64(occ[2]) / 255, "mask_a": float64(occ[3]) / 255,
			"height": float64(rough[0]) / 255, "roughness_map": float64(rough[1]) / 255, "metallic_map": float64(rough[2]) / 255})
		for i, name := range []string{"red", "green", "blue"} {
			if !near(got[name], c.want[i], .005) {
				t.Errorf("facing up %v, %s is %v, want %v", c.up, name, got[name], c.want[i])
			}
		}
		if !near(got["roughness"], c.r, 1e-6) {
			t.Errorf("facing up %v, the roughness is %v, want %v", c.up, got["roughness"], c.r)
		}
	}
	if d := m.materials[0].MaterialDesc(nil).Surface; d == nil || d.Validate() != nil {
		t.Error("the renderer refuses the graph")
	}
}

// A graph that wants more than the shader has room for gets simpler and
// says so.
func TestMaterialXSimplifies(t *testing.T) {
	files, body, sum := map[string][]byte{}, "", ""
	for i := range 8 {
		files[fmt.Sprintf("mat/%d.png", i)] = picture(t, 4, 4, func(x, y int) color.NRGBA { return color.NRGBA{uint8(20 * i), uint8(60 * x), 90, 255} })
		body += fmt.Sprintf(`<image name="I%d" type="color3"><input name="file" type="filename" value="%[1]d.png"/></image>
<noise3d name="N%[1]d" type="float"><input name="amplitude" type="float" value="%[1]d"/></noise3d>
<multiply name="M%[1]d" type="color3"><input name="in1" type="color3" nodename="I%[1]d"/><input name="in2" type="float" nodename="N%[1]d"/></multiply>`, i)
		prev := sum
		sum = fmt.Sprintf("A%d", i)
		if prev == "" {
			prev = "M0"
		}
		body += fmt.Sprintf(`<add name="%s" type="color3"><input name="in1" type="color3" nodename="%s"/><input name="in2" type="color3" nodename="M%d"/></add>`, sum, prev, i)
	}
	m := mustMTLX(t, body+`<gltf_pbr name="S" type="surfaceshader"><input name="base_color" type="color3" nodename="`+sum+`"/></gltf_pbr>`+mxSurface, files)
	if !m.warns("the colour is simplified") || !m.warns("engine's own pattern") {
		t.Errorf("warnings %q", m.in.Warnings())
	}
	if m.materials[0].Surface != nil {
		t.Errorf("surface %+v", m.materials[0].Surface)
	}
}

func TestMaterialXGraphsAndIncludes(t *testing.T) {
	files := map[string][]byte{
		"mat/lib/nodes.mtlx": []byte(`<materialx fileprefix="maps/">
<nodedef name="ND_twice" node="twice" type="float"><input name="x" type="float" value="0.1"/><output name="out" type="float"/></nodedef>
<nodegraph name="NG_twice" nodedef="ND_twice">
  <add name="a" type="float"><input name="in1" type="float" interfacename="x"/><input name="in2" type="float" interfacename="x"/></add>
  <output name="out" type="float" nodename="a"/>
</nodegraph>
<image name="Shared" type="float"><input name="file" type="filename" value="g.png"/></image>
</materialx>`),
		"mat/lib/maps/g.png": picture(t, 4, 4, func(x, y int) color.NRGBA { return color.NRGBA{77, 0, 0, 255} }),
	}
	m := mustMTLX(t, `<materialx xmlns:xi="http://www.w3.org/2001/XInclude">
<xi:include href="lib/nodes.mtlx"/><xi:include href="stdlib/stdlib_defs.mtlx"/>
<twice name="T1" type="float"><input name="x" type="float" value="0.2"/></twice>
<twice name="T2" type="float"/>
<nodegraph name="G">
  <input name="gain" type="float" nodename="T1"/>
  <multiply name="m" type="float"><input name="in1" type="float" interfacename="gain"/><input name="in2" type="float" value="0.5"/></multiply>
  <output name="half" type="float" nodename="m"/>
  <output name="all" type="float" interfacename="gain"/>
</nodegraph>
<standard_surface name="S" type="surfaceshader">
  <input name="metalness" type="float" nodegraph="G" output="half"/>
  <input name="coat" type="float" nodename="T2"/>
  <input name="specular_roughness" type="float" nodename="Shared"/>
  <input name="sheen" type="float" nodegraph="G" output="all"/>
</standard_surface>`+mxSurface+`
<gltf_pbr name="S2" type="surfaceshader"><input name="metallic" type="float" value="0.25"/></gltf_pbr>
<surfacematerial name="Other" type="material"><input name="surfaceshader" type="surfaceshader" nodename="S2"/></surfacematerial>
</materialx>`, files)
	if len(m.materials) != 2 {
		t.Fatalf("%d materials", len(m.materials))
	}
	a := m.materials[0]
	if !near(float64(a.Metallic), .2, 1e-6) || !near(float64(a.Clearcoat), .2, 1e-6) || !near(float64(a.Sheen), .4, 1e-6) {
		t.Errorf("metal %v, coat %v, sheen %v", a.Metallic, a.Clearcoat, a.Sheen)
	}
	if c := m.at(t, assets.SlotMetallicRoughness, 0, 0); c[1] != 77 {
		t.Errorf("the included image gives %v", c)
	}
	if !m.warns("stdlib_defs.mtlx was not found") {
		t.Errorf("warnings %q", m.in.Warnings())
	}
	var ids []assets.GUID
	for _, o := range m.in.Outputs() {
		if o.Kind == assets.KindMaterial {
			ids = append(ids, o.GUID)
		}
	}
	if m.materials[1].Metallic != .25 || ids[0] != m.in.GUID || ids[1] != m.in.GUIDOf(assets.KindMaterial, "Other") {
		t.Errorf("GUIDs %v", ids)
	}
	other, err := importMTLX(t, string(m.in.Source), `{"material": "Other"}`, files)
	if err != nil || other.materials[0].Name != "Other" {
		t.Errorf("chosen material: %v", err)
	}
}

func TestMaterialXLayers(t *testing.T) {
	files := map[string][]byte{"mat/a.png": picture(t, 8, 8, func(x, y int) color.NRGBA { return color.NRGBA{uint8(255 * (x / 4)), 90, 30, 255} })}
	in := func(name, typ, value string) string {
		return fmt.Sprintf(`<input name="%s" type="%s" value="%s"/>`, name, typ, value)
	}
	img := `<image name="A" type="float"><input name="file" type="filename" value="a.png"/></image>`
	surface := func(tag, inputs string) *mtlx {
		return mustMTLX(t, img+"<"+tag+` name="S" type="surfaceshader">`+inputs+"</"+tag+">"+mxSurface, files)
	}
	// Defaults.
	if m := surface("standard_surface", "").materials[0]; m.BaseColor != [4]float32{.8, .8, .8, 1} || m.Roughness != .2 || m.Metallic != 0 || m.Optics != (gfx.MaterialOptics{}) || m.AlphaMode != assets.AlphaOpaque {
		t.Errorf("standard_surface: %+v", m)
	}
	if m := surface("open_pbr_surface", "").materials[0]; m.BaseColor != [4]float32{.8, .8, .8, 1} || m.Roughness != .3 {
		t.Errorf("open_pbr_surface: %+v", m)
	}
	if m := surface("gltf_pbr", "").materials[0]; m.BaseColor != [4]float32{1, 1, 1, 1} || m.Roughness != 1 || m.Metallic != 1 {
		t.Errorf("gltf_pbr: %+v", m)
	}
	// Glass. White becomes the colour after one depth.
	g := surface("standard_surface", in("transmission", "float", "1")+in("transmission_color", "color3", "0.5, 1, 1")+in("transmission_depth", "float", "0.1")+in("specular_IOR", "float", "1.33"))
	if m := g.materials[0]; m.AlphaMode != assets.AlphaBlend || !near(float64(m.GlassIOR), 1.33, 1e-6) || !near(float64(m.Absorption[0]), 6.9315, 1e-3) || m.Absorption[1] != 0 || m.BaseColor != [4]float32{1, 1, 1, 1} || m.Thickness == 0 || !g.warns("how thick") {
		t.Errorf("glass: %+v, %q", m, g.in.Warnings())
	}
	// A film in micrometres, a sheen, a reflectance.
	o := surface("open_pbr_surface", in("thin_film_weight", "float", "1")+in("thin_film_thickness", "float", "0.4")+in("fuzz_weight", "float", "0.5")+in("fuzz_color", "color3", "0.5, 0.25, 0")+in("specular_ior", "float", "2")+in("emission_luminance", "float", "3")).materials[0]
	if p := o.Optics; p.Film != 1 || !near(float64(p.FilmThickness), 400, 1e-3) || !near(float64(p.FilmIOR), 1.4, 1e-6) || !near(float64(o.Sheen), .25, 1e-6) || !near(float64(p.SheenTint[1]), .5, 1e-6) || !p.UseDielectricF0 || !near(float64(p.DielectricF0[0]), 1./9, 1e-6) || o.Emissive != [3]float32{3, 3, 3} {
		t.Errorf("layers: %+v", o)
	}
	// Images for the coat take the occlusion texture's channels, and those
	// for a film a surface graph.
	c := surface("gltf_pbr", `<input name="clearcoat" type="float" nodename="A"/>`+in("clearcoat_roughness", "float", "0.2")+`<input name="iridescence" type="float" nodename="A"/><input name="occlusion" type="float" nodename="A"/>`)
	if m := c.materials[0]; !m.Optics.PackedCoat || m.Clearcoat != 1 || c.at(t, assets.SlotOcclusion, 6, 0) != [4]byte{255, 255, 51, 255} || c.at(t, assets.SlotOcclusion, 1, 0) != [4]byte{0, 0, 51, 255} || m.Surface == nil || m.Surface.Outputs["film"] == 0 {
		t.Errorf("coat: %+v %v", m, c.at(t, assets.SlotOcclusion, 6, 0))
	}
	// Leaves are cut out, a haze is blended.
	if m := surface("standard_surface", `<input name="opacity" type="color3" nodename="A"/>`); m.materials[0].AlphaMode != assets.AlphaMask || m.at(t, assets.SlotBaseColor, 1, 0)[3] != 0 {
		t.Errorf("cut out: %v", m.materials[0].AlphaMode)
	}
	if m := surface("standard_surface", in("opacity", "color3", "0.5, 0.5, 0.5")).materials[0]; m.AlphaMode != assets.AlphaBlend || m.BaseColor[3] != .5 {
		t.Errorf("haze: %+v", m)
	}
	// What the engine has nothing for is named.
	for input, m := range map[string]*mtlx{
		"coat_IOR":          surface("standard_surface", in("coat", "float", "1")+in("coat_IOR", "float", "1.7")),
		"diffuse_roughness": surface("standard_surface", in("diffuse_roughness", "float", "0.5")),
		"coat_normal":       surface("standard_surface", in("coat", "float", "1")+in("coat_normal", "vector3", "0, 1, 0")),
		"rotation":          surface("standard_surface", in("specular_anisotropy", "float", "1")+`<input name="specular_rotation" type="float" nodename="A"/>`),
	} {
		if !m.warns(input) {
			t.Errorf("no warning of %s: %q", input, m.in.Warnings())
		}
	}
	// Setting an input to its default is no reason for a warning.
	if m := surface("standard_surface", in("diffuse_roughness", "float", "0")+in("coat", "float", "1")+in("coat_IOR", "float", "1.5")); len(m.in.Warnings()) != 0 {
		t.Errorf("warnings %q", m.in.Warnings())
	}
}

// A bump of one image leans away from the higher side.
func TestMaterialXBump(t *testing.T) {
	files := map[string][]byte{"mat/a.png": picture(t, 16, 16, func(x, y int) color.NRGBA { v := uint8(max(0, min(255, 100+4*x))); return color.NRGBA{v, v, v, 255} })}
	m := mustMTLX(t, `<image name="A" type="float"><input name="file" type="filename" value="a.png"/></image>
<bump name="B" type="vector3"><input name="height" type="float" nodename="A"/><input name="scale" type="float" value="16"/></bump>
<gltf_pbr name="S" type="surfaceshader"><input name="normal" type="vector3" nodename="B"/></gltf_pbr>`+mxSurface, files)
	// The slope is 4/255 a texel, so 64/255 over the image.
	want := -64. / 255 / math.Hypot(1, 64./255)
	if n := m.at(t, assets.SlotNormal, 8, 8); !near(float64(n[0])/127.5-1, want, .01) || n[1] != 128 {
		t.Errorf("normal %v, want x %v", n, want)
	}
}

func TestMaterialXErrors(t *testing.T) {
	shader := func(input string) string {
		return `<gltf_pbr name="S" type="surfaceshader">` + input + `</gltf_pbr>` + mxSurface
	}
	deep := strings.Repeat("<nodegraph>", 100) + strings.Repeat("</nodegraph>", 100)
	for name, c := range map[string]struct {
		body string
		want error
	}{
		"not XML":           {"<materialx", assets.ErrCorrupt},
		"another root":      {`<html><materialx/></html>`, assets.ErrCorrupt},
		"no material":       {`<add name="a" type="float"/>`, assets.ErrUnsupported},
		"another shader":    {`<disney_principled name="S" type="surfaceshader"/>` + mxSurface, assets.ErrUnsupported},
		"no such node":      {shader(`<input name="roughness" type="float" nodename="none"/>`), assets.ErrCorrupt},
		"a bad number":      {shader(`<input name="roughness" type="float" value="rough"/>`), assets.ErrCorrupt},
		"a missing image":   {`<image name="A" type="float"><input name="file" type="filename" value="none.png"/></image>` + shader(`<input name="roughness" type="float" nodename="A"/>`), fs.ErrNotExist},
		"a cycle":           {`<invert name="A" type="float"><input name="in" type="float" nodename="B"/></invert><invert name="B" type="float"><input name="in" type="float" nodename="A"/></invert>` + shader(`<input name="roughness" type="float" nodename="A"/>`), assets.ErrCorrupt},
		"a graph of itself": {`<nodegraph name="G"><output name="out" type="float" nodegraph="G"/></nodegraph>` + shader(`<input name="roughness" type="float" nodegraph="G"/>`), assets.ErrCorrupt},
		"graphs in a circle": {`<nodegraph name="G"><output name="out" type="float" nodegraph="H"/></nodegraph><nodegraph name="H"><output name="out" type="float" nodegraph="G"/></nodegraph>` +
			shader(`<input name="roughness" type="float" nodegraph="G"/>`), assets.ErrCorrupt},
		"a graph fed by itself": {`<nodegraph name="G"><input name="a" type="float" nodegraph="G"/><output name="out" type="float" interfacename="a"/></nodegraph>` +
			shader(`<input name="roughness" type="float" nodegraph="G"/>`), assets.ErrCorrupt},
		"deep nesting": {deep + shader(""), assets.ErrCorrupt},
	} {
		if _, err := importMTLX(t, c.body, "", nil); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	// A graph that calls itself.
	if _, err := importMTLX(t, `<nodedef name="ND_x" node="x" type="float"><output name="out" type="float"/></nodedef>
<nodegraph name="NG_x" nodedef="ND_x"><x name="again" type="float"/><output name="out" type="float" nodename="again"/></nodegraph>
<x name="A" type="float"/>`+shader(`<input name="roughness" type="float" nodename="A"/>`), "", nil); !errors.Is(err, assets.ErrCorrupt) {
		t.Errorf("a graph within itself: %v", err)
	}
	if _, err := importMTLX(t, shader(""), `{"emission_scale": -1}`, nil); !errors.Is(err, assets.ErrUnsupported) {
		t.Errorf("a bad setting: %v", err)
	}
}

func FuzzMaterialX(f *testing.F) {
	f.Add([]byte(`<materialx><noise2d name="N" type="color3"/><gltf_pbr name="S" type="surfaceshader"><input name="base_color" type="color3" nodename="N"/></gltf_pbr></materialx>`))
	f.Add([]byte(`<materialx><checkerboard name="N" type="color3"/><standard_surface name="S" type="surfaceshader"><input name="base_color" type="color3" nodename="N"/></standard_surface></materialx>`))
	f.Add([]byte(`<materialx><nodegraph name="G"><input name="a" type="float" value="1"/><ramplr name="r" type="float"/><output name="o" type="float" nodename="r"/></nodegraph><open_pbr_surface name="S" type="surfaceshader"><input name="specular_roughness" type="float" nodegraph="G"/></open_pbr_surface></materialx>`))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 4096 {
			return
		}
		lim := assets.DefaultLimits()
		lim.MaxTextureSize = 16
		in := NewImportContext("a.mtlx", assets.GUID{}, data, nil, lim, nil)
		_ = MaterialXImporter{}.Import(context.Background(), in)
	})
}
