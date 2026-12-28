package gfx

import (
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
)

// ScenePostVolume blends a camera look into the place around the entity's
// world.global_transform: a [PostProcessVolume]. The entity's scale stretches a
// box and its largest side a sphere; its rotation has no effect.
//
//god3:component name=gfx.post_volume id=50 version=1
type ScenePostVolume struct {
	// Size is the box's width, height and depth. With Radius it is a sphere
	// instead. With neither, the look is everywhere.
	Size   mgl32.Vec3 `god3:"id=1,name=size,class=authored,min=0,unit=m"`
	Radius float32    `god3:"id=2,name=radius,class=authored,min=0,unit=m"`
	// Blend is over how far outside the look fades, Weight its strength and
	// Priority the order: higher ones blend last.
	Blend    float32 `god3:"id=3,name=blend,class=authored,min=0,unit=m"`
	Weight   float32 `god3:"id=4,name=weight,class=authored,min=0,max=1"`
	Priority int32   `god3:"id=5,name=priority,class=authored"`

	Exposure   float32    `god3:"id=6,name=exposure,class=authored,min=-8,max=8"`
	Warmth     float32    `god3:"id=7,name=warmth,class=authored,min=-1,max=1"`
	Tint       float32    `god3:"id=8,name=tint,class=authored,min=-1,max=1"`
	Saturation float32    `god3:"id=9,name=saturation,class=authored,min=-1,max=1"`
	Contrast   float32    `god3:"id=10,name=contrast,class=authored,min=-1,max=1"`
	Shadows    mgl32.Vec3 `god3:"id=11,name=shadows,class=authored,min=-1,max=1"`
	Midtones   mgl32.Vec3 `god3:"id=12,name=midtones,class=authored,min=-1,max=1"`
	Highlights mgl32.Vec3 `god3:"id=13,name=highlights,class=authored,min=-1,max=1"`
	Sharpen    float32    `god3:"id=14,name=sharpen,class=authored,min=0,max=1"`
	Aberration float32    `god3:"id=15,name=aberration,class=authored,min=0,max=12"`

	// Table is the GUID of a baked .cube file, and TableWeight its share.
	Table       uuid.UUID `god3:"id=16,name=table,class=authored,ref=asset:blob"`
	TableWeight float32   `god3:"id=17,name=table_weight,class=authored,min=0,max=1"`

	// The rest are the settings of [PostProcess]. Each effect is off while
	// its strength is 0, and natural while its other settings are.
	Flare           float32    `god3:"id=18,name=flare,class=authored,min=0,max=4"`
	FlareThreshold  float32    `god3:"id=19,name=flare_threshold,class=authored,min=0,max=1000"`
	FlareGhosts     float32    `god3:"id=20,name=flare_ghosts,class=authored,min=-1,max=1"`
	FlareHalo       float32    `god3:"id=21,name=flare_halo,class=authored,min=-1,max=1"`
	FlareBurst      float32    `god3:"id=22,name=flare_burst,class=authored,min=-1,max=1"`
	FlareSize       float32    `god3:"id=23,name=flare_size,class=authored,min=-1,max=1"`
	FlareColor      mgl32.Vec3 `god3:"id=24,name=flare_color,class=authored,min=0,max=4,colour"`
	Halation        float32    `god3:"id=25,name=halation,class=authored,min=0,max=4"`
	HalationRadius  float32    `god3:"id=26,name=halation_radius,class=authored,min=0,max=0.05"`
	HalationColor   mgl32.Vec3 `god3:"id=27,name=halation_color,class=authored,min=0,max=4,colour"`
	LiftShadows     float32    `god3:"id=28,name=lift_shadows,class=authored,min=0,max=1"`
	LowerHighlights float32    `god3:"id=29,name=lower_highlights,class=authored,min=0,max=1"`
	Detail          float32    `god3:"id=30,name=detail,class=authored,min=-1,max=1"`
	Painterly       float32    `god3:"id=31,name=painterly,class=authored,min=0,max=1"`
	StrokeSize      float32    `god3:"id=32,name=stroke_size,class=authored,min=0,max=16"`
	StrokeStretch   float32    `god3:"id=33,name=stroke_stretch,class=authored,min=-1,max=1"`
	Ink             float32    `god3:"id=34,name=ink,class=authored,min=0,max=1"`
	InkWidth        float32    `god3:"id=35,name=ink_width,class=authored,min=0,max=8"`
	InkCreases      float32    `god3:"id=36,name=ink_creases,class=authored,min=-1,max=1"`
	InkColor        mgl32.Vec3 `god3:"id=37,name=ink_color,class=authored,min=0,max=1,colour"`
	InkFade         float32    `god3:"id=38,name=ink_fade,class=authored,min=0,unit=m"`
	Hatching        float32    `god3:"id=39,name=hatching,class=authored,min=0,max=1"`
	HatchSpacing    float32    `god3:"id=40,name=hatch_spacing,class=authored,min=0,max=64"`
	Paper           float32    `god3:"id=41,name=paper,class=authored,min=0,max=1"`
	Pixels          float32    `god3:"id=42,name=pixels,class=authored,min=0,max=1"`
	PixelSize       float32    `god3:"id=43,name=pixel_size,class=authored,min=0,max=64"`
	PixelLevels     float32    `god3:"id=44,name=pixel_levels,class=authored,min=0,max=64"`
	PixelDither     float32    `god3:"id=45,name=pixel_dither,class=authored,min=0,max=1"`
	Halftone        float32    `god3:"id=46,name=halftone,class=authored,min=0,max=1"`
	DotSize         float32    `god3:"id=47,name=dot_size,class=authored,min=0,max=64"`
	DotAngle        float32    `god3:"id=48,name=dot_angle,class=authored,unit=rad"`
	DotMono         float32    `god3:"id=49,name=dot_mono,class=authored,min=0,max=1"`
}

