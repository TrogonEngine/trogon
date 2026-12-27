package render

import "github.com/go-gl/mathgl/mgl32"

// ReferenceConfidence describes raw scene-linear beauty. Variance is the
// estimated variance of each channel's mean. Effective is the estimated
// independent RGB paths (or complete spectra) at the same noise level.
type ReferenceConfidence struct {
	Variance  mgl32.Vec3
	Effective float32
}

// Blend combines estimates from independently seeded shutter samples.
// Squared exposure weights apply to variance and inverse effective count.
func (a *ReferenceConfidence) Blend(b ReferenceConfidence, t float32) {
	u, v := (1-t)*(1-t), t*t
	a.Variance = a.Variance.Mul(u).Add(b.Variance.Mul(v))
	a.Effective = 1 / (u/a.Effective + v/b.Effective)
}

type confidenceMoments struct {
	mean, between, within, independent mgl32.Vec3
	reciprocal                         float32
}

// Each pass uses an independent seed and photon map. Within a pass, the
// camera paths can share a random lighting term. Never treat the individual
// wavelength contributions as independent RGB observations.
func (m *confidenceMoments) add(value, variance mgl32.Vec3, cycles, passes int) {
	t := 1 / float32(passes)
	delta := value.Sub(m.mean)
	m.mean = m.mean.Add(delta.Mul(t))
	residual := value.Sub(m.mean)
	for j := range delta {
		m.between[j] += delta[j] * residual[j]
	}
	m.within = m.within.Add(variance.Sub(m.within).Mul(t))
	m.independent = m.independent.Add(variance.Mul(1 / float32(cycles)).Sub(m.independent).Mul(t))
	m.reciprocal += 1 / float32(cycles)
}

func (m confidenceMoments) estimate(passes int) ReferenceConfidence {
	n := float32(passes)
	var out ReferenceConfidence
	var marginal, observed float32
	for j, v := range m.between {
		// A random intercept per pass contributes B-W/m beyond what
		// independent paths would predict. Avoid negative shared variance.
		shared := max(0, v/(n-1)-m.independent[j])
		marginal += m.within[j] + shared
		out.Variance[j] = (shared + m.independent[j]) / n
		observed += out.Variance[j]
	}
	out.Effective = n * n / m.reciprocal
	if observed > 0 {
		out.Effective = min(out.Effective, max(n, marginal/observed))
	}
	return out
}
