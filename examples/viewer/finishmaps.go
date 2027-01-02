package main

import (
	"image"
	"image/color"
	"math"

	"github.com/qmuntal/gltf"
	"github.com/trogonengine/trogon/graphics/scene3d"
)

// Periodic enamel ribs, interference bands, spun metal, frosted glass
// and woven cloth. All five materials can be saved as self-contained GLBs.
func finishMaps(m *material, name string) {
	data := image.NewNRGBA(image.Rect(0, 0, 256, 128))
	detail := image.NewNRGBA(data.Rect)
	channel := func(f float64) uint8 { return uint8(math.Round(255 * min(1, max(0, f)))) }
	for y := range data.Rect.Dy() {
		for x := range data.Rect.Dx() {
			u, t := 2*math.Pi*float64(x)/256, math.Pi*float64(y)/128
			wave := .5 + .5*math.Sin(7*u+4*math.Cos(3*t))
			rib := math.Sin(14 * u)
			frost := .5 + .46*math.Tanh(6*math.Cos(16*t+2*math.Cos(3*u)))
			matte := .25 + .75*math.Abs(rib)
			warp := .5 + .5*math.Cos(24*u)*math.Sin(38*t)
			var a, b color.NRGBA
			switch name {
			case "Lacquer":
				a = color.NRGBA{channel(matte), channel(1 - matte), 255, channel(.3 + .7*matte)}
				b = color.NRGBA{channel(.5 + .24*math.Cos(28*u)), 128, 249, 255}
			case "Thin film":
				a = color.NRGBA{channel(.3 + .7*wave), channel(wave), 255, 255}
			case "Brushed brass":
				a = color.NRGBA{channel(.5 + .5*math.Cos(u)), channel(.5 + .5*math.Sin(u)), channel(.3 + .7*wave), 255}
				b = color.NRGBA{255, channel(.5 + .5*matte), channel(.3 + .65*matte), 255}
			case "Glass":
				a = color.NRGBA{channel(frost), channel(1 - frost), 255, 255}
			case "Velvet":
				a = color.NRGBA{channel(warp), channel(.35 + .4*warp), 255, channel(.2 + .7*warp)}
			}
			data.SetNRGBA(x, y, a)
			detail.SetNRGBA(x, y, b)
		}
	}
	switch name {
	case "Lacquer":
		m.OcclusionMap, m.ClearcoatMap, m.CoatRoughnessMap = data, data, data
		m.CoatNormalMap, m.SpecularMap = detail, data
		m.Samplers[scene3d.MapOcclusion] = scene3d.Sampler{Mag: gltf.MagNearest, Min: gltf.MinLinearMipMapLinear, T: gltf.WrapClampToEdge}
	case "Thin film":
		m.FilmThicknessMin = 145
		m.IridescenceMap, m.FilmThicknessMap = data, data
	case "Brushed brass":
		m.AnisotropyMap, m.SpecularColorMap = data, detail
	case "Glass":
		m.TransmissionMap, m.ThicknessMap = data, data
	case "Velvet":
		m.SheenColorMap, m.SheenRoughnessMap = data, data
	}
}
