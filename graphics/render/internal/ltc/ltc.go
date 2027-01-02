// Package ltc fits and packs the area light lookup tables.
package ltc

import (
	"encoding/base64"
)

// Size is the side of the LTC tables of the area lights (pbr.wgsl): 64
// roughnesses by 64 view angles, the angle's cosine as 1 - x*x.
const Size = 64

// Data returns ltcTable decoded: six half floats per cell.
func Data() []byte {
	b, err := base64.StdEncoding.DecodeString(ltcTable)
	if err != nil || len(b) != Size*Size*12 {
		panic("render: ltc_table.go is damaged")
	}
	return b
}

// Cells returns the LTC table as the lit shaders read it, a storage
// buffer of one vec4<u32> per cell, rows by view angle: the half floats
// m00, m02, m20, m22 of the inverse matrix (over m11), then the GGX lobe's
// norm and its Fresnel part, then padding. A buffer rather than a texture
// keeps the lit shaders within 16 sampled textures with surface decals.
func Cells() []byte {
	src := Data()
	out := make([]byte, Size*Size*16)
	for i := range Size * Size {
		copy(out[i*16:i*16+12], src[i*12:])
	}
	return out
}
