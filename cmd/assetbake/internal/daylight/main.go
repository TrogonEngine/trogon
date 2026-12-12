// Command daylight builds the synthetic Waterworks daylight fixture.
// Its scene-linear radiance is a test input, not a measured sky.
//
//go:generate go run . ../../testdata/sky_day.hdr
package main

import (
	"fmt"
	"math"
	"os"
)

const (
	width  = 2048
	height = width / 2
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: daylight output.hdr")
		os.Exit(2)
	}
	if err := os.WriteFile(os.Args[1], environment(), 0644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func environment() []byte {
	out := fmt.Appendf(nil, "#?RADIANCE\nFORMAT=32-bit_rle_rgbe\n\n-Y %d +X %d\n", height, width)
	var east, south [width]float64
	for i := range width {
		// +X at the centre, +Z at u=.75, -X on the seam.
		south[i], east[i] = math.Sincos(((float64(i)+.5)/width - .5) * 2 * math.Pi)
	}
	var planes [4][width]byte
	for row := range height {
		radius, y := math.Sincos((float64(row) + .5) * math.Pi / height)
		for i := range width {
			p := sample(radius*east[i], y, radius*south[i])
			for k, v := range p {
				planes[k][i] = v
			}
		}
		out = append(out, 2, 2, width>>8, width&255)
		for k := range planes {
			out = appendPlane(out, planes[k][:])
		}
	}
	return out
}

// Sample a unit world direction at the pixel centre. The light comes
// from the opposite of roomgi/layout.Sun's direction of travel. The wide
// aureole retains a directional signal even on a small filtered cube.
func sample(x, y, z float64) [4]byte {
	d := 1 - (.5*x+y+.6*z)/math.Sqrt(1.61)
	sun := .6*math.Exp(-12*d) + 7.5*math.Exp(-160*d) + 38*math.Exp(-1600*d)
	var r, g, b float64
	if y >= 0 {
		haze := 1 / (1 + 7*y)
		r, g, b = .13+.61*haze, .29+.49*haze, .72+.2*haze
	} else {
		// Horizon haze fades to the darker yard. A broad blue-green
		// reflection below the sun represents the water at the intake.
		haze := math.Exp(9 * y)
		water := math.Exp(-9 * (1 - (.5*x-y+.6*z)/math.Sqrt(1.61)))
		r, g, b = .12+.62*haze+.04*water, .096+.684*haze+.10*water, .067+.853*haze+.12*water
	}
	r, g, b = r+sun, g+.93*sun, b+.82*sun
	_, e := math.Frexp(max(r, g, b))
	scale := math.Ldexp(1, 8-e)
	return [4]byte{byte(r * scale), byte(g * scale), byte(b * scale), byte(128 + e)}
}

// Modern Radiance scanlines encode each channel independently. A header
// of 1..128 copies literals and 129..255 repeats the following byte.
func appendPlane(dst, src []byte) []byte {
	for len(src) > 0 {
		n := 1
		for n < min(len(src), 127) && src[n] == src[0] {
			n++
		}
		if n >= 3 {
			dst = append(dst, byte(128+n), src[0])
		} else {
			for n < min(128, len(src)) {
				if n+2 < len(src) && src[n] == src[n+1] && src[n] == src[n+2] {
					break
				}
				n++
			}
			dst = append(dst, byte(n))
			dst = append(dst, src[:n]...)
		}
		src = src[n:]
	}
	return dst
}
