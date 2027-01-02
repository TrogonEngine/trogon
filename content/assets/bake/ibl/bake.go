// Package ibl bakes linear equirectangular Radiance HDR panoramas into
// the textures used for split-sum image-based lighting.
package ibl

import (
	"fmt"
	"math"
	"math/bits"

	"github.com/go-gl/mathgl/mgl64"
	env "github.com/trogonengine/trogon/foundation/core/contracts/gfx/ibl"
)

type vec = mgl64.Vec3

// Bake converts a 2:1 RGBE panorama (flat or scanline RLE) to six WebGPU
// faces, a GGX mip chain, cosine-weighted irradiance divided by pi, and
// the renderer's BRDF table. Size is the edge of the finest specular mip.
// Lights of any size keep their share of the light in every texture.
// The input is limited to 128 MiB and 8192 by 4096 pixels. The centre
// looks along +X, longitude increases toward +Z, and +Y is up.
func Bake(data []byte, size uint32) (*env.Map, error) {
	if size < 8 || size > 256 || size&(size-1) != 0 {
		return nil, fmt.Errorf("ibl: expected a power-of-two face size from 8 to 256")
	}
	p, err := decode(data)
	if err != nil {
		return nil, err
	}
	mips := env.Mips(size)
	out := &env.Map{Size: size, Specular: make([][6][]byte, mips), BRDF: env.BRDFTable(env.BRDFSize)}
	// Every texel gathers the light of the whole panorama. Point samples
	// would miss a light smaller than the gap between them, such as the sun,
	// or count it far too much.
	chain := []*cube{p.cube(max(int(size), finestSize))}
	for last := chain[0]; last.size > 1; {
		last = last.half()
		chain = append(chain, last)
	}
	out.Specular[0] = chain[len(chain)-bits.Len32(size)].encode()
	for m := 1; m < len(out.Specular); m++ {
		roughness := float64(m) / float64(mips-1)
		out.Specular[m] = render(int(size>>m), func(n vec) vec { return gather(chain, n, roughness) }).encode()
	}
	// The lobe of a fully rough mirror is the cosine of a diffuse surface.
	out.Irradiance = render(env.IrradianceSize, func(n vec) vec { return gather(chain, n, 1) }).encode()
	if err := out.Validate(); err != nil {
		return nil, err
	}
	return out, nil
}

// finestSize is the least edge of the cube that light is gathered from. Its
// texels are 1.4 degrees wide.
const finestSize = 64

// direction matches face_dir in env.wgsl. Both coordinates run from -1 to 1 and
// t increases down the image.
func direction(face int, s, t float64) vec {
	return [...]vec{{1, -t, -s}, {-1, -t, s}, {s, 1, t}, {s, -1, -t}, {s, -t, 1}, {-s, -t, -1}}[face].Normalize()
}

// gather returns the average of the light around n that a mirror of some
// roughness, seen head on, reflects. The shader samples the same lobe: the
// GGX density of the half vector times the cosine. Chain holds the light as
// cubes from the finest to a single texel a face.
func gather(chain []*cube, n vec, roughness float64) vec {
	g := gatherer{chain: chain, n: n, a2: math.Pow(roughness, 4)}
	// Rough lobes have few texels to fill, so they can afford finer steps.
	g.step2 = math.Pow(.08/roughness, 2)
	for face := range 6 {
		g.visit(len(chain)-1, face, 0, 0)
	}
	return g.sum.Mul(1 / g.total)
}

type gatherer struct {
	chain     []*cube
	n         vec
	a2, step2 float64
	sum       vec
	total     float64
}

// visit adds the light of one texel, or of the four below it where the lobe
// changes too much across it.
func (g *gatherer) visit(level, face, x, y int) {
	c := g.chain[level]
	i := y*c.size + x
	cos := g.n.Dot(c.dirs[face][i])
	if cos < -c.width {
		return // behind the surface
	}
	half := (1 + cos) / 2 // the squared cosine to the half vector
	// Off the axis the lobe changes over an angle of about its distance.
	if level > 0 && c.width*c.width > g.step2*(g.a2+1-half) {
		for k := range 4 {
			g.visit(level-1, face, 2*x+k&1, 2*y+k>>1)
		}
		return
	}
	d := 1 + (g.a2-1)*half
	w := max(cos, 0) * c.areas[i] / (d * d)
	l := &c.faces[face][i]
	for k := range g.sum {
		g.sum[k] += w * l[k]
	}
	g.total += w
}
