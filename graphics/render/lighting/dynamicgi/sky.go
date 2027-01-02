package dynamicgi

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx/ibl"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
)

// skyLighting follows the raster sky capture. The immutable cube's first
// level is incident radiance. Using its irradiance level here would convolve
// the light twice and remove directional detail before visibility testing.
type skyLighting struct {
	weather.Sky
	cube *ibl.Map
	gain float32
}

func resolveSky(p *gfx.FramePacket, enabled bool, old skyLighting) (skyLighting, error) {
	if !enabled {
		return skyLighting{}, nil
	}
	s := skyLighting{gain: p.Environment.Intensity, cube: p.Environment.IBL}
	if s.gain == 0 {
		s.gain = 1
	}
	if s.gain < 0 || !finite(s.gain) {
		return skyLighting{}, fmt.Errorf("dynamicgi: invalid environment intensity")
	}
	if s.cube != nil {
		if s.cube != old.cube {
			if err := s.cube.Validate(); err != nil {
				return skyLighting{}, fmt.Errorf("dynamicgi: %w", err)
			}
		}
		return s, nil
	}
	s.Sky = p.Environment.Sky
	if s.Sky == (weather.Sky{}) {
		c := p.Sun.Color.Mul(p.Sun.Ambient)
		s.Zenith, s.Horizon, s.Ground = c, c, c
	}
	for _, c := range [...]mgl32.Vec3{s.Zenith, s.Horizon, s.Ground} {
		if !nonnegative(c.Mul(s.gain)) {
			return skyLighting{}, fmt.Errorf("dynamicgi: invalid sky radiance")
		}
	}
	return s, nil
}

func (s skyLighting) size() uint32 {
	if s.cube == nil {
		return 0
	}
	return s.cube.Size
}

// Match shaders/env.wgsl, including the faster transition below the horizon.
func (s skyLighting) radiance(d mgl32.Vec3) mgl32.Vec3 {
	if s.cube != nil {
		return cubeRadiance(s.cube, d).Mul(s.gain)
	}
	end, t := s.Zenith, d[1]
	if t < 0 {
		end, t = s.Ground, min(-4*t, 1)
	}
	f := float32(math.Sqrt(float64(t)))
	return s.Horizon.Mul(1 - f).Add(end.Mul(f)).Mul(s.gain)
}

// The cube is validated before use. Decode its finite RGB half floats,
// discarding any negative light introduced by image filtering.
func skyHalf(b []byte) float32 {
	h := binary.LittleEndian.Uint16(b)
	if h >= 0x8000 {
		return 0
	}
	if h < 0x400 {
		return float32(h) / (1 << 24)
	}
	return math.Float32frombits((uint32(h) << 13) + (112 << 23))
}

// Inverse of face_dir in shaders/env.wgsl, with the same tie order as the GPU.
func skyFace(d mgl32.Vec3) (int, float32, float32) {
	x, y, z := d[0], d[1], d[2]
	major := max(abs(x), abs(y), abs(z))
	face, u, v := 0, -z, -y
	switch major {
	case abs(x):
		if x < 0 {
			face, u = 1, z
		}
	case abs(y):
		face, u, v = 2, x, z
		if y < 0 {
			face, v = 3, -z
		}
	default:
		face, u = 4, x
		if z < 0 {
			face, u = 5, -x
		}
	}
	return face, u / major, v / major
}

func skyDirection(face int, u, v float32) mgl32.Vec3 {
	return [6]mgl32.Vec3{{1, -v, -u}, {-1, -v, u}, {u, 1, v}, {u, -1, -v}, {u, -v, 1}, {-u, -v, -1}}[face]
}

// Fetch the adjacent face for a tap outside this one. At a cube vertex
// the missing fourth tap is the mean of the three incident texels, so
// all three footprints approach the same colour.
func skyTap(c *ibl.Map, face, i, j int) mgl32.Vec3 {
	n := int(c.Size)
	x, y := min(n-1, max(0, i)), min(n-1, max(0, j))
	if i != x && j != y {
		return skyTap(c, face, x, y).Add(skyTap(c, face, i, y)).Add(skyTap(c, face, x, j)).Mul(1.0 / 3)
	}
	if i != x || j != y {
		f, u, v := skyFace(skyDirection(face, float32(2*i+1)/float32(n)-1, float32(2*j+1)/float32(n)-1))
		face = f
		x, y = int((u+1)*.5*float32(n)), int((v+1)*.5*float32(n))
	}
	b := c.Specular[0][face][8*(x+y*n):]
	return mgl32.Vec3{skyHalf(b), skyHalf(b[2:]), skyHalf(b[4:])}
}

func cubeRadiance(c *ibl.Map, d mgl32.Vec3) mgl32.Vec3 {
	face, u, v := skyFace(d)
	u, v = (u+1)*.5*float32(c.Size)-.5, (v+1)*.5*float32(c.Size)-.5
	i, j := int(math.Floor(float64(u))), int(math.Floor(float64(v)))
	fx, fy := u-float32(i), v-float32(j)
	row := func(y int) mgl32.Vec3 {
		return skyTap(c, face, i, y).Mul(1 - fx).Add(skyTap(c, face, i+1, y).Mul(fx))
	}
	return row(j).Mul(1 - fy).Add(row(j + 1).Mul(fy))
}

// Add one texel of padding on upload. The shader still reads four taps,
// including at edges, and never branches to find a neighbouring face.
func appendProbeSky(dst []byte, c *ibl.Map) []byte {
	n := int(c.Size)
	for face, data := range c.Specular[0] {
		for y := -1; y <= n; y++ {
			for x := -1; x <= n; x++ {
				if x == 0 && y >= 0 && y < n {
					dst = append(dst, data[8*y*n:8*(y+1)*n]...)
					x = n - 1
					continue
				}
				p := skyTap(c, face, x, y)
				var b [8]byte
				for j := range 3 {
					ibl.PutF16(b[j*2:], p[j])
				}
				dst = append(dst, b[:]...)
			}
		}
	}
	return dst
}
