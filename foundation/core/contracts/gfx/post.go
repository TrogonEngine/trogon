package gfx

import (
	"github.com/go-gl/mathgl/mgl32"
)

// PostProcess is a complete camera look. All zeroes leave the scene
// unchanged. The HUD and other overlays are composed after these effects.
//
// Each effect with a Strength is off, and costs nothing, while it is zero. Its
// other settings are natural at zero, so a strength of 1 is all it needs.
// Lengths in pixels are for a picture 1080 pixels high, and grow with it.
type PostProcess struct {
	// ExposureEV adds stops to scene, player and automatic exposure [-8,8].
	ExposureEV float32
	// Warmth shifts blue to amber and Tint shifts green to magenta [-1,1].
	Warmth, Tint float32
	// Saturation and Contrast are relative changes [-1,1]. Saturation -1
	// gives monochrome. Contrast pivots at half display-linear intensity.
	Saturation, Contrast float32
	// Per-channel gain offsets [-1,1] for dark, middle and bright tones.
	Shadows, Midtones, Highlights mgl32.Vec3
	// Sharpen controls bounded edge enhancement [0,1].
	Sharpen float32
	// Aberration is the maximum displacement of red and blue in opposite
	// directions at the corners, in output pixels [0,12].
	Aberration float32

	Flare         Flare
	Halation      Halation
	LocalExposure LocalExposure
	// Tables are the 3D colour tables of the look.
	Tables TableMixes
	// The stylised looks, in the order in which they are drawn.
	Painterly Painterly
	Ink       Ink
	PixelArt  PixelArt
	Halftone  Halftone
}

// Flare is the light of bright sources that the lenses throw back and forth:
// ghosts in the shape of the aperture ([Optics].Iris), a ring, and rays around
// the source. What covers the source hides them.
type Flare struct {
	Strength float32 // [0,4]
	// Threshold is the exposed brightness from which something is a source,
	// where 1 is about white paper [0,1000]. Zero is 6.
	Threshold float32
	// Ghosts, Halo and Burst weaken or strengthen the parts: -1 takes one
	// away, 1 doubles it. Size halves or doubles all of them.
	Ghosts, Halo, Burst, Size float32
	// Color tints it [0,4]. Zero is white.
	Color mgl32.Vec3
}

// Halation is the red-orange glow around bright edges on film, where light
// comes back from behind the layers that catch it.
type Halation struct {
	Strength float32 // [0,4]
	// Threshold is the exposed brightness from which light goes through
	// [0,1000]. Zero is 1, about white paper.
	Threshold float32
	// Radius is how far red spreads, as a share of the picture's height
	// [0,0.05]. Zero is 0.012.
	Radius float32
	// Color is how much of each channel comes back [0,4]. Zero is the
	// red-orange of colour negative film.
	Color mgl32.Vec3
}

// LocalExposure brightens dark areas and darkens bright ones, and keeps the
// contrast of the details in them.
type LocalExposure struct {
	// Shadows and Highlights are how much of the way to middle grey an area
	// moves [0,1]. 0.3 to 0.6 looks natural.
	Shadows, Highlights float32
	// Detail strengthens or weakens the local contrast [-1,1].
	Detail float32
}

// Painterly redraws the picture in strokes that follow its shapes.
type Painterly struct {
	Strength float32 // [0,1]
	// Size is the radius of a stroke in pixels [0,16]. Zero is 6.
	Size float32
	// Stretch makes strokes rounder at -1 and longer at 1.
	Stretch float32
}

// Ink draws lines around shapes and on creases, and hatches the shade.
type Ink struct {
	Strength float32 // of the lines [0,1]
	// Hatching is the strength of the hatched shade [0,1]. It stays on the
	// surfaces as the camera moves.
	Hatching float32
	// Width of a line in pixels [0,8]. Zero is 1.6.
	Width float32
	// Creases -1 leaves only outlines, 1 draws the slightest crease.
	Creases float32
	// Spacing between the lines of the hatching in pixels [0,64]. Zero is 9.
	Spacing float32
	// Paper fades the colours of the scene to white paper [0,1].
	Paper float32
	// Fade is the distance in metres at which lines are gone. Zero never
	// fades them.
	Fade float32
	// Color of the ink, linear [0,1]. Zero is black.
	Color mgl32.Vec3
}

