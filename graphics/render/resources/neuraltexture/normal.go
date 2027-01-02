package neuraltexture

import (
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

type normalVector = mgl32.Vec3

// Specular samples cover a normal-facing light and two off-axis sweeps.
// The steep exponent penalizes small changes near the highlight.
var normalLights = [...]normalVector{{0, 0, 1}, {.28, 0, .96}, {-.28, 0, .96}, {0, .28, .96}, {0, -.28, .96}}

func lobe32(x float32) float32 {
	x = max(0, x)
	x *= x
	x *= x
	x *= x
	x *= x
	return x * x
}

func normalUnit(v normalVector) (normalVector, float32) {
	length := float32(math.Sqrt(float64(v.Dot(v))))
	inverse := 1 / max(.01, length)
	return v.Mul(inverse), inverse
}

// Differentiate cosine distance and specular error through normalization,
// then convert the derivative back to normalized block coefficients.
func normalLoss(error, target *patch, stats *[8]byte) {
	var mean, scale normalVector
	for c := range 3 {
		mean[c] = float32(stats[c])*(2.0/255) - 1
		scale[c] = float32(stats[c+4]) * (2.0 / 255)
	}
	factor := 1 / max(.002, scale.Dot(scale)*.5)
	for j := 0; j < inputs; j += 4 {
		var a, b normalVector
		for c := range 3 {
			a[c] = mean[c] + scale[c]*target[j+c]
			b[c] = a[c] + scale[c]*error[j+c]
		}
		want, _ := normalUnit(a)
		n, inv := normalUnit(b)
		gradient := n.Sub(want)
		for _, h := range normalLights {
			v := n.Dot(h)
			if v > .5 {
				reflectance := lobe32(v)
				gradient = gradient.Add(h.Mul(.0125 * (reflectance - lobe32(want.Dot(h))) * 32 * reflectance / v))
			}
		}
		g := gradient.Sub(n.Mul(n.Dot(gradient))).Mul(inv * factor)
		for c := range 3 {
			error[j+c] = min(3, max(-3, g[c]*scale[c]+.04*error[j+c]))
		}
	}
}

func normalDistance(a, b normalVector) float32 {
	d := a.Sub(b)
	total := d.Dot(d)
	for _, h := range normalLights {
		e := lobe32(a.Dot(h)) - lobe32(b.Dot(h))
		total += .0125 * e * e
	}
	return total
}

// CompressNormals fits a decoder to linear RGB tangent-space normals.
// The resulting chain is ordinary TNTC with the same size as Compress.
// Alpha uses the standard channel loss.
func CompressNormals(t *gfx.TextureData) ([]byte, error) {
	if t == nil || t.Format != gfx.FormatRGBA8Unorm {
		return nil, fmt.Errorf("neuraltexture: normals require linear RGBA8")
	}
	data, err := compress(t, normalLoss)
	if err != nil {
		return nil, err
	}
	d, err := Open(data)
	if err != nil {
		return nil, err
	}
	// Refine after rounding the weights. Bounded coordinate descent trades
	// offline work for highlight accuracy without adding runtime features.
	for l, p := range t.Mips {
		mw, mh := gfx.MipSize(t.Width, t.Height, uint32(l))
		w, h := int(mw), int(mh)
		cols := (w + 3) / 4
		for i := range blocks(mw, mh) {
			block := d.block(d.info.Mips[l], i)
			if block[4]|block[5]|block[6] == 0 {
				continue
			}
			var want [16]normalVector
			var alpha [16]byte
			for j := range want {
				x, y := min(w-1, i%cols*4+j%4), min(h-1, i/cols*4+j/4)
				p := p[(y*w+x)*4:]
				want[j], _ = normalUnit(normalVector{float32(p[0]) - 127.5, float32(p[1]) - 127.5, float32(p[2]) - 127.5})
				alpha[j] = p[3]
			}
			cost := func() float32 {
				var sum float32
				for j, n := range want {
					var v normalVector
					for c := range 3 {
						v[c] = float32(d.value(block, 4*j+c)) - 127.5
					}
					v, _ = normalUnit(v)
					a := (float32(d.value(block, 4*j+3)) - float32(alpha[j])) / 255
					sum += normalDistance(n, v) + a*a
				}
				return sum
			}
			best := cost()
			for _, step := range []int{12, 4, 1} {
				for k := range hidden {
					orig := int(int8(block[8+k]))
					keep := block[8+k]
					for _, offset := range []int{-step, step} {
						block[8+k] = byte(min(127, max(-127, orig+offset)))
						if score := cost(); score < best {
							best, keep = score, block[8+k]
						}
					}
					block[8+k] = keep
				}
			}
		}
	}
	return data, nil
}
