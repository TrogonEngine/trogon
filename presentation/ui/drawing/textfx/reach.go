package textfx

import (
	"math"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
)

// blurReach is how far a blur spreads, in standard deviations. See [blur].
const blurReach = 3

// Reach returns how far effects paint outside a text of the given size, in
// points. It does not depend on the time, and has room for letters that stick
// out of the text a little, as slanted ones do. Without effects it is zero.
func Reach(effects []Effect, size geometry.Size) geometry.Insets {
	if len(effects) == 0 {
		return geometry.Insets{}
	}
	size = cleanSize(size)
	r := reachOf(clean(effects), size)
	over := min(size.Height/8, 32)
	return geometry.Insets{
		Left:   min(r.Left+over, maxReach),
		Top:    min(r.Top+over, maxReach),
		Right:  min(r.Right+over, maxReach),
		Bottom: min(r.Bottom+over, maxReach),
	}
}

func cleanSize(s geometry.Size) geometry.Size {
	return geometry.Size{Width: num(s.Width, 0, maxText, 0), Height: num(s.Height, 0, maxText, 0)}
}

// reachOf returns how far clean effects paint outside the letters.
func reachOf(effects []Effect, size geometry.Size) geometry.Insets {
	move := moveReach(effects, size)
	var all geometry.Insets
	var rough float32
	grow := func(x, y, by float32) {
		all.Left = max(all.Left, by-x)
		all.Right = max(all.Right, by+x)
		all.Top = max(all.Top, by-y)
		all.Bottom = max(all.Bottom, by+y)
	}
	for _, e := range effects {
		switch e := e.(type) {
		case Outline:
			grow(0, 0, e.Offset+e.Width+e.Soft+1)
		case Shadow:
			if !e.Inner {
				grow(e.X, e.Y, e.Spread+e.Blur/2*blurReach+1)
			}
		case Glow:
			if !e.Inner {
				grow(0, 0, e.Size+1)
			}
		case Extrude:
			x, y := direction(e.Angle)
			grow(x*e.Depth, y*e.Depth, e.Spread+1)
			grow(0, 0, e.Spread+1)
		case Func:
			grow(0, 0, e.Reach)
		case Rough:
			rough += e.Size
		case Trace:
			grow(0, 0, e.Width/2+1)
		case Particles:
			if !e.Inner {
				grow(0, 0, e.Reach+2*e.Size+1)
			}
		case Veil:
			grow(0, 0, (veilReach+2)*e.Size+1)
		case Flame:
			grow(0, -0.35*e.Height, 0.75*e.Height+1)
		case Lightning:
			grow(0, 0, e.Reach*1.4+min(e.Width*haloWidth, e.Width/2+mostHalo)+1)
		case Echo:
			e.reach(&all, size)
		case Pixelate:
			all.Left += e.Size + 1
			all.Right += e.Size + 1
			all.Top += e.Size + 1
			all.Bottom += e.Size + 1
		case Glitch:
			all.Left += e.Size
			all.Right += e.Size
		case Reflection:
			// Letters that move are mirrored from where they stood.
			all.Bottom = max(all.Bottom, e.Gap+e.Height*size.Height-move.Bottom)
		}
	}
	all.Left += move.Left + rough
	all.Right += move.Right + rough
	all.Top += move.Top + rough
	all.Bottom += move.Bottom + rough
	return all
}

// reach adds how far the last copy is away.
func (e Echo) reach(all *geometry.Insets, size geometry.Size) {
	n := float32(e.Count)
	if e.Speed != 0 {
		n++
	}
	grow := float32(math.Min(math.Pow(1+float64(max(e.Grow, 0))/100, float64(n))-1, 1e3))
	x, y := grow*size.Width/2+1, grow*size.Height/2+1
	all.Left += max(all.Left*grow+x-n*e.X, 0)
	all.Right += max(all.Right*grow+x+n*e.X, 0)
	all.Top += max(all.Top*grow+y-n*e.Y, 0)
	all.Bottom += max(all.Bottom*grow+y+n*e.Y, 0)
}

// sourceReach returns how far around the letters, in points, the effects must
// know the distance and the blur, wherever they then paint it.
func sourceReach(effects []Effect) float32 {
	var far, rough float32
	for _, e := range effects {
		switch e := e.(type) {
		case Rough:
			rough += e.Size
		case Outline:
			far = max(far, e.Offset+e.Width+e.Soft)
		case Shadow:
			spread := e.Spread
			if e.Inner {
				spread = -spread
			}
			far = max(far, max(spread, 0)+e.Blur/2*blurReach)
		case Glow:
			far = max(far, e.Size)
		case Extrude:
			far = max(far, e.Spread)
		case Bevel:
			far = max(far, e.Soft/2*blurReach)
		}
	}
	return far + rough
}

// direction returns the unit vector of an angle in degrees.
func direction(degrees float32) (x, y float32) {
	sin, cos := math.Sincos(float64(degrees) * math.Pi / 180)
	return float32(cos), float32(sin)
}

func abs(v float32) float32 { return max(v, -v) }
