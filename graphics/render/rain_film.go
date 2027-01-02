package render

import (
	"errors"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// RainFilm is a persistent water film on a planar material, in UV space.
// The two world-space axes supplied to Step point along increasing U,V.
// Size is in metres. Depth and evaporation use millimetres.
type RainFilm struct {
	size       mgl32.Vec2
	w, h       int
	depth, tmp []float32
	rgba       []byte
}

func NewRainFilm(size mgl32.Vec2, width, height int) (*RainFilm, error) {
	if !(min(size[0], size[1]) >= .05 && max(size[0], size[1]) <= 100 && min(width, height) >= 4 && max(width, height) <= 1024) {
		return nil, errors.New("render: invalid rain film")
	}
	return &RainFilm{size, width, height, make([]float32, width*height), make([]float32, width*height), make([]byte, 4*width*height)}, nil
}

// Drop splats millilitres at UV. Water from different drops shares a
// single thickness field and moves faster once it accumulates.
func (s *RainFilm) Drop(uv mgl32.Vec2, ml float32) error {
	if !(min(uv[0], uv[1]) >= 0 && max(uv[0], uv[1]) <= 1 && ml >= 0 && ml <= 1000) {
		return errors.New("render: invalid rain film deposit")
	}
	x, y := uv[0]*float32(s.w-1), uv[1]*float32(s.h-1)
	i, j := min(s.w-2, int(x)), min(s.h-2, int(y))
	a, b := x-float32(i), y-float32(j)
	mm := ml * .001 * float32((s.w-1)*(s.h-1)) / (s.size[0] * s.size[1])
	for k, w := range [4]float32{(1 - a) * (1 - b), a * (1 - b), (1 - a) * b, a * b} {
		s.depth[(j+k/2)*s.w+i+k%2] += mm * w
	}
	return nil
}

// Step projects gravity onto the current panel. The pinning depth increases
// with roughness. Excess flows between neighbour cells with a Courant limit.
func (s *RainFilm) Step(dt float32, u, v mgl32.Vec3, roughness, evaporation float32) error {
	if !(dt >= 0 && dt <= 1 && roughness >= 0 && roughness <= 1 && evaporation >= 0 && evaporation <= 100 && mgl32.Abs(u.Dot(v)) < .001 && mgl32.Abs(u.LenSqr()-1) < .001 && mgl32.Abs(v.LenSqr()-1) < .001) {
		return errors.New("render: invalid rain film tick")
	}
	rate := mgl32.Vec2{-u[1] * float32(s.w-1) / s.size[0], -v[1] * float32(s.h-1) / s.size[1]}
	pin := .008 + .07*roughness
	speed := .42 * (1 - .85*roughness)
	for dt > 0 {
		step := min(dt, .85/max(.01, speed*(mgl32.Abs(rate[0])+mgl32.Abs(rate[1]))))
		clear(s.tmp)
		for i, height := range s.depth {
			d := max(0, height-evaporation*step)
			if d == 0 {
				continue
			}
			mobile := max(0, d-pin)
			amount := mobile * min(1, mobile*4) * speed * step
			for k, stride := range [2]int{1, s.w} {
				if rate[k] == 0 {
					continue
				}
				if rate[k] < 0 {
					stride = -stride
				}
				out := amount * mgl32.Abs(rate[k])
				d -= out
				j := i + stride
				if j >= 0 && j < len(s.tmp) && (k == 1 || j/s.w == i/s.w) {
					s.tmp[j] += out
				}
			}
			s.tmp[i] += d
		}
		s.depth, s.tmp = s.tmp, s.depth
		dt -= step
	}
	return nil
}

// NormalTexture creates a linear dynamic texture for MaterialTextures.Normal.
// Destroy it like any other uploaded texture.
func (s *RainFilm) NormalTexture(r *Renderer) (gfx.TextureID, error) {
	id, err := r.createLive("rain.streaks", uint32(s.w), uint32(s.h), false, gfx.FormatRGBA8Unorm)
	if err == nil {
		if err = s.Upload(r, id); err != nil {
			_ = r.DestroyTexture(id)
			return 0, err
		}
	}
	return id, err
}

// Upload writes a tangent-space normal map with +Y against V. Mips update before the next draw.
func (s *RainFilm) Upload(r *Renderer, id gfx.TextureID) error {
	sample := func(x, y int) float32 { return s.depth[min(s.h-1, max(0, y))*s.w+min(s.w-1, max(0, x))] }
	for i := range s.depth {
		x, y := i%s.w, i/s.w
		dx := (sample(x-1, y) - sample(x+1, y)) * .0005 * float32(s.w-1) / s.size[0]
		dy := (sample(x, y+1) - sample(x, y-1)) * .0005 * float32(s.h-1) / s.size[1]
		scale := 127.5 / float32(math.Sqrt(float64(1+dx*dx+dy*dy)))
		b := s.rgba[4*i:]
		b[0], b[1], b[2], b[3] = byte(128+scale*dx), byte(128+scale*dy), byte(128+scale), 255
	}
	return r.WriteDynamicTexture(id, s.rgba)
}
