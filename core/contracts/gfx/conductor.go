package gfx

import "fmt"

// OpticalSample is a tabulated complex refractive index. K is the
// nonnegative extinction coefficient, independent of the choice of sign
// convention for harmonic fields.
type OpticalSample struct{ WavelengthNM, N, K float32 }

// ConductorSpectrum stores the real and imaginary parts on the same
// wavelength grid as the other spectral material properties.
type ConductorSpectrum struct {
	N Spectrum `json:"n"`
	K Spectrum `json:"k"`
}

func (c *ConductorSpectrum) valid() bool {
	return c == nil || c.N.within(.0001, 100) && c.K.within(0, 100)
}

// NewConductorSpectrum linearly resamples a measured table in nm. Data
// must span the complete visible grid. No extrapolation is performed.
func NewConductorSpectrum(samples []OpticalSample) (*ConductorSpectrum, error) {
	if len(samples) < 2 || !(samples[0].WavelengthNM <= 400 && samples[len(samples)-1].WavelengthNM >= 700) {
		return nil, fmt.Errorf("gfx: conductor table must span 400 to 700 nm")
	}
	for i, s := range samples {
		if !(s.WavelengthNM > 0 && s.WavelengthNM <= 1e9 && s.N >= .0001 && s.N <= 100 && s.K >= 0 && s.K <= 100) || i > 0 && s.WavelengthNM <= samples[i-1].WavelengthNM {
			return nil, fmt.Errorf("gfx: invalid or unordered conductor sample %d", i)
		}
	}
	c := new(ConductorSpectrum)
	j := 1
	for i := range c.N {
		nm := float32(400 + 20*i)
		for samples[j].WavelengthNM < nm {
			j++
		}
		a, b := samples[j-1], samples[j]
		t := (nm - a.WavelengthNM) / (b.WavelengthNM - a.WavelengthNM)
		c.N[i] = (1-t)*a.N + t*b.N
		c.K[i] = (1-t)*a.K + t*b.K
	}
	return c, nil
}
