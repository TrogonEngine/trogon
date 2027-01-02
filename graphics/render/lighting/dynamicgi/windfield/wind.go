// Package windfield shares the raster wind field with ray geometry and GI.
package windfield

import (
	_ "embed"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
)

//go:embed wind.wgsl
var WGSL string

func Active(w weather.Wind) bool {
	if w.Velocity.LenSqr() > 0 {
		return true
	}
	for _, t := range w.Tunnels {
		if t.Speed != 0 && t.Radius > 0 && t.End.Sub(t.Start).LenSqr() > 1e-5 {
			return true
		}
	}
	return false
}

// Packed has the same layout as the uniforms used by wind.wgsl.
type Packed [18]mgl32.Vec4

const Bytes = 18 * 16

// Pack orders corridors first, then resolved obstacle centres and extents.
func Pack(w weather.Wind) (v Packed) {
	paths := 0
	for _, tunnel := range w.Tunnels {
		axis := tunnel.End.Sub(tunnel.Start)
		length2 := axis.LenSqr()
		if !(length2 > 1e-5 && tunnel.Radius > 0) || tunnel.Speed == 0 {
			continue
		}
		flow := axis.Normalize().Mul(tunnel.Speed)
		v[2+paths] = mgl32.Vec4{tunnel.Start[0], tunnel.Start[1], tunnel.End[0], tunnel.End[1]}
		v[6+paths] = mgl32.Vec4{flow[0], flow[1], 1 / length2, 1 / (tunnel.Radius * tunnel.Radius)}
		paths++
	}
	if paths > 0 || w.Velocity.LenSqr() > 0 {
		v[0] = mgl32.Vec4{w.Velocity[0], w.Velocity[1], min(1, max(0, w.Gust)), float32(paths)}
		v[1] = mgl32.Vec4{w.Offset[0], w.Offset[1], w.Seconds, 1}
		at := 10
		for _, b := range w.Shelters {
			if b.Instance != 0 || !(b.Half[0] > 0 && b.Half[1] > 0 && b.Half[2] > 0) {
				continue
			}
			strength := unit(b.Strength)
			if strength == 0 {
				strength = 1
			}
			v[at], v[at+1] = b.Center.Vec4(strength), b.Half.Vec4(0)
			at += 2
			v[1][3]++
		}
	}
	return v
}

func unit(x float32) float32 { return min(max(x, 0), 1) }
func sin(x float32) float32  { return float32(math.Sin(float64(x))) }

func Position(w weather.Wind, bend gfx.WindBend, pos mgl32.Vec3, height, tip float32) mgl32.Vec3 {
	f := Pack(w)
	return Offset(&f, bend, pos, height, tip)
}

// Offset evaluates wind_position at the current world position. Height is
// measured after morphing, before skinning. Tip is the original UV.y.
func Offset(f *Packed, bend gfx.WindBend, pos mgl32.Vec3, height, tip float32) mgl32.Vec3 {
	if f[1][3] == 0 || bend == (gfx.WindBend{}) {
		return pos
	}
	base := mgl32.Vec2{f[0][0], f[0][1]}
	vel := base
	xz := mgl32.Vec2{pos[0], pos[2]}
	for i := 0; i < int(f[0][3]); i++ {
		path, flow := f[2+i], f[6+i]
		start := mgl32.Vec2{path[0], path[1]}
		r := xz.Sub(start)
		axis := mgl32.Vec2{path[2], path[3]}.Sub(start)
		gap := r.Sub(axis.Mul(unit(r.Dot(axis) * flow[2])))
		t := unit(gap.LenSqr() * flow[3])
		vel = vel.Add(mgl32.Vec2{flow[0], flow[1]}.Mul(1 - t*t*(3-2*t)))
	}
	time := f[1][2]
	if f[1][3] > 1 && vel.LenSqr() > 1e-6 {
		along := vel.Normalize()
		cross := mgl32.Vec2{-along[1], along[0]}
		project := func(v mgl32.Vec2, h mgl32.Vec4) float32 { return mgl32.Abs(v[0])*h[0] + mgl32.Abs(v[1])*h[2] }
		smooth := func(z float32) float32 { t := unit(z); return t * t * (3 - 2*t) }
		speed := vel.Len()
		for j := 0; j < int(f[1][3])-1; j++ {
			c, h := f[10+2*j], f[11+2*j]
			r := xz.Sub(mgl32.Vec2{c[0], c[2]})
			x, y := r.Dot(along)-project(along, h), r.Dot(cross)
			L := max(1, 12*h[1])
			if x < 0 || x > L {
				continue
			}
			width := project(cross, h) + x*.07
			edge := max(.05, min(.25*width, .2*h[1])+.04*x)
			side := smooth((width + edge - mgl32.Abs(y)) / (2 * edge))
			up := smooth((h[1]*1.15 - mgl32.Abs(pos[1]-c[1])) / max(.01, .3*h[1]))
			lee := c[3] * side * up * (1 - smooth(x/L))
			swirl := sin(2.2*y+3.1*time-x*.85) * (.08 + .18*(1-side))
			vel = vel.Mul(1 - .87*lee).Add(cross.Mul(lee * speed * swirl))
		}
	}
	const k = float32(6.2831853 / 1024)
	p := xz.Add(mgl32.Vec2{f[1][0], f[1][1]}).Mul(k)
	moving := p.Sub(base.Mul(k).Mul(time))
	wave := moving.Dot(mgl32.Vec2{34, 21}) + time*.45
	gust := sin(wave) + .57*sin(p.Dot(mgl32.Vec2{39, 11})-time*2.92)
	h := unit(height)
	sway := (bend.Sway + bend.Bend*h*h) * (.43 + f[0][2]*gust*.36)
	flicker := sin(p.Dot(mgl32.Vec2{124, 73}) + pos[1]*.61 - time*5.7 + gust)
	flutter := bend.Flutter * unit(tip)
	flow := vel.Mul(1 / max(10, vel.Len()))
	shift := flow.Mul(sway + flutter*(.42+.45*flicker))
	return pos.Add(mgl32.Vec3{shift[0], flutter * .45 * flicker * flow.Len(), shift[1]})
}
