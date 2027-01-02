package vdb

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Options say how to turn a file into a volume.
type Options struct {
	// Density, Temperature and Emission name grids. An empty name takes the
	// first of the usual names that the file has, or leaves the part out.
	Density, Temperature, Emission string
	// ZUp turns a file whose Z points up, such as Blender's.
	ZUp bool
	// Scale multiplies lengths. 0 is 1.
	Scale float64
	// MaxSide is the most cells along the longest side. A finer grid is
	// averaged. 0 is 256.
	MaxSide int
	// MaxLeaves bounds the memory of each grid. 0 is a million, or 2 GB.
	MaxLeaves int
	// Warn, if set, hears of what the volume leaves out.
	Warn func(format string, args ...any)
}

var usual = [3][]string{
	{"density", "smoke", "soot", "cloud", "fog"},
	{"temperature", "temp"},
	{"flame", "flames", "fire", "burn", "emission"},
}

// source is a grid with the way into it from the volume's space.
type source struct {
	grid *Grid
	from mgl64.Mat4 // to voxels
	last *Leaf
	fine int // samples along each axis for a point
}

// Volume reads the grids of a file onto one grid of cells. It keeps the
// voxels as they are if the grids share a transform that only scales, moves
// or turns by right angles, and the grid is not too fine.
func (f *File) Volume(o Options) (*gfx.VolumeData, error) {
	if o.Scale == 0 {
		o.Scale = 1
	}
	if o.MaxSide == 0 {
		o.MaxSide = 256
	}
	if o.MaxLeaves == 0 {
		o.MaxLeaves = 1 << 20
	}
	if !(o.Scale > 0) || math.IsInf(o.Scale, 0) || o.MaxSide < 8 || o.MaxSide > 1024 {
		return nil, errors.New("vdb: scale must be positive and max_side 8 to 1024")
	}
	var parts [3]*source
	found := false
	for i, name := range [3]string{o.Density, o.Temperature, o.Emission} {
		if name == "" {
			name = f.first(usual[i])
		}
		if name == "" {
			continue
		}
		g, err := f.Float(name, o.MaxLeaves)
		if err != nil {
			return nil, err
		}
		if g.Class == "level set" {
			return nil, fmt.Errorf("%w: grid %q is a level set; convert it to a fog volume", ErrUnsupported, name)
		}
		if g.Background != 0 {
			return nil, fmt.Errorf("%w: grid %q fills all space with %g", ErrUnsupported, name, g.Background)
		}
		if g.Repaired > 0 && o.Warn != nil {
			o.Warn("grid %q has %d values that are not finite; they are read as 0", name, g.Repaired)
		}
		parts[i] = &source{grid: g}
		found = true
	}
	if !found {
		var names []string
		for _, g := range f.Grids {
			names = append(names, fmt.Sprintf("%q", g.Name))
		}
		return nil, fmt.Errorf("vdb: none of the grids has a usual name; name one of %s in the settings", strings.Join(names, ", "))
	}

	world := mgl64.Scale3D(o.Scale, o.Scale, o.Scale)
	if o.ZUp {
		world = world.Mul4(mgl64.HomogRotate3DX(-math.Pi / 2))
	}
	lo, hi := mgl64.Vec3{math.Inf(1), math.Inf(1), math.Inf(1)}, mgl64.Vec3{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	var step mgl64.Vec3
	for _, s := range parts {
		if s == nil {
			continue
		}
		to := world.Mul4(s.grid.Transform)
		s.from = to.Inv()
		size := voxel(to)
		if step == (mgl64.Vec3{}) || size[0]*size[1]*size[2] < .999*step[0]*step[1]*step[2] {
			step = size
		}
		var most float32
		for i := range s.grid.Tiles {
			most = max(most, s.grid.Tiles[i].Value)
		}
		for i := range s.grid.Leaves {
			most = max(most, slices.Max(s.grid.Leaves[i].Values[:]))
		}
		a, b, ok := s.grid.Bounds(most / 1000)
		if !ok {
			continue
		}
		for c := range 8 {
			var p mgl64.Vec3
			for k := range 3 {
				p[k] = float64(a[k])
				if c>>k&1 != 0 {
					p[k] = float64(b[k])
				}
			}
			p = mgl64.TransformCoordinate(p, to)
			for k := range 3 {
				lo[k], hi[k] = min(lo[k], p[k]), max(hi[k], p[k])
			}
		}
	}
	if math.IsInf(lo[0], 0) {
		// Nothing burns yet: the first frames of many simulations.
		return gfx.NewVolumeData("vdb", [3]uint32{1, 1, 1}, mgl32.Vec3{}, mgl32.Vec3{1, 1, 1}, func([3]uint32, *[gfx.VolumeBrickPoints]gfx.VolumePoint) bool { return false })
	}
	// A cell more on every side, so that the values reach zero in the box.
	coarser := 1.
	var bricks [3]uint32
	var first mgl64.Vec3 // in steps, from a point that all frames share
	for {
		over := 0.
		for k := range 3 {
			s := step[k] * coarser
			first[k] = math.Floor(lo[k]/s+1e-4) - 1
			cells := math.Ceil(hi[k]/s-1e-4) + 1 - first[k]
			over = max(over, cells/float64(o.MaxSide))
			bricks[k] = uint32(min(max(1, math.Ceil(cells/gfx.VolumeBrick)), 1<<16))
		}
		if over <= 1 {
			break
		}
		coarser = math.Ceil(coarser * max(over, 1.01)) // whole, so that frames of a sequence agree
	}
	step = step.Mul(coarser)
	var from, to mgl32.Vec3
	for k := range 3 {
		from[k] = float32(first[k] * step[k])
		to[k] = float32((first[k] + float64(bricks[k]*gfx.VolumeBrick)) * step[k])
	}
	for _, s := range parts {
		if s == nil {
			continue
		}
		size := voxel(s.from.Inv())
		s.fine = 1
		for k := range 3 {
			s.fine = max(s.fine, min(4, int(math.Ceil(step[k]/size[k]-.01))))
		}
	}
	return gfx.NewVolumeData("vdb", bricks, from, to, func(b [3]uint32, points *[gfx.VolumeBrickPoints]gfx.VolumePoint) bool {
		var corner mgl64.Vec3
		for k := range 3 {
			corner[k] = (first[k] + float64(b[k]*gfx.VolumeBrick)) * step[k]
		}
		some := false
		for part, s := range parts {
			if s == nil || !s.touches(corner, step) {
				continue
			}
			some = true
			const n = gfx.VolumeBrick + 1
			for i := range points {
				v := s.point(mgl64.Vec3{corner[0] + float64(i%n)*step[0], corner[1] + float64(i/n%n)*step[1], corner[2] + float64(i/(n*n))*step[2]}, step)
				switch part {
				case 0:
					points[i].Density = v
				case 1:
					points[i].Temperature = v
				case 2:
					points[i].Emission = v
				}
			}
		}
		return some
	})
}

func (f *File) first(names []string) string {
	for _, n := range names {
		for _, g := range f.Grids {
			if g.Name == n && g.Type == floatTree {
				return n
			}
		}
	}
	return ""
}

// voxel returns the size of a voxel along the axes that m maps to. Where the
// axes do not line up, it is the shortest side for all three.
func voxel(m mgl64.Mat4) mgl64.Vec3 {
	var out mgl64.Vec3
	small := math.Inf(1)
	straight := true
	for c := range 3 {
		v := m.Col(c).Vec3()
		l := v.Len()
		small = min(small, l)
		main := 0
		for k := range 3 {
			if math.Abs(v[k]) > math.Abs(v[main]) {
				main = k
			}
		}
		if math.Abs(v[main]) < .999999*l {
			straight = false
		}
		out[main] = l
	}
	if !straight || out[0]*out[1]*out[2] == 0 {
		return mgl64.Vec3{small, small, small}
	}
	return out
}

// touches reports whether a brick may hold something.
func (s *source) touches(corner, step mgl64.Vec3) bool {
	lo, hi := [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)}, [3]float64{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	for c := range 8 {
		p := corner
		for k := range 3 {
			p[k] -= step[k]
			if c>>k&1 != 0 {
				p[k] += (gfx.VolumeBrick + 2) * step[k]
			}
		}
		p = mgl64.TransformCoordinate(p, s.from)
		for k := range 3 {
			lo[k], hi[k] = min(lo[k], p[k]), max(hi[k], p[k])
		}
	}
	var a, b [3]int32
	n := 1.
	for k := range 3 {
		a[k] = int32(math.Floor(min(max(lo[k], -1<<25), 1<<25))) &^ 7
		b[k] = int32(math.Ceil(min(max(hi[k], -1<<25), 1<<25)))
		n *= float64((b[k]-a[k])/8 + 1)
	}
	if n > 4096 {
		return true
	}
	for x := a[0]; x <= b[0]; x += 8 {
		for y := a[1]; y <= b[1]; y += 8 {
			for z := a[2]; z <= b[2]; z += 8 {
				if _, ok := s.grid.leaves[[3]int32{x, y, z}]; ok || s.grid.At(x, y, z) != 0 {
					return true
				}
			}
		}
	}
	return false
}

// point is the value around a point of the volume.
func (s *source) point(p, step mgl64.Vec3) float32 {
	if s.fine == 1 {
		return s.sample(mgl64.TransformCoordinate(p, s.from))
	}
	var sum float32
	n := s.fine
	for i := range n * n * n {
		q := p
		for k, j := range [3]int{i % n, i / n % n, i / (n * n)} {
			q[k] += ((float64(j)+.5)/float64(n) - .5) * step[k]
		}
		sum += s.sample(mgl64.TransformCoordinate(q, s.from))
	}
	return sum / float32(n*n*n)
}

// sample blends the eight voxels around a point.
func (s *source) sample(p mgl64.Vec3) float32 {
	var base [3]int32
	var f [3]float32
	for k := range 3 {
		w := math.Floor(p[k] + 1e-4)
		base[k] = int32(min(max(w, -1<<25), 1<<25))
		if t := p[k] - w; t > 1e-4 {
			f[k] = float32(t)
		}
	}
	var sum float32
	for c := range int32(8) {
		w := float32(1)
		at := base
		for k := range 3 {
			if c>>k&1 != 0 {
				at[k]++
				w *= f[k]
			} else {
				w *= 1 - f[k]
			}
		}
		if w > 0 {
			sum += w * s.voxel(at)
		}
	}
	return sum
}

func (s *source) voxel(p [3]int32) float32 {
	o := [3]int32{p[0] &^ 7, p[1] &^ 7, p[2] &^ 7}
	if s.last == nil || s.last.Origin != o {
		i, ok := s.grid.leaves[o]
		if !ok {
			return s.grid.At(p[0], p[1], p[2])
		}
		s.last = &s.grid.Leaves[i]
	}
	return s.last.Values[(p[0]&7)<<6|(p[1]&7)<<3|p[2]&7]
}