// PixelArt draws the picture in large pixels.
type PixelArt struct {
	Strength float32 // [0,1]
	// Size of a pixel in pixels [0,64]. Zero is 4.
	Size float32
	// Levels is how many steps each channel has [0,64]. Zero keeps all
	// colours. Dither [0,1] hides the steps in a pattern.
	Levels, Dither float32
}

// Halftone prints the picture in dots.
type Halftone struct {
	Strength float32 // [0,1]
	// Size is the distance between dots in pixels [0,64]. Zero is 7.
	Size float32
	// Angle turns the screens, in radians.
	Angle float32
	// Mono goes from the four inks of a print, 0, to black dots alone, 1.
	Mono float32
}

// MaxTableMixes is how many colour tables a look can mix.
const MaxTableMixes = 4

// TableMix is a colour table and its share [0,1] of the picture. The shares of
// a look add up to at most 1. What is left keeps the colour it had.
type TableMix struct {
	Table  ColorTableID
	Weight float32
}

// TableMixes are the tables of a look. Volumes that blend mix their tables. Of
// more than MaxTableMixes, those with the least weight are left out.
type TableMixes [MaxTableMixes]TableMix

// PostProcessVolume blends a look into a world-space region. Specify
// either three positive box HalfExtents or a positive sphere Radius.
// Weight is the influence inside the volume, from zero to one. Outside,
// influence falls smoothly to zero over BlendRadius world units.
type PostProcessVolume struct {
	Center, HalfExtents         mgl32.Vec3
	Radius, BlendRadius, Weight float32
	Priority                    int
	Look                        PostProcess
}

func within(lo, hi float32, v ...float32) bool {
	for _, x := range v {
		if !(x >= lo && x <= hi) {
			return false
		}
	}
	return true
}

// Valid reports whether every setting is in its range.
func (p *PostProcess) Valid() bool {
	f, h, l, i := &p.Flare, &p.Halation, &p.LocalExposure, &p.Ink
	total := float32(0)
	for _, m := range p.Tables {
		if !within(0, 1, m.Weight) {
			return false
		}
		total += m.Weight
	}
	return within(-8, 8, p.ExposureEV) && within(0, 1, p.Sharpen) && within(0, 12, p.Aberration) &&
		within(-1, 1, p.Warmth, p.Tint, p.Saturation, p.Contrast) &&
		within(-1, 1, p.Shadows[:]...) && within(-1, 1, p.Midtones[:]...) && within(-1, 1, p.Highlights[:]...) &&
		within(0, 4, f.Strength) && within(0, 1000, f.Threshold) && within(-1, 1, f.Ghosts, f.Halo, f.Burst, f.Size) && within(0, 4, f.Color[:]...) &&
		within(0, 4, h.Strength) && within(0, 1000, h.Threshold) && within(0, .05, h.Radius) && within(0, 4, h.Color[:]...) &&
		within(0, 1, l.Shadows, l.Highlights) && within(-1, 1, l.Detail) && total <= 1.0001 &&
		within(0, 1, p.Painterly.Strength) && within(0, 16, p.Painterly.Size) && within(-1, 1, p.Painterly.Stretch) &&
		within(0, 1, i.Strength, i.Hatching, i.Paper) && within(0, 8, i.Width) && within(-1, 1, i.Creases) && within(0, 64, i.Spacing) &&
		within(0, 1e9, i.Fade) && within(0, 1, i.Color[:]...) &&
		within(0, 1, p.PixelArt.Strength, p.PixelArt.Dither) && within(0, 64, p.PixelArt.Size, p.PixelArt.Levels) &&
		within(0, 1, p.Halftone.Strength, p.Halftone.Mono) && within(0, 64, p.Halftone.Size) && within(-1e3, 1e3, p.Halftone.Angle)
}

// Settled returns p with the natural value in the place of each setting that
// is zero, for the effects that are on, and nothing left of those that are off.
func (p PostProcess) Settled() PostProcess {
	or := func(v *float32, natural float32) {
		if *v == 0 {
			*v = natural
		}
	}
	rgb := func(v *mgl32.Vec3, natural mgl32.Vec3) {
		if *v == (mgl32.Vec3{}) {
			*v = natural
		}
	}
	if p.Flare.Strength == 0 {
		p.Flare = Flare{}
	} else {
		or(&p.Flare.Threshold, 6)
		rgb(&p.Flare.Color, mgl32.Vec3{1, 1, 1})
	}
	if p.Halation.Strength == 0 {
		p.Halation = Halation{}
	} else {
		or(&p.Halation.Threshold, 1)
		or(&p.Halation.Radius, .012)
		rgb(&p.Halation.Color, mgl32.Vec3{1, .3, .06})
	}
	if p.Painterly.Strength == 0 {
		p.Painterly = Painterly{}
	} else {
		or(&p.Painterly.Size, 6)
	}
	if i := &p.Ink; i.Strength == 0 && i.Hatching == 0 && i.Paper == 0 {
		*i = Ink{}
	} else {
		or(&i.Width, 1.6)
		or(&i.Spacing, 9)
	}
	if p.PixelArt.Strength == 0 {
		p.PixelArt = PixelArt{}
	} else {
		or(&p.PixelArt.Size, 4)
	}
	if p.Halftone.Strength == 0 {
		p.Halftone = Halftone{}
	} else {
		or(&p.Halftone.Size, 7)
	}
	return p
}

