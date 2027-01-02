package render

import (
	"fmt"
	"math"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func checkLightSpectra(p *gfx.FramePacket) error {
	for i, s := range p.LightSpectra {
		for _, v := range s {
			if !(v >= 0 && v <= 1e6) {
				return fmt.Errorf("render: invalid light spectrum %d", i+1)
			}
		}
	}
	valid := func(index uint32) bool { return uint64(index) <= uint64(len(p.LightSpectra)) }
	if !valid(p.Sun.Spectrum) || !valid(p.Moon.Spectrum) || !valid(p.Environment.SkySpectrum) {
		return fmt.Errorf("render: invalid celestial or sky spectrum")
	}
	for i, l := range p.Lights {
		if !valid(l.Spectrum) {
			return fmt.Errorf("render: invalid spectrum for lamp %d", i)
		}
	}
	return nil
}

// Peak-normalize each proposal so a weak narrow source is still sampled.
// The tent integrates a piecewise-linear curve over an observer band.
// For non-emitting media, target steep changes instead of their DC level.
type bandWeights [16]float64

func (w *bandWeights) add(s *gfx.Spectrum, emission bool) {
	var q bandWeights
	var maxValue float64
	for i, v := range s {
		a, b := float64(s[max(0, i-1)]), float64(s[min(15, i+1)])
		if emission {
			q[i] = .75*float64(v) + .125*(a+b)
		} else {
			q[i] = math.Abs(float64(v)-a) + math.Abs(float64(v)-b)
		}
		maxValue = max(maxValue, q[i])
	}
	if maxValue > 0 {
		for i, h := range q {
			w[i] = max(w[i], h/maxValue)
		}
	}
}

func (w bandWeights) distribution() (cdf gfx.Spectrum, active bool) {
	total := 0.
	for _, q := range w {
		total += q
	}
	if total == 0 {
		return
	}
	accum := 0.
	for i, q := range w {
		accum += .25/16 + .75*q/total
		cdf[i] = float32(accum)
	}
	return cdf, true
}

// Word 0 is the number of slots, 1 enables importance sampling and 2..17
// hold the CDF. Slot offsets, in words, precede the nonempty spectra.
// Slots are sky, sun, moon, followed by the view's local lamp order.
func (r *Renderer) lightSpectra(p *gfx.FramePacket, c ReferenceSettings) []byte {
	if !c.Spectral {
		return nil
	}
	if len(p.LightSpectra) == 0 && !c.AdaptiveWavelengths {
		return nil
	}
	curves := []uint32{p.Environment.SkySpectrum, p.Sun.Spectrum, p.Moon.Spectrum}
	if c.Scene {
		for _, l := range p.Lights[:min(len(p.Lights), pathMaxLights)] {
			curves = append(curves, l.Spectrum)
		}
	} else {
		for _, i := range r.referenceSlots(&r.views[0], len(p.Lights)) {
			curves = append(curves, p.Lights[i].Spectrum)
		}
	}
	var w bandWeights
	var data []byte
	header := 4 * (18 + len(curves))
	offsets := make(map[uint32]uint32)
	for i, index := range curves {
		if index == 0 {
			continue
		}
		if data == nil {
			data = make([]byte, header)
		}
		if offsets[index] == 0 {
			offsets[index] = uint32(len(data) / 4)
			curve := &p.LightSpectra[index-1]
			data = appendFloats(data, curve[:]...)
			if c.AdaptiveWavelengths {
				w.add(curve, true)
			}
		}
		putU32(data[4*(18+i):], offsets[index])
	}
	if c.AdaptiveWavelengths {
		for _, key := range r.rt.coverage.keys {
			if s := key.spectrum; s != nil {
				j := 0
				for i := range 4 {
					if s.flags&(1<<(24+i)) != 0 {
						w.add(&s.curves[j], i == 1)
						j++
					}
				}
				for ; j < len(s.curves); j++ {
					w.add(&s.curves[j], false)
				}
			}
		}
		if cdf, ok := w.distribution(); ok {
			if data == nil {
				data = make([]byte, header)
			}
			putU32(data[4:], 1)
			for i, value := range cdf {
				putF32(data[(2+i)*4:], value)
			}
		}
	}
	if data != nil {
		putU32(data, uint32(len(curves)))
	}
	return data
}
