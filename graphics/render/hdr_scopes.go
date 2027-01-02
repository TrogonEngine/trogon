package render

import (
	"fmt"
	"image"
	"image/color"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// HDRScopes measures luminance, in nits. ScenePeak includes the image
// under the HUD. HUDPeak measures its visible contribution alone. Nits
// stores the combined image in row-major order.
type HDRScopes struct {
	FalseColor, Waveform              *image.RGBA
	Nits                              []float32
	ScenePeak, HUDPeak, CompositePeak float32
	Display                           Display
}

// RenderHDRScopes draws one offscreen camera in HDR10, including on SDR
// desktops. This is a synchronous preview render and advances the view's
// history like Render. The next regular Render uses the configured format.
func (r *Renderer) RenderHDRScopes(p *gfx.FramePacket, waveHeight int) (HDRScopes, error) {
	if err := r.optionAllowed("HDR scopes"); err != nil {
		return HDRScopes{}, err
	}
	if p == nil || len(p.Views) != 1 || p.Views[0].Target != gfx.TargetOffscreen || min(p.Views[0].Width, p.Views[0].Height) == 0 || waveHeight < 2 || waveHeight > 4096 {
		return HDRScopes{}, fmt.Errorf("render: HDR scopes need one offscreen view and a waveform height of 2 to 4096")
	}
	r.scopePreview = true
	defer func() { r.scopePreview = false }()
	if err := r.Render(p); err != nil {
		return HDRScopes{}, err
	}
	pixels, err := r.ReadLinearView(0)
	if err != nil {
		return HDRScopes{}, err
	}
	v := &p.Views[0]
	var overlay surfaceHUD
	if !r.hideUI {
		overlay = r.hud
	}
	return measureHDR(pixels, int(v.Width), int(v.Height), waveHeight, r.cfg.Display, overlay), nil
}

// Linear 709 luminance after PQ decoding, including negative scRGB.
func scopeY(v mgl32.Vec3) float32 { return v.Dot(mgl32.Vec3{.212639, .715169, .072192}) }

// The offscreen view contains no HUD. Sample the staged sRGB overlay at
// the same pixel centres as present_scene, including its fade and scale.
// This preserves the covered scene without a second temporal submission.
func (h *surfaceHUD) scopeHUD(rect mgl32.Vec4, x, y int) (float32, float32) {
	u, v := (float32(x)+.5-rect[0])*rect[2], (float32(y)+.5-rect[1])*rect[3]
	if u < 0 || v < 0 || u >= 1 || v >= 1 {
		return 0, 0
	}
	img := h.image
	w, height := img.Rect.Dx(), img.Rect.Dy()
	fx, fy := u*float32(w)-.5, v*float32(height)-.5
	x0, y0 := int(math.Floor(float64(fx))), int(math.Floor(float64(fy)))
	var light, alpha float32
	for j := range 2 {
		for i := range 2 {
			a, b := min(w-1, max(0, x0+i)), min(height-1, max(0, y0+j))
			weight := h.opacity * (1 - mgl32.Abs(fx-float32(x0+i))) * (1 - mgl32.Abs(fy-float32(y0+j)))
			c := img.Pix[b*img.Stride+4*a:]
			light += weight * scopeY(mgl32.Vec3{linear16(uint32(c[0]) * 257), linear16(uint32(c[1]) * 257), linear16(uint32(c[2]) * 257)})
			alpha += weight * float32(c[3]) / 255
		}
	}
	return light, alpha
}

// The waveform uses a logarithmic vertical scale so that the shadow
// detail and the highlight shoulder are both legible in a small preview.
func waveformRow(nits, peak float32, h int) int {
	y := math.Log1p(float64(min(peak, max(0, nits)))) / math.Log1p(float64(peak))
	return int(math.Round((1 - y) * float64(h-1)))
}

func scopeColor(y float32, d Display) color.RGBA {
	switch {
	case y >= d.Peak*.995:
		return color.RGBA{255, 54, 99, 255}
	case y > d.PaperWhite:
		f := (y - d.PaperWhite) / max(d.Peak-d.PaperWhite, .001)
		return color.RGBA{255, uint8(206 - 123*f), 48, 255}
	case y >= d.PaperWhite*.9:
		return color.RGBA{72, 243, 142, 255}
	case y >= 1:
		f := min(1, math.Log(float64(y))/math.Log(float64(d.PaperWhite)))
		return color.RGBA{28, uint8(74 + 143*f), uint8(178 + 72*f), 255}
	default:
		return color.RGBA{14, 17, uint8(26 + 64*max(0, y)), 255}
	}
}

func measureHDR(pixels []mgl32.Vec4, w, h, rows int, d Display, hud surfaceHUD) HDRScopes {
	s := HDRScopes{Display: d, FalseColor: image.NewRGBA(image.Rect(0, 0, w, h)), Waveform: image.NewRGBA(image.Rect(0, 0, w, rows)), Nits: make([]float32, len(pixels))}
	grid := make([]int, w*rows)
	var rect mgl32.Vec4
	if hud.scale > 0 {
		rect = hud.rect(uint32(w), uint32(h))
	}
	for i, p := range pixels {
		x, y := i%w, i/w
		scene := max(0, scopeY(p.Vec3())*80)
		s.ScenePeak = max(s.ScenePeak, scene)
		value := scene
		if hud.scale > 0 {
			ui, a := hud.scopeHUD(rect, x, y)
			ui *= d.UI
			s.HUDPeak = max(s.HUDPeak, ui)
			value = ui + scene*(1-a)
		}
		s.Nits[i] = value
		s.CompositePeak = max(s.CompositePeak, value)
		s.FalseColor.SetRGBA(x, y, scopeColor(value, d))
		grid[waveformRow(value, d.Peak, rows)*w+x]++
	}
	paper := waveformRow(d.PaperWhite, d.Peak, rows)
	for i, count := range grid {
		x, y := i%w, i/w
		c := color.RGBA{14, 18, 24, 255}
		if y == 0 || y == rows-1 || y == paper {
			c = color.RGBA{49, 68, 82, 255}
		}
		if count != 0 {
			c = scopeColor(float32(math.Expm1(float64(rows-1-y)/float64(rows-1)*math.Log1p(float64(d.Peak)))), d)
			gain := uint8(min(140, math.Sqrt(float64(count))*18))
			c.R = max(c.R, gain)
			c.G = max(c.G, gain)
			c.B = max(c.B, gain)
		}
		s.Waveform.SetRGBA(x, y, c)
	}
	return s
}
