package render

import (
	"context"
	"encoding/binary"
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// One additional half4 per landed photon. Keep the major radius so that
// the same eight hash lookups cover the whole ellipse. Estimate moments
// on the sorted map, in a fixed order independent of Go map iteration.
func photonFootprints(ctx context.Context, grid []byte, first int, scale float32, bands, buckets uint32) error {
	const stride = (causticPhotonWords + 2) * 4
	read := binary.LittleEndian.Uint32
	offset := func(i uint32) int { return int(read(grid[4*(first+int(i)):])) * 4 }
	pos := func(p []byte) mgl32.Vec3 {
		return mgl32.Vec3{math.Float32frombits(read(p)), math.Float32frombits(read(p[4:])), math.Float32frombits(read(p[8:]))}
	}
	check := 0
	for bin := range buckets {
		band := (bin >> 3) & (bands - 1)
		end := offset(bin + 1)
		for at := offset(bin); at < end; at += stride {
			if check%1024 == 0 {
				if err := ctx.Err(); err != nil {
					return err
				}
			}
			check++
			p := grid[at:]
			origin := pos(p)
			n := photonNormal(read(p[24:]))
			u := mgl32.Vec3{n[1], -n[0], 0}
			if mgl32.Abs(n[2]) > .9 {
				u = mgl32.Vec3{n[2], 0, -n[0]}
			}
			u = u.Normalize()
			v := n.Cross(u)
			receiver := read(p[28:])
			lo := func(i int) uint32 { return uint32(int32(math.Floor(float64(origin[i]*scale - .5)))) }
			x, y, z := lo(0), lo(1), lo(2)
			var moments photonMoments
			for corner := range uint32(8) {
				key := photonBucket(x+(corner&1), y+((corner>>1)&1), z+(corner>>2), band, bands, buckets-1)
				a, b := offset(key), offset(key+1)
				// Bound the work at the brightest focus. Stratify across
				// the entire cell and compensate for the sampling fraction.
				count := (b - a) / stride
				samples := min(count, 48)
				for j := range samples {
					other := grid[a+((2*j+1)*count/(2*samples))*stride:]
					if read(other[28:]) != receiver {
						continue
					}
					d := pos(other).Sub(origin).Mul(2 * scale)
					w := 1 - d.LenSqr()
					if !(w > 0) || mgl32.Abs(d.Dot(n)) > .15 || photonNormal(read(other[24:])).Dot(n) < .85 {
						continue
					}
					moments.add(d.Dot(u), d.Dot(v), w*float32(count)/float32(samples))
				}
			}
			axis, ratio := moments.ellipse(u, v)
			putU32(p[32:], uint32(halfBits(axis[0]))|uint32(halfBits(axis[1]))<<16)
			putU32(p[36:], uint32(halfBits(axis[2]))|uint32(halfBits(ratio))<<16)
		}
	}
	return ctx.Err()
}

// Inverse of caustic_encode_normal in caustics_data.wgsl.
func photonNormal(code uint32) mgl32.Vec3 {
	x, y := float32(int16(code))/32767, float32(int16(code>>16))/32767
	n := mgl32.Vec3{x, y, 1 - mgl32.Abs(x) - mgl32.Abs(y)}
	if n[2] < 0 {
		n[0], n[1] = 1-mgl32.Abs(y), 1-mgl32.Abs(x)
		if x < 0 {
			n[0] = -n[0]
		}
		if y < 0 {
			n[1] = -n[1]
		}
	}
	return n.Normalize()
}

type photonMoments struct {
	count               int
	w, x, y, xx, xy, yy float32
}

func (m *photonMoments) add(x, y, w float32) {
	m.count++
	m.w += w
	m.x += x * w
	m.y += y * w
	m.xx += x * x * w
	m.xy += x * y * w
	m.yy += y * y * w
}

func (m photonMoments) ellipse(u, v mgl32.Vec3) (mgl32.Vec3, float32) {
	if m.count < 12 || m.w <= 0 {
		return mgl32.Vec3{}, 1
	}
	x, y := m.x/m.w, m.y/m.w
	xx, yy, xy := m.xx/m.w-x*x, m.yy/m.w-y*y, m.xy/m.w-x*y
	// Eigenvalues of the tangent covariance. Regularise nearly circular
	// or very small clusters. Limit the aspect ratio to four.
	d := float32(math.Hypot(float64(xx-yy), float64(2*xy)))
	hi, lo := (xx+yy+d)*.5, max(0, (xx+yy-d)*.5)
	ratio := min(4, float32(math.Sqrt(float64((hi+.008)/(lo+.008))))/1.5)
	if !(ratio > 1) {
		return mgl32.Vec3{}, 1
	}
	s, c := math.Sincos(.5 * math.Atan2(float64(2*xy), float64(xx-yy)))
	minor := v.Mul(float32(c)).Sub(u.Mul(float32(s)))
	return minor.Mul(float32(math.Sqrt(float64(ratio*ratio - 1)))), ratio
}
