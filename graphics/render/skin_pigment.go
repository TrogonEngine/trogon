package render

import (
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"math"
)

// pigmentSkin filters the diffuse layer only. The coefficients are artist
// controls in linear RGB. The epidermis accounts for both crossings. For
// the dermis integrate Beer attenuation over an exponential free flight:
// E[exp(-a S)] = 1/(1+a d) for S with mean d. reference_skin.wgsl replaces
// that approximation with attenuation along the measured path.
func pigmentSkin(p *gfx.MaterialParams) {
	depth := [3]float64{1.55, 2.15, 3.1}
	absorption := [3]float32{36, 360, 220}
	for i, d := range p.Subsurface {
		transmission := float32(math.Exp(-float64(p.Optics.Melanin) * depth[i]))
		survival := 1 / (1 + d*p.Optics.Blood*absorption[i])
		p.BaseColor[i] *= transmission * survival
		p.Subsurface[i] *= survival
	}
}
