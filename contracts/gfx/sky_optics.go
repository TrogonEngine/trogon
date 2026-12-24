package gfx

// SkyOptics are the bows and rings that drops and ice crystals draw around
// the sun and the moon. They stand where optics puts them: a rainbow around
// the point opposite the light, 42 degrees wide, with a fainter and wider
// one that has its colours reversed and a dark band between them; a halo of
// 22 degrees around the light, with a sun dog on each side at its height.
type SkyOptics struct {
	// Rainbow and Halo are their strengths. 1 is natural and 0 is none.
	Rainbow, Halo float32
	// Rain is how much rain hangs in the air all around, 0 to 1. The rain
	// of a CloudCover shows rainbows without it, where the sun shines on it.
	Rain float32
	// Ice is how much ice is high in the sky all over, 0 to 1. The cirrus
	// of a CloudCover shows halos without it.
	Ice float32
}

// Valid reports whether o can be drawn.
func (o SkyOptics) Valid() bool {
	sum := o.Rainbow + o.Halo + o.Rain + o.Ice
	return sum-sum == 0 && o.Rainbow >= 0 && o.Halo >= 0 && o.Rain >= 0 && o.Ice >= 0
}
