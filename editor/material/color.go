package material

import (
	"math"
	"strconv"
	"strings"
)

// SRGB and Linear convert display bytes only. HDR strength and alpha
// stay separate and are never clipped by the hex field.
func SRGB(linear float32) byte {
	x := float64(min(1, max(0, linear)))
	if x <= .0031308 {
		x *= 12.92
	} else {
		x = 1.055*math.Pow(x, 1/2.4) - .055
	}
	return byte(math.Round(x * 255))
}
func Linear(v byte) float32 {
	x := float64(v) / 255
	if x <= .04045 {
		return float32(x / 12.92)
	}
	return float32(math.Pow((x+.055)/1.055, 2.4))
}
func ParseHex(text string) ([3]float32, bool) {
	text = strings.TrimPrefix(text, "#")
	n, err := strconv.ParseUint(text, 16, 24)
	if err != nil || len(text) != 6 {
		return [3]float32{}, false
	}
	return [3]float32{Linear(byte(n >> 16)), Linear(byte(n >> 8)), Linear(byte(n))}, true
}