// Mix returns the look between p, at 0, and b, at 1. An effect that only one
// of them has fades and keeps its other settings.
func (p PostProcess) Mix(b PostProcess, t float32) PostProcess {
	if t <= 0 {
		return p
	}
	if t >= 1 {
		return b
	}
	mix := func(a, b float32) float32 { return a + (b-a)*t }
	vec := func(a, b mgl32.Vec3) mgl32.Vec3 { return a.Add(b.Sub(a).Mul(t)) }
	p, b = p.Settled(), b.Settled()
	if p.Flare.Strength == 0 {
		p.Flare, p.Flare.Strength = b.Flare, 0
	} else if b.Flare.Strength == 0 {
		b.Flare, b.Flare.Strength = p.Flare, 0
	}
	if p.Halation.Strength == 0 {
		p.Halation, p.Halation.Strength = b.Halation, 0
	} else if b.Halation.Strength == 0 {
		b.Halation, b.Halation.Strength = p.Halation, 0
	}
	if p.Painterly.Strength == 0 {
		p.Painterly, p.Painterly.Strength = b.Painterly, 0
	} else if b.Painterly.Strength == 0 {
		b.Painterly, b.Painterly.Strength = p.Painterly, 0
	}
	if p.Ink == (Ink{}) {
		p.Ink = b.Ink
		p.Ink.Strength, p.Ink.Hatching, p.Ink.Paper = 0, 0, 0
	} else if b.Ink == (Ink{}) {
		b.Ink = p.Ink
		b.Ink.Strength, b.Ink.Hatching, b.Ink.Paper = 0, 0, 0
	}
	if p.PixelArt.Strength == 0 {
		p.PixelArt, p.PixelArt.Strength = b.PixelArt, 0
	} else if b.PixelArt.Strength == 0 {
		b.PixelArt, b.PixelArt.Strength = p.PixelArt, 0
	}
	if p.Halftone.Strength == 0 {
		p.Halftone, p.Halftone.Strength = b.Halftone, 0
	} else if b.Halftone.Strength == 0 {
		b.Halftone, b.Halftone.Strength = p.Halftone, 0
	}
	fade := mix(p.Ink.Fade, b.Ink.Fade)
	if p.Ink.Fade == 0 || b.Ink.Fade == 0 {
		fade = max(p.Ink.Fade, b.Ink.Fade) // zero is no fading, not a distance
		if t >= .5 && b.Ink.Fade == 0 || t < .5 && p.Ink.Fade == 0 {
			fade = 0
		}
	}
	levels := mix(p.PixelArt.Levels, b.PixelArt.Levels)
	if p.PixelArt.Levels == 0 || b.PixelArt.Levels == 0 {
		levels = b.PixelArt.Levels
		if t < .5 {
			levels = p.PixelArt.Levels
		}
	}
	return PostProcess{
		ExposureEV: mix(p.ExposureEV, b.ExposureEV), Warmth: mix(p.Warmth, b.Warmth), Tint: mix(p.Tint, b.Tint),
		Saturation: mix(p.Saturation, b.Saturation), Contrast: mix(p.Contrast, b.Contrast),
		Shadows: vec(p.Shadows, b.Shadows), Midtones: vec(p.Midtones, b.Midtones), Highlights: vec(p.Highlights, b.Highlights),
		Sharpen: mix(p.Sharpen, b.Sharpen), Aberration: mix(p.Aberration, b.Aberration),
		Flare: Flare{Strength: mix(p.Flare.Strength, b.Flare.Strength), Threshold: mix(p.Flare.Threshold, b.Flare.Threshold),
			Ghosts: mix(p.Flare.Ghosts, b.Flare.Ghosts), Halo: mix(p.Flare.Halo, b.Flare.Halo), Burst: mix(p.Flare.Burst, b.Flare.Burst),
			Size: mix(p.Flare.Size, b.Flare.Size), Color: vec(p.Flare.Color, b.Flare.Color)},
		Halation: Halation{Strength: mix(p.Halation.Strength, b.Halation.Strength), Threshold: mix(p.Halation.Threshold, b.Halation.Threshold),
			Radius: mix(p.Halation.Radius, b.Halation.Radius), Color: vec(p.Halation.Color, b.Halation.Color)},
		LocalExposure: LocalExposure{Shadows: mix(p.LocalExposure.Shadows, b.LocalExposure.Shadows),
			Highlights: mix(p.LocalExposure.Highlights, b.LocalExposure.Highlights), Detail: mix(p.LocalExposure.Detail, b.LocalExposure.Detail)},
		Tables: p.Tables.mix(&b.Tables, t),
		Painterly: Painterly{Strength: mix(p.Painterly.Strength, b.Painterly.Strength), Size: mix(p.Painterly.Size, b.Painterly.Size),
			Stretch: mix(p.Painterly.Stretch, b.Painterly.Stretch)},
		Ink: Ink{Strength: mix(p.Ink.Strength, b.Ink.Strength), Hatching: mix(p.Ink.Hatching, b.Ink.Hatching), Width: mix(p.Ink.Width, b.Ink.Width),
			Creases: mix(p.Ink.Creases, b.Ink.Creases), Spacing: mix(p.Ink.Spacing, b.Ink.Spacing), Paper: mix(p.Ink.Paper, b.Ink.Paper),
			Fade: fade, Color: vec(p.Ink.Color, b.Ink.Color)},
		PixelArt: PixelArt{Strength: mix(p.PixelArt.Strength, b.PixelArt.Strength), Size: mix(p.PixelArt.Size, b.PixelArt.Size),
			Levels: levels, Dither: mix(p.PixelArt.Dither, b.PixelArt.Dither)},
		Halftone: Halftone{Strength: mix(p.Halftone.Strength, b.Halftone.Strength), Size: mix(p.Halftone.Size, b.Halftone.Size),
			Angle: mix(p.Halftone.Angle, b.Halftone.Angle), Mono: mix(p.Halftone.Mono, b.Halftone.Mono)},
	}
}

