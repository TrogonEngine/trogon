package appearance

import (
	"fmt"
	"math"
	"slices"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Iris creates a front-facing linear colour map for an iris disk. Pupil is
// the fraction of the iris radius, typically .2 to .5. Put the transparent
// cornea material on a separate curved shell.
func Iris(size int, color vec, pupil float32) (gfx.TextureData, error) {
	if size < 8 || size > 2048 || !(pupil >= .06 && pupil < .95) {
		return gfx.TextureData{}, fmt.Errorf("appearance: invalid iris")
	}
	for _, v := range color {
		if !(v >= 0 && v <= 1) {
			return gfx.TextureData{}, fmt.Errorf("appearance: invalid iris colour")
		}
	}
	pix := make([]byte, 4*size*size)
	for i := range size * size {
		x, y := float64(2*(i%size)+1-size)/float64(size), float64(2*(i/size)+1-size)/float64(size)
		r, a := math.Hypot(x, y), math.Atan2(y, x)
		u := (r - float64(pupil)) / (1 - float64(pupil))
		fibers := .69 + .21*math.Cos(91*a+4*math.Sin(11*a)+r*7) + .13*math.Cos(217*a-12*r) + .1*math.Cos(37*a+r*3)
		amount := fibers * min(1, max(0, u*32)) * min(1, max(.045, (1-u)*7))
		for j, c := range color {
			amber := [3]float64{.25, .112, .019}[j] * math.Exp(-270*(u-.17)*(u-.17))
			pix[4*i+j] = channel(float32(.004 + amount*(float64(c)+amber)))
		}
		pix[4*i+3] = 255
	}
	return gfx.TextureData{Label: "iris", Width: uint32(size), Height: uint32(size), Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{pix}}, nil
}
func channel(x float32) byte { return byte(min(1, max(0, x))*255 + .5) }

// Wrinkle holds a signed tangent normal in linear RGBA8, with the
// affected region in alpha. Control indexes the expression's blend weights.
type Wrinkle struct {
	Control int
	Pixels  []byte
}

// Wrinkles returns a fresh normal map for a pose. Supply a neutral tangent
// normal map and pre-bake expression combinations or update on pose changes.
func (p Pose) Wrinkles(base gfx.TextureData, layers ...Wrinkle) (gfx.TextureData, error) {
	n := uint64(base.Width) * uint64(base.Height)
	if n == 0 || n > 4096*4096 || base.Format != gfx.FormatRGBA8Unorm || len(base.Mips) == 0 || 4*n != uint64(len(base.Mips[0])) {
		return gfx.TextureData{}, fmt.Errorf("appearance: invalid face normals")
	}
	for _, l := range layers {
		if l.Control < 0 || l.Control >= len(p.Controls) || !(p.Controls[l.Control] >= 0 && p.Controls[l.Control] <= 1) || len(l.Pixels) != len(base.Mips[0]) {
			return gfx.TextureData{}, fmt.Errorf("appearance: invalid expression layer")
		}
	}
	pixels := slices.Clone(base.Mips[0])
	for i := 0; i < len(pixels); i += 4 {
		read := func(v []byte) vec {
			return vec{float32(v[i]), float32(v[i+1]), float32(v[i+2])}.Mul(2.0 / 255).Sub(vec{1, 1, 1})
		}
		neutral := read(pixels)
		normal := neutral
		for _, l := range layers {
			w := p.Controls[l.Control] * float32(l.Pixels[i+3]) / 255
			normal = normal.Add(read(l.Pixels).Sub(neutral).Mul(w))
		}
		if normal == neutral || normal.LenSqr() < 1e-8 {
			continue
		}
		for k, x := range normal.Normalize() {
			pixels[i+k] = channel(.5 + .5*x)
		}
	}
	base.Mips = [][]byte{pixels}
	return base, nil
}

// Wear uses a packed linear occlusion map. R preserves ambient occlusion,
// G supplies dirt, B damage and A surface moisture. Sweat adds moisture
// in the authored mask, while rain wets the entire material.
type Wear struct{ Dirt, Damage, Sweat, Rain float32 }

func (w Wear) Apply(m *gfx.MaterialDesc, mask gfx.TextureID) error {
	if m == nil || mask == 0 || m.Surface != nil || m.Shader != "" {
		return fmt.Errorf("appearance: expected plain PBR and a mask")
	}
	for _, s := range []float32{w.Dirt, w.Damage, w.Sweat, w.Rain} {
		if !(s >= 0 && s <= 1) {
			return fmt.Errorf("appearance: invalid wear amount")
		}
	}
	g := &gfx.SurfaceGraph{Outputs: map[string]int{}}
	node := func(op string, v float32, args ...int) int {
		g.Nodes = append(g.Nodes, gfx.PixelNode{Op: op, Value: v, Inputs: args})
		return len(g.Nodes)
	}
	param := func(x float32) int { return node("parameter", x) }
	scale := func(op string, value float32) int { return node("multiply", 0, node(op, 0), param(value)) }
	dirt, damage, sweat := scale("mask_g", w.Dirt), scale("mask_b", w.Damage), scale("mask_a", w.Sweat)
	g.Outputs["wetness"] = node("max", 0, sweat, param(max(m.Params.Wetness, w.Rain)))
	for j, name := range []string{"red", "green", "blue"} {
		c := node("multiply", 0, scale([]string{"base_r", "base_g", "base_b"}[j], m.Params.BaseColor[j]), node([]string{"vertex_r", "vertex_g", "vertex_b"}[j], 0))
		stained := node("mix", 0, c, param(vec{.084, .048, .021}[j]), dirt)
		g.Outputs[name] = node("mix", 0, stained, param(vec{.23, .029, .022}[j]), damage)
	}
	g.Outputs["roughness"] = node("mix", 0, scale("roughness_map", m.Params.Roughness), param(.95), dirt)
	if err := g.Validate(); err != nil {
		return err
	}
	m.Surface = g
	m.Textures.Occlusion = mask
	return nil
}
