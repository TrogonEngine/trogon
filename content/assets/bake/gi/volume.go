package gi

import "math"

// SH basis constants: Y00 and the factor of the three L1 functions.
const (
	shY0 = 0.28209479177387814 // 1/(2√π)
	shY1 = 0.4886025119029199  // √3/(2√π)
)

// Cosine-lobe convolution for E/π (Ramamoorthi and Hanrahan, "An
// Efficient Representation for Irradiance Environment Maps", 2001):
// irradiance has the bands of radiance times A0 = π and A1 = 2π/3, so E/π
// has them times 1 and 2/3.
const (
	shBand0 = 1.0
	shBand1 = 2.0 / 3.0
)

// Volume is a baked irradiance volume: a grid of Res probes spread
// evenly from Min to Max, corners included. An axis of one probe puts it
// halfway between Min and Max.
//
// SH holds each probe's coefficients, x fastest, then y, then z: probe
// (i, j, k) is SH[i + Res[0]·(j + Res[1]·k)]. They are the L1 spherical
// harmonics of E(n)/π, the cosine-weighted mean radiance over the
// hemisphere around n, which is what the shader multiplies by the
// diffuse albedo. The four entries, each an RGB triple, are in the
// usual order c0 (Y00), c1 (Y1,-1, along y), c2 (Y10, along z), c3
// (Y11, along x), and for a unit normal n:
//
//	E(n)/π = max(0, 0.282095·c0 + 0.488603·(c1·n.y + c2·n.z + c3·n.x))
//
// The coefficients already include the cosine-lobe convolution (band 1
// times 2/3), so the shader evaluates this and nothing else; it does not
// divide by π nor scale by the environment intensity.
//
// Valid is each probe's fraction of rays that did not first hit a back
// face; see the package documentation.
type Volume struct {
	Min, Max [3]float32
	Res      [3]int
	SH       [][4][3]float32
	Valid    []float32
}

// Probe returns the world position of probe (i, j, k).
func (v *Volume) Probe(i, j, k int) [3]float32 {
	var p vec3
	for a, n := range [3]int{i, j, k} {
		if v.Res[a] <= 1 {
			p[a] = (v.Min[a] + v.Max[a]) / 2
			continue
		}
		f := float32(n) / float32(v.Res[a]-1)
		p[a] = v.Min[a] + (v.Max[a]-v.Min[a])*f
	}
	return p
}

// Eval returns E(n)/π at point p for a surface of normal n: the probes'
// coefficients interpolated trilinearly (clamped to the volume's box),
// then evaluated at n as in [Volume]. Multiply it by the diffuse albedo
// for the outgoing radiance. n need not be unit length.
func (v *Volume) Eval(p, n [3]float32) [3]float32 {
	var c [4][3]float32
	if len(v.SH) == 0 {
		return vec3{}
	}
	var idx [3][2]int
	var frac [3]float32
	for a := range 3 {
		if v.Res[a] <= 1 || !(v.Max[a] > v.Min[a]) {
			continue
		}
		g := (p[a] - v.Min[a]) / (v.Max[a] - v.Min[a]) * float32(v.Res[a]-1)
		g = min(max(g, 0), float32(v.Res[a]-1))
		i := min(int(g), v.Res[a]-2)
		idx[a] = [2]int{i, i + 1}
		frac[a] = g - float32(i)
	}
	for corner := range 8 {
		w := float32(1)
		var at [3]int
		for a := range 3 {
			bit := corner >> a & 1
			at[a] = idx[a][bit]
			if bit == 1 {
				w *= frac[a]
			} else {
				w *= 1 - frac[a]
			}
		}
		if w == 0 {
			continue
		}
		sh := &v.SH[at[0]+v.Res[0]*(at[1]+v.Res[1]*at[2])]
		for k := range 4 {
			c[k] = madd(c[k], sh[k], w)
		}
	}
	return evalSH(&c, normalize(n))
}

// evalSH evaluates L1 coefficients c at unit normal n, clamped at 0.
func evalSH(c *[4][3]float32, n vec3) vec3 {
	var r vec3
	for ch := range 3 {
		e := shY0*c[0][ch] + shY1*(c[1][ch]*n[1]+c[2][ch]*n[2]+c[3][ch]*n[0])
		r[ch] = max(e, 0)
	}
	return r
}

// shAccum accumulates the radiance projection of one probe in float64.
type shAccum [4][3]float64

// add adds radiance l arriving from unit direction d.
func (s *shAccum) add(d, l vec3) {
	b := [4]float64{shY0, shY1 * float64(d[1]), shY1 * float64(d[2]), shY1 * float64(d[0])}
	for k := range 4 {
		for ch := range 3 {
			s[k][ch] += b[k] * float64(l[ch])
		}
	}
}

// irradiance returns the E/π coefficients of n uniform samples over the
// sphere.
func (s *shAccum) irradiance(n int) [4][3]float32 {
	w := 4 * math.Pi / float64(n)
	var r [4][3]float32
	for k := range 4 {
		band := shBand1
		if k == 0 {
			band = shBand0
		}
		for ch := range 3 {
			r[k][ch] = float32(s[k][ch] * w * band)
		}
	}
	return r
}