func (a *TableMixes) mix(b *TableMixes, t float32) TableMixes {
	var all [2 * MaxTableMixes]TableMix
	n := 0
	for side, list := range [2]*TableMixes{a, b} {
		share := t
		if side == 0 {
			share = 1 - t
		}
	next:
		for _, m := range list {
			if m.Table == 0 || m.Weight == 0 {
				continue
			}
			for i := range all[:n] {
				if all[i].Table == m.Table {
					all[i].Weight += m.Weight * share
					continue next
				}
			}
			all[n] = TableMix{m.Table, m.Weight * share}
			n++
		}
	}
	for i := 1; i < n; i++ {
		for j := i; j > 0 && all[j].Weight > all[j-1].Weight; j-- {
			all[j], all[j-1] = all[j-1], all[j]
		}
	}
	return TableMixes(all[:MaxTableMixes])
}

// Valid reports whether v can be drawn.
func (v *PostProcessVolume) Valid() bool {
	h, r := v.HalfExtents, v.Radius
	sphere := r > 0 && h == (mgl32.Vec3{})
	box := r == 0 && h[0] > 0 && h[1] > 0 && h[2] > 0
	sum := v.Center[0] + v.Center[1] + v.Center[2] + h[0] + h[1] + h[2] + r + v.BlendRadius
	return sum-sum == 0 && (sphere || box) && v.BlendRadius >= 0 && within(0, 1, v.Weight) && v.Look.Valid()
}

// Influence is how much of the volume's look a camera at eye has, 0 to 1.
func (v *PostProcessVolume) Influence(eye mgl32.Vec3) float32 {
	d := eye.Sub(v.Center)
	if v.Radius == 0 {
		for i, x := range d {
			d[i] = max(0, max(x, -x)-v.HalfExtents[i])
		}
	}
	outside := d.Len() - v.Radius
	if outside <= 0 {
		return v.Weight
	}
	if outside >= v.BlendRadius {
		return 0
	}
	t := 1 - outside/v.BlendRadius
	return v.Weight * t * t * (3 - 2*t)
}