// DefaultScenePostVolume is a new ScenePostVolume: a box of ten metres that
// changes nothing yet.
func DefaultScenePostVolume() ScenePostVolume {
	return ScenePostVolume{Size: mgl32.Vec3{10, 10, 10}, Blend: 3, Weight: 1, TableWeight: 1}
}

// Look returns the volume's look, with table as the name of its colour table.
func (c *ScenePostVolume) Look(table ColorTableID) PostProcess {
	p := PostProcess{ExposureEV: c.Exposure, Warmth: c.Warmth, Tint: c.Tint, Saturation: c.Saturation, Contrast: c.Contrast,
		Shadows: c.Shadows, Midtones: c.Midtones, Highlights: c.Highlights, Sharpen: c.Sharpen, Aberration: c.Aberration,
		Flare: Flare{Strength: c.Flare, Threshold: c.FlareThreshold, Ghosts: c.FlareGhosts, Halo: c.FlareHalo, Burst: c.FlareBurst,
			Size: c.FlareSize, Color: c.FlareColor},
		Halation:      Halation{Strength: c.Halation, Radius: c.HalationRadius, Color: c.HalationColor},
		LocalExposure: LocalExposure{Shadows: c.LiftShadows, Highlights: c.LowerHighlights, Detail: c.Detail},
		Painterly:     Painterly{Strength: c.Painterly, Size: c.StrokeSize, Stretch: c.StrokeStretch},
		Ink: Ink{Strength: c.Ink, Hatching: c.Hatching, Width: c.InkWidth, Creases: c.InkCreases, Spacing: c.HatchSpacing,
			Paper: c.Paper, Fade: c.InkFade, Color: c.InkColor},
		PixelArt: PixelArt{Strength: c.Pixels, Size: c.PixelSize, Levels: c.PixelLevels, Dither: c.PixelDither},
		Halftone: Halftone{Strength: c.Halftone, Size: c.DotSize, Angle: c.DotAngle, Mono: c.DotMono}}
	if table != 0 {
		p.Tables[0] = TableMix{table, c.TableWeight}
	}
	return p
}

// SceneHeatHaze is a [HeatVolume] around the entity's world.global_transform:
// hot air that shimmers.
//
//god3:component name=gfx.heat_haze id=51 version=1
type SceneHeatHaze struct {
	// Shape is 0 for a box, 1 for an ellipsoid and 2 for an upright cylinder.
	Shape uint8 `god3:"id=1,name=shape,class=authored,max=2"`
	// Size is its width, height and depth, times the entity's scale.
	Size mgl32.Vec3 `god3:"id=2,name=size,class=authored,min=0,unit=m"`
	// Strength is 1 for the air above a fire and 0.2 for that above asphalt.
	Strength float32 `god3:"id=3,name=strength,class=authored,min=0"`
	// Ripple is how wide the ripples are, and Flow how fast they move.
	Ripple float32    `god3:"id=4,name=ripple,class=authored,min=0,unit=m"`
	Flow   mgl32.Vec3 `god3:"id=5,name=flow,class=authored,unit=m/s"`
	// Edge is over how far it fades in. Falloff weakens it upward.
	Edge    float32 `god3:"id=6,name=edge,class=authored,min=0,unit=m"`
	Falloff float32 `god3:"id=7,name=falloff,class=authored,min=0,unit=1/m"`
}

// DefaultSceneHeatHaze is a new SceneHeatHaze: the air above a camp fire.
func DefaultSceneHeatHaze() SceneHeatHaze {
	return SceneHeatHaze{Shape: 2, Size: mgl32.Vec3{1.2, 2.5, 1.2}, Strength: 1, Ripple: .15, Flow: mgl32.Vec3{0, 1.2, 0}, Edge: .3, Falloff: .5}
}
