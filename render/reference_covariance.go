package render

import "github.com/go-gl/mathgl/mgl32"

// Symmetric RGB covariance. Terms are RG, GB and BR, matching the
// grouped single-pass estimates returned by the reference shader.
type colorCovariance struct{ diagonal, terms mgl32.Vec3 }

func (c *colorCovariance) add(delta, residual mgl32.Vec3) {
	for k, v := range delta {
		c.diagonal[k] += v * residual[k]
		c.terms[k] += v * residual[(k+1)%3]
	}
}

func (c colorCovariance) projected(axis mgl32.Vec3) float32 {
	sum := float32(0)
	for k, a := range axis {
		sum += a * (a*c.diagonal[k] + 2*axis[(k+1)%3]*c.terms[k])
	}
	return max(0, sum)
}

// Noise that varies only the amount of a narrow-band light does not
// explain a different hue. Compare the colour change perpendicular to
// each local RGB direction with uncertainty along the same axis.
func (p *ReferencePreview) spectralWeight(i, j int, a, b mgl32.Vec3, noise float32) float32 {
	if p.covariance == nil {
		return 1
	}
	aa, bb := a.LenSqr(), b.LenSqr()
	if min(aa, bb) < 1e-12 {
		return 1
	}
	scale := float32(1)
	if p.count > 1 {
		scale = 1 / float32(p.count*(p.count-1))
	}
	dot := a.Dot(b)
	u, v := b.Sub(a.Mul(dot/aa)), a.Sub(b.Mul(dot/bb))
	// For comparisons along u and v, brightness changes along a and b
	// vanish. The floor regularizes rank-deficient few-sample estimates.
	mismatch := u.LenSqr()/bb + v.LenSqr()/aa
	if mismatch < 1e-5 {
		return 1
	}
	power := (p.covariance[i].projected(u) + p.covariance[j].projected(v)) / (aa * bb)
	allowed := .001 + .01*noise/(aa+bb) + 2*power*scale/mismatch
	excess := max(0, mismatch-3*allowed)
	return allowed / (allowed + excess + 1e-20)
}
