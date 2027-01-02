package ibl

import "math"

// BRDFTable computes the split-sum BRDF table of image-based lighting
// (Karis 2013) on the CPU: for N·V along x and roughness along y, the
// scale (R) and bias (G) applied to F0. RGBA16Float, size by size.
func BRDFTable(size int) []byte {
	const samples = 128
	out := make([]byte, size*size*8)
	for y := range size {
		rough := (float64(y) + 0.5) / float64(size)
		a := rough * rough
		for x := range size {
			nv := max((float64(x)+0.5)/float64(size), 1e-3)
			vx, vz := math.Sqrt(1-nv*nv), nv
			var sa, sb float64
			for i := range samples {
				u1 := (float64(i) + 0.5) / samples
				u2 := radicalInverse(uint32(i))
				phi := 2 * math.Pi * u1
				cosT := math.Sqrt((1 - u2) / (1 + (a*a-1)*u2))
				sinT := math.Sqrt(1 - cosT*cosT)
				hx, hy, hz := sinT*math.Cos(phi), sinT*math.Sin(phi), cosT
				vh := vx*hx + vz*hz
				lz := 2*vh*hz - vz
				_ = hy
				if lz <= 0 {
					continue
				}
				nh := hz
				// Height-correlated Smith visibility, as pbr.wgsl.
				a2 := a * a
				gv := lz * math.Sqrt(nv*nv*(1-a2)+a2)
				gl := nv * math.Sqrt(lz*lz*(1-a2)+a2)
				vis := 0.5 / (gv + gl)
				g := vis * 4 * lz * vh / nh
				fc := math.Pow(1-vh, 5)
				sa += (1 - fc) * g
				sb += fc * g
			}
			o := (y*size + x) * 8
			PutF16(out[o:], float32(sa/samples))
			PutF16(out[o+2:], float32(sb/samples))
			PutF16(out[o+4:], 0)
			PutF16(out[o+6:], 1)
		}
	}
	return out
}

func radicalInverse(i uint32) float64 {
	i = (i << 16) | (i >> 16)
	i = ((i & 0x55555555) << 1) | ((i & 0xAAAAAAAA) >> 1)
	i = ((i & 0x33333333) << 2) | ((i & 0xCCCCCCCC) >> 2)
	i = ((i & 0x0F0F0F0F) << 4) | ((i & 0xF0F0F0F0) >> 4)
	i = ((i & 0x00FF00FF) << 8) | ((i & 0xFF00FF00) >> 8)
	return float64(i) * 2.3283064365386963e-10
}

// PutF16 writes v as an IEEE half float, rounding to nearest even.
func PutF16(b []byte, v float32) {
	h := F16(v)
	b[0], b[1] = byte(h), byte(h>>8)
}

// F16 rounds v to the nearest IEEE 754 binary16 value, ties to even.
func F16(v float32) uint16 {
	bits := math.Float32bits(v)
	sign := uint16(bits>>16) & 0x8000
	exp := int(bits>>23&0xff) - 127 + 15
	mant := bits & 0x7fffff
	switch {
	case bits&0x7fffffff == 0:
		return sign
	case exp >= 31: // overflow, infinity and NaN
		if bits&0x7f800000 == 0x7f800000 && mant != 0 {
			return sign | 0x7e00
		}
		return sign | 0x7c00
	case exp <= 0: // subnormal or zero
		if exp < -10 {
			return sign
		}
		mant |= 0x800000
		shift := uint(14 - exp)
		h := uint16(mant >> shift)
		if rem := mant & (1<<shift - 1); rem > 1<<(shift-1) || (rem == 1<<(shift-1) && h&1 != 0) {
			h++
		}
		return sign | h
	}
	h := sign | uint16(exp)<<10 | uint16(mant>>13)
	if rem := mant & 0x1fff; rem > 0x1000 || (rem == 0x1000 && h&1 != 0) {
		h++ // may carry into the exponent, which is correct
	}
	return h
}
