// Package ibl bakes linear equirectangular Radiance HDR panoramas into
// the textures used for split-sum image-based lighting.
package ibl

import (
	"fmt"
	"math"
	"math/bits"

	"github.com/go-gl/mathgl/mgl64"
	env "github.com/trogonengine/trogon/core/contracts/gfx/ibl"
)

type vec = mgl64.Vec3

// Bake converts a 2:1 RGBE panorama (flat or scanline RLE) to six WebGPU
// faces, a GGX mip chain, cosine-weighted irradiance divided by pi, and
// the renderer's BRDF table. Size is the edge of the finest specular mip.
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
	for m := range mips {
		var samples []tap
		if m != 0 {
			samples = kernel(128, float64(m)/float64(mips-1), false)
		}
		out.Specular[m] = p.cube(int(size>>m), samples)
	}
	out.Irradiance = p.cube(env.IrradianceSize, kernel(512, 0, true))
	if err := out.Validate(); err != nil {
		return nil, err
	}
	return out, nil
}

// Match face_dir in env.wgsl. Both coordinates run from -1 to 1 and
// t increases down the image.
func direction(face int, s, t float64) vec {
	return [...]vec{{1, -t, -s}, {-1, -t, s}, {s, 1, t}, {s, -1, -t}, {s, -t, 1}, {-s, -t, -1}}[face].Normalize()
}

type tap struct {
	l      vec
	weight float64
}

// Precompute the shader's Hammersley samples in tangent space once per
// level. The GGX half vector h gives l = 2(n.h)h - n with n = (0,0,1).
// Diffuse uses a cosine-distributed hemisphere, so its weights are equal.
func kernel(count int, roughness float64, diffuse bool) []tap {
	taps := make([]tap, 0, count)
	a := roughness * roughness
	var total float64
	for i := range count {
		y := float64(bits.Reverse32(uint32(i))) / 0x1p32
		sn, cs := math.Sincos(2 * math.Pi * float64(i) / float64(count))
		s, c, w := math.Sqrt(y), math.Sqrt(1-y), 1.0
		if !diffuse {
			z := (1 - y) / (1 + (a*a-1)*y)
			c = 2*z - 1
			if c <= 0 {
				continue
			}
			s = 2 * math.Sqrt(z*(1-z))
			w = c
		}
		taps = append(taps, tap{l: vec{s * cs, s * sn, c}, weight: w})
		total += w
	}
	for i := range taps {
		taps[i].weight /= total
	}
	return taps
}

func (p *panorama) filter(n vec, taps []tap) vec {
	if len(taps) == 0 {
		return p.sample(n)
	}
	up := vec{0, 1, 0}
	if math.Abs(n[1]) > .999 {
		up = vec{1, 0, 0}
	}
	t := up.Cross(n).Normalize()
	b := n.Cross(t)
	var sum vec
	for _, tap := range taps {
		d := t.Mul(tap.l[0]).Add(b.Mul(tap.l[1])).Add(n.Mul(tap.l[2]))
		sum = sum.Add(p.sample(d).Mul(tap.weight))
	}
	return sum
}

func (p *panorama) cube(size int, taps []tap) [6][]byte {
	var faces [6][]byte
	step := 2 / float64(size)
	for face := range faces {
		dst := make([]byte, size*size*8)
		faces[face] = dst
		for y := range size {
			for x := range size {
				n := direction(face, (float64(x)+.5)*step-1, (float64(y)+.5)*step-1)
				for i, c := range p.filter(n, taps) {
					// Keep the full RGBE dynamic range through convolution,
					// saturating only at the largest finite half float.
					env.PutF16(dst[2*i:], float32(min(c, 65504)))
				}
				env.PutF16(dst[6:], 1)
				dst = dst[8:]
			}
		}
	}
	return faces
}
