package gfx

import (
	"errors"
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// VolumeID names smoke, fire or a cloud that a renderer holds.
type VolumeID uint64

const (
	// VolumeBrick is the side of a brick of a [VolumeData], in cells.
	VolumeBrick = 8
	// VolumeBrickPoints is the number of values in a brick: 9 a side, so
	// that a brick can be sampled without its neighbours.
	VolumeBrickPoints = (VolumeBrick + 1) * (VolumeBrick + 1) * (VolumeBrick + 1)
	// MaxVolumes is the most [Volume]s a frame draws. Those past it are
	// left out and counted in [VolumeStats].
	MaxVolumes = 16

	maxVolumeSide   = 256     // bricks
	maxVolumeBricks = 1 << 22 // in the box
)

// VolumeData is a sparse grid of density, temperature and emission, whose
// values sit at the corners of its cells. Bricks without any are not stored.
type VolumeData struct {
	Label    string
	Bricks   [3]uint32  // along each axis
	Min, Max mgl32.Vec3 // corners of the box, in the volume's own space
	// Index has a word for each brick of the box, X fastest: 0 for an empty
	// one, or 1 and up for its place in Points.
	Index []uint32
	// Points holds VolumeBrickPoints packed values for each stored brick, X
	// fastest: density in the low 16 bits, then temperature and emission in
	// 8 each.
	Points []uint32
	// Density, Temperature and Emission are what the highest code stands for.
	Density, Temperature, Emission float32
}

// VolumePoint is the value at one point of a volume.
type VolumePoint struct{ Density, Temperature, Emission float32 }

// NewVolumeData packs a volume. fill sets the points of the brick at b, X
// fastest, and returns false for an empty one. Points on the face between
// two bricks belong to both, and fill must give them the same value.
func NewVolumeData(label string, bricks [3]uint32, lo, hi mgl32.Vec3, fill func(b [3]uint32, points *[VolumeBrickPoints]VolumePoint) bool) (*VolumeData, error) {
	d := &VolumeData{Label: label, Bricks: bricks, Min: lo, Max: hi}
	if err := d.box(); err != nil {
		return nil, err
	}
	d.Index = make([]uint32, bricks[0]*bricks[1]*bricks[2])
	var stored [][VolumeBrickPoints]VolumePoint
	var most VolumePoint
	i := 0
	for z := range bricks[2] {
		for y := range bricks[1] {
			for x := range bricks[0] {
				var p [VolumeBrickPoints]VolumePoint
				if fill([3]uint32{x, y, z}, &p) {
					some := false
					for k := range p {
						v := &p[k]
						for _, f := range []struct{ v, most *float32 }{{&v.Density, &most.Density}, {&v.Temperature, &most.Temperature}, {&v.Emission, &most.Emission}} {
							if !(*f.v >= 0) || math.IsInf(float64(*f.v), 0) {
								*f.v = 0 // grids hold small negative values around an edge
							}
							*f.most = max(*f.most, *f.v)
							some = some || *f.v > 0
						}
					}
					if some {
						stored = append(stored, p)
						d.Index[i] = uint32(len(stored))
					}
				}
				i++
			}
		}
	}
	d.Density, d.Temperature, d.Emission = most.Density, most.Temperature, most.Emission
	code := func(v, most, full float32) uint32 {
		if most <= 0 {
			return 0
		}
		return uint32(v/most*full + .5)
	}
	d.Points = make([]uint32, 0, len(stored)*VolumeBrickPoints)
	for i := range stored {
		for _, v := range stored[i] {
			d.Points = append(d.Points, code(v.Density, most.Density, 65535)|code(v.Temperature, most.Temperature, 255)<<16|code(v.Emission, most.Emission, 255)<<24)
		}
	}
	return d, nil
}

func (d *VolumeData) box() error {
	n := uint64(1)
	for i, b := range d.Bricks {
		if b == 0 || b > maxVolumeSide {
			return fmt.Errorf("gfx: a volume has 1 to %d bricks along each axis, not %d", maxVolumeSide, b)
		}
		n *= uint64(b)
		if !(d.Max[i] > d.Min[i]) || math.IsInf(float64(d.Max[i]-d.Min[i]), 0) {
			return errors.New("gfx: a volume's box is empty")
		}
	}
	if n > maxVolumeBricks {
		return fmt.Errorf("gfx: a volume of %d bricks; at most %d", n, maxVolumeBricks)
	}
	return nil
}

// Validate checks data that did not come from NewVolumeData.
func (d *VolumeData) Validate() error {
	if err := d.box(); err != nil {
		return err
	}
	if len(d.Index) != int(d.Bricks[0]*d.Bricks[1]*d.Bricks[2]) || len(d.Points)%VolumeBrickPoints != 0 {
		return errors.New("gfx: a volume's index or points have the wrong length")
	}
	n := uint32(len(d.Points) / VolumeBrickPoints)
	for _, b := range d.Index {
		if b > n {
			return fmt.Errorf("gfx: a volume names brick %d of %d", b, n)
		}
	}
	for _, v := range []float32{d.Density, d.Temperature, d.Emission} {
		if !(v >= 0) || math.IsInf(float64(v), 0) {
			return errors.New("gfx: a volume's range is not a number")
		}
	}
	return nil
}

// At returns the value at a point of the grid, for tests and tools.
func (d *VolumeData) At(x, y, z uint32) VolumePoint {
	p, b, l := [3]uint32{x, y, z}, [3]uint32{}, [3]uint32{}
	for i := range p {
		if p[i] > d.Bricks[i]*VolumeBrick {
			return VolumePoint{}
		}
		b[i] = min(p[i]/VolumeBrick, d.Bricks[i]-1)
		l[i] = p[i] - b[i]*VolumeBrick
	}
	brick := d.Index[b[0]+d.Bricks[0]*(b[1]+d.Bricks[1]*b[2])]
	if brick == 0 {
		return VolumePoint{}
	}
	const n = VolumeBrick + 1
	v := d.Points[(brick-1)*VolumeBrickPoints+l[0]+n*(l[1]+n*l[2])]
	return VolumePoint{float32(v&0xffff) / 65535 * d.Density, float32(v>>16&0xff) / 255 * d.Temperature, float32(v>>24) / 255 * d.Emission}
}

// Volume draws a volume: smoke, fire, steam, a cloud. It takes light and
// shadow from the sun, the sky and the nearest local lights, shades other
// volumes and the scene, and glows. Volumes may overlap each other and
// transparent surfaces, and the camera may be inside.
type Volume struct {
	Volume    VolumeID
	Transform mgl32.Mat4 // from the volume's own space to packet coordinates
	// Density is how much light a density of 1 takes from a ray over a
	// metre, as an extinction coefficient. 0 is 1.
	Density float32
	// Albedo is the share of that light it scatters: near 1 for steam, .2
	// for soot. The zero vector is .8.
	Albedo mgl32.Vec3
	// Anisotropy is how much it scatters forward, from -.9 to .9.
	Anisotropy float32
	// Emission is the light that a metre of emission 1 gives off.
	Emission mgl32.Vec3
	// Kelvin is the heat in kelvins of a temperature of 1, and Glow the
	// light a metre at 1500 K gives off. Hotter is whiter and brighter.
	Kelvin, Glow float32
}

// VolumeStats count the volumes of the last frame.
type VolumeStats struct {
	Drawn    int    // summed over views
	Overflow int    // left out because the packet had more than [MaxVolumes]
	Bytes    uint64 // of GPU memory that volumes and smoke hold
}

// Volumes is what a renderer that draws volumes adds to [Renderer].
type Volumes interface {
	// CreateVolume uploads a volume. An [ErrUnsupported] error means the
	// device cannot draw volumes.
	CreateVolume(*VolumeData) (VolumeID, error)
	// UpdateVolume replaces what a volume holds, as for the next frame of a
	// sequence.
	UpdateVolume(VolumeID, *VolumeData) error
	DestroyVolume(VolumeID) error
}
