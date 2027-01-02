package textfx

import (
	"math"
	"reflect"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Limits for numbers that make no sense, so that no input can ask for a
// picture without end.
const (
	maxLength = 400  // points, of anything that an effect measures
	maxReach  = 800  // points, on each side of the text
	maxSide   = 8192 // pixels
	maxArea   = 1 << 24
	maxScale  = 16
	maxText   = 1 << 14 // points
	maxSpeed  = 1000
)

// num returns v within lo and hi, or def if it is not a number.
func num(v, lo, hi, def float32) float32 {
	if v != v {
		return def
	}
	return min(max(v, lo), hi)
}

func length(v float32) float32 { return num(v, 0, maxLength, 0) }
func offset(v float32) float32 { return num(v, -maxLength, maxLength, 0) }
func part(v float32) float32   { return num(v, 0, 1, 0) }
func speed(v float32) float32  { return num(v, -maxSpeed, maxSpeed, 0) }

// angle returns degrees within a turn, so that float32 is exact enough.
func angle(v float32) float32 {
	a := math.Mod(float64(v), 360)
	if math.IsNaN(a) {
		return 0
	}
	return float32(a)
}

// or returns the default for a number that is not set. A number below zero
// stays, and then counts as zero.
func or(v, def float32) float32 {
	if v == 0 || v != v {
		return def
	}
	return v
}

func cleanColor(c widget.Color) widget.Color {
	return widget.Color{R: part(c.R), G: part(c.G), B: part(c.B), A: part(c.A)}
}

// paintOr returns a paint, or one color if it has none.
func paintOr(p Paint, c widget.Color) Paint {
	if len(p.Colors) == 0 {
		return Solid(c)
	}
	return cleanPaint(p)
}

func cleanPaint(p Paint) Paint {
	p.Angle = angle(p.Angle)
	p.Speed = speed(p.Speed)
	if len(p.Colors) < 2 {
		p.Speed = 0
	}
	return p
}

// clean returns the effects with every number in a range that makes sense and
// the defaults filled in.
func clean(effects []Effect) []Effect {
	out := make([]Effect, 0, len(effects))
	for _, e := range effects {
		if v := reflect.ValueOf(e); v.Kind() == reflect.Pointer {
			if v.IsNil() {
				continue
			}
			e, _ = v.Elem().Interface().(Effect)
		}
		if e = cleanEffect(e); e != nil {
			out = append(out, e)
		}
	}
	return out
}

// cleanEffect returns nil for an effect that paints nothing.
func cleanEffect(e Effect) Effect {
	switch e := e.(type) {
	case Fill:
		e.Paint = cleanPaint(e.Paint)
		return e
	case Outline:
		e.Width, e.Offset, e.Soft = length(e.Width), offset(e.Offset), length(e.Soft)
		e.Paint = cleanPaint(e.Paint)
		if e.Width > 0 {
			return e
		}
	case Shadow:
		e.X, e.Y, e.Spread = offset(e.X), offset(e.Y), offset(e.Spread)
		e.Blur = length(e.Blur)
		e.Paint = paintOr(e.Paint, widget.ColorBlack)
		return e
	case Glow:
		return cleanGlow(e)
	case Bevel:
		return cleanBevel(e)
	case Extrude:
		e.Depth, e.Angle, e.Shade, e.Spread = length(e.Depth), angle(e.Angle), part(e.Shade), length(e.Spread)
		e.Paint = cleanPaint(e.Paint)
		if e.Depth > 0 {
			return e
		}
	case Pattern:
		if e.Size < 0 {
			return nil
		}
		e.Size = max(length(or(e.Size, 8)), 0.5)
		e.Amount = part(or(e.Amount, 0.5))
		e.Angle, e.Soft, e.Speed = angle(e.Angle), length(e.Soft), speed(e.Speed)
		e.Paint = cleanPaint(e.Paint)
		if e.Amount > 0 {
			return e
		}
	case Shine:
		if e.Width < 0 {
			return nil
		}
		e.Width, e.Angle, e.At = length(e.Width), angle(e.Angle), num(e.At, -8, 8, 0)
		e.Every = max(e.Every, 0)
		e.Paint = paintOr(e.Paint, widget.ColorWhite)
		return e
	default:
		return cleanWhole(e)
	}
	return nil
}

func cleanGlow(e Glow) Effect {
	e.Size = length(e.Size)
	e.Strength = num(or(e.Strength, 1), 0, 100, 1)
	e.Heat, e.Flicker, e.Pulse = part(e.Heat), part(e.Flicker), part(e.Pulse)
	e.Speed = max(speed(or(e.Speed, 1)), 0)
	if e.Speed == 0 {
		e.Flicker, e.Pulse = 0, 0
	}
	e.Paint = cleanPaint(e.Paint)
	if e.Size == 0 || e.Strength == 0 {
		return nil
	}
	return e
}

func cleanBevel(e Bevel) Effect {
	e.Depth, e.Round, e.Light = length(e.Depth), part(e.Round), angle(e.Light)
	e.Elevation = num(or(e.Elevation, 45), 0, 90, 45)
	e.Shine, e.Soft = part(e.Shine), length(e.Soft)
	e.Mirror = cleanPaint(e.Mirror)
	e.Highlight, e.Shade = cleanColor(e.Highlight), cleanColor(e.Shade)
	if e.Highlight == (widget.Color{}) {
		e.Highlight = widget.ColorWhite
	}
	if e.Shade == (widget.Color{}) {
		e.Shade = widget.ColorBlack
	}
	if e.Depth == 0 {
		return nil
	}
	return e
}

// cleanWhole cleans the effects that work on letters or on everything below.
func cleanWhole(e Effect) Effect {
	switch e := e.(type) {
	case Move:
		e.Size = offset(e.Size)
		e.Speed, e.Delay = speed(e.Speed), num(e.Delay, -100, 100, 0)
		if e.Speed == 0 {
			e.Speed = 1
		}
		if e.Delay == 0 {
			e.Delay = 0.1
		}
		e.Every = max(e.Every, 0)
		if e.Size != 0 && e.Motion <= Flip {
			return e
		}
	case Reveal:
		e.Amount, e.Overlap = part(e.Amount), num(e.Overlap, 0, 1e6, 0)
		return e
	case Dissolve:
		if e.Size < 0 {
			return nil
		}
		e.Amount, e.Size, e.Edge = part(e.Amount), max(length(or(e.Size, 12)), 0.5), length(e.Edge)
		e.Paint = cleanPaint(e.Paint)
		if e.Amount > 0 {
			return e
		}
	case Glitch:
		e.Size, e.Speed = length(e.Size), num(e.Speed, 0, maxSpeed, 0)
		if e.Size > 0 {
			return e
		}
	case Reflection:
		e.Height, e.Opacity = part(or(e.Height, 0.5)), part(or(e.Opacity, 0.5))
		e.Gap = length(e.Gap)
		if e.Height > 0 && e.Opacity > 0 {
			return e
		}
	case Rough:
		if e.Size < 0 {
			return nil
		}
		e.Size, e.Scale = length(or(e.Size, 1.5)), max(length(or(e.Scale, 8)), 1)
		e.Speed = num(e.Speed, 0, maxSpeed, 0)
		return e
	case Func:
		e.Reach = length(e.Reach)
		if e.Color != nil {
			return e
		}
	default:
		return cleanAlive(e)
	}
	return nil
}

// rate returns a speed that is 1 without a number, and 0 below it.
func rate(v float32) float32 { return num(or(v, 1), 0, maxSpeed, 1) }

// cleanAlive cleans the effects that show a part of the text, or copies of it.
func cleanAlive(e Effect) Effect {
	switch e := e.(type) {
	case Trace:
		e.Amount, e.Width, e.Paint = part(e.Amount), length(or(e.Width, 2)), cleanPaint(e.Paint)
		return e
	case Wipe:
		e.Amount, e.Angle, e.Soft, e.Paint = part(e.Amount), angle(e.Angle), length(e.Soft), cleanPaint(e.Paint)
		if e.Amount > 0 {
			return e
		}
	case Liquid:
		e.Level, e.Wave, e.Speed = part(e.Level), length(or(e.Wave, 3)), rate(e.Speed)
		e.Foam, e.Paint = length(e.Foam), cleanPaint(e.Paint)
		if e.Level > 0 {
			return e
		}
	case Echo:
		if e.Count == 0 {
			e.Count = 4
		}
		e.Count = min(e.Count, 16)
		e.X, e.Y, e.Grow = offset(e.X), offset(e.Y), num(e.Grow, -90, 100, 0)
		e.Fade, e.Speed, e.Paint = part(or(e.Fade, 0.4)), speed(e.Speed), cleanPaint(e.Paint)
		if e.Count > 0 && e.Fade < 1 && (e.X != 0 || e.Y != 0 || e.Grow != 0) {
			return e
		}
	case Pixelate:
		if e.Size = length(or(e.Size, 6)); e.Size > 0 {
			return e
		}
	default:
		return cleanAir(e)
	}
	return nil
}

// cleanAir cleans the effects that fill the air around the letters.
func cleanAir(e Effect) Effect {
	switch e := e.(type) {
	case Particles:
		e.Amount, e.Size = part(or(e.Amount, 0.5)), length(or(e.Size, 3))
		e.Reach, e.Speed = length(or(e.Reach, 24)), rate(e.Speed)
		e.Paint = cleanPaint(e.Paint)
		if e.Amount > 0 && e.Size > 0 && e.Grain <= Petals {
			e.Size = max(e.Size, 0.5)
			return e
		}
	case Veil:
		e.Amount, e.Size, e.Speed = part(e.Amount), length(or(e.Size, 1.5)), rate(e.Speed)
		e.Paint = cleanPaint(e.Paint)
		if e.Amount > 0 && e.Size > 0 {
			e.Size = max(e.Size, 0.5)
			return e
		}
	case Flame:
		e.Height, e.Heat, e.Speed = length(or(e.Height, 24)), part(e.Heat), rate(e.Speed)
		e.Paint = cleanPaint(e.Paint)
		if e.Height > 0 {
			return e
		}
	case Lightning:
		e.Reach, e.Width = length(or(e.Reach, 16)), length(or(e.Width, 1.5))
		e.Width = min(e.Width, e.Reach/3)
		e.Amount, e.Speed = part(or(e.Amount, 0.5)), rate(e.Speed)
		e.Paint = cleanPaint(e.Paint)
		if e.Reach > 0 && e.Width > 0 && e.Amount > 0 {
			return e
		}
	}
	return nil
}

// Animated reports whether effects look different as time goes by.
func Animated(effects []Effect) bool {
	for _, e := range clean(effects) {
		if paintOf(e).Speed != 0 {
			return true
		}
		switch e := e.(type) {
		case Glow:
			if e.Flicker > 0 || e.Pulse > 0 {
				return true
			}
		case Pattern:
			if e.Speed != 0 {
				return true
			}
		case Shine:
			if e.Every > 0 {
				return true
			}
		case Move:
			return true
		case Glitch:
			if e.Speed > 0 {
				return true
			}
		case Rough:
			if e.Speed > 0 {
				return true
			}
		case Func:
			if e.Animated {
				return true
			}
		default:
			if alive(e) {
				return true
			}
		}
	}
	return false
}

// alive reports whether one of the effects of [cleanAlive] moves.
func alive(e Effect) bool {
	switch e := e.(type) {
	case Liquid:
		return e.Speed > 0 && e.Wave > 0 && e.Level < 1
	case Particles:
		return e.Speed > 0
	case Veil:
		return e.Speed > 0
	case Flame:
		return e.Speed > 0
	case Lightning:
		return e.Speed > 0
	case Echo:
		return e.Speed != 0
	}
	return false
}

// paintOf returns the paint of an effect, or none.
func paintOf(e Effect) Paint {
	switch e := e.(type) {
	case Fill:
		return e.Paint
	case Outline:
		return e.Paint
	case Shadow:
		return e.Paint
	case Glow:
		return e.Paint
	case Extrude:
		return e.Paint
	case Pattern:
		return e.Paint
	case Shine:
		return e.Paint
	case Bevel:
		return e.Mirror
	case Dissolve:
		return e.Paint
	case Trace:
		return e.Paint
	case Wipe:
		return e.Paint
	case Liquid:
		return e.Paint
	case Veil:
		return e.Paint
	case Flame:
		return e.Paint
	case Lightning:
		return e.Paint
	case Echo:
		return e.Paint
	}
	return Paint{}
}

// seconds returns a time for effects, which is never negative.
func seconds(d time.Duration) float64 { return max(d, 0).Seconds() }
