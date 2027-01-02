package render

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

const (
	beamRecordBytes = 10 * 4
	beamSide        = 32
	beamVoxels      = beamSide * beamSide * beamSide
)

type beamVoxel struct {
	energy, toward   mgl32.Vec3
	distance, weight float32
}

// Project the last free segment of each focused path into the local
// lattice of each medium. Integrate power times path length per unit
// volume. Extinction, albedo and phase are evaluated at camera samples.
func (s *plumeState) appendBeams(ctx context.Context, grid, segments []byte, scene bool, limit uint64) ([]byte, error) {
	n := len(grid)
	size := n + len(s.drawn)*beamVoxels*16
	if uint64(size) > limit {
		return nil, fmt.Errorf("render: photon beams need %d bytes: %w", size, gfx.ErrUnsupported)
	}
	grid = append(grid, make([]byte, size-n)...)
	voxels := make([]beamVoxel, beamVoxels)
	for i := range s.drawn {
		clear(voxels)
		c := &s.drawn[i].corners
		matrix := mgl32.Mat4FromCols(c[1].Sub(c[0]).Vec4(0), c[2].Sub(c[0]).Vec4(0), c[4].Sub(c[0]).Vec4(0), c[0].Vec4(1))
		volume := mgl32.Abs(matrix.Det())
		if !(volume > 1e-12) {
			continue
		}
		to := matrix.Inv()
		scale := float32(beamVoxels/(4*math.Pi)) / volume
		if scene {
			scale *= math.Pi
		}
		for j := 0; j < len(segments); j += beamRecordBytes {
			if j%(beamRecordBytes*1024) == 0 {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
			}
			b := segments[j:]
			word := func(k int) float32 { return math.Float32frombits(binary.LittleEndian.Uint32(b[4*k:])) }
			reach := word(3)
			if !(reach > 0) {
				continue
			}
			origin := to.Mul4x1(mgl32.Vec4{word(0), word(1), word(2), 1}).Vec3()
			dir := mgl32.Vec3{word(4), word(5), word(6)}
			ray := to.Mul4x1(dir.Vec4(0)).Vec3()
			power := mgl32.Vec3{word(7), word(8), word(9)}
			depositBeam(voxels, origin, ray, dir, reach, power.Mul(scale))
		}
		for j := range voxels {
			q := &voxels[j]
			if !(q.weight > 0) {
				continue
			}
			dst := grid[n+16*(i*beamVoxels+j):]
			toward := q.toward.Mul(1 / q.weight)
			pair := func(k int, a, b float32) { putU32(dst[k:], uint32(halfBits(a))|uint32(halfBits(b))<<16) }
			pair(0, q.energy[0], q.energy[1])
			pair(4, q.energy[2], q.distance/q.weight)
			pair(8, toward[0], toward[1])
			pair(12, toward[2], 1)
		}
	}
	return grid, nil
}

func depositBeam(voxels []beamVoxel, origin, ray, dir mgl32.Vec3, reach float32, power mgl32.Vec3) {
	start, speed := float32(0), float32(0)
	for k := range 3 {
		if mgl32.Abs(ray[k]) < 1e-9 {
			if origin[k] < 0 || origin[k] > 1 {
				return
			}
			continue
		}
		a, b := -origin[k]/ray[k], (1-origin[k])/ray[k]
		start = max(start, min(a, b))
		reach = min(reach, max(a, b))
		if reach <= start {
			return
		}
		speed = max(speed, mgl32.Abs(ray[k]))
	}
	if !(speed > 0) {
		return
	}
	count := min(beamSide+1, max(1, int(math.Ceil(float64((reach-start)*speed*beamSide)))))
	step := (reach - start) / float32(count)
	energy := power.Mul(step)
	weight := mgl32.Abs(energy[0]) + mgl32.Abs(energy[1]) + mgl32.Abs(energy[2])
	for j := range count {
		distance := start + (float32(j)+.5)*step
		p := origin.Add(ray.Mul(distance)).Mul(beamSide)
		var at int
		var f mgl32.Vec3
		for k := range 3 {
			x := max(0, min(beamSide-1, p[k]-.5))
			base := min(beamSide-2, int(x))
			at += base << (5 * k)
			f[k] = x - float32(base)
		}
		for z := range 2 {
			wz := mgl32.Abs(float32(1-z) - f[2])
			for y := range 2 {
				wy := wz * mgl32.Abs(float32(1-y)-f[1])
				for x := range 2 {
					w := wy * mgl32.Abs(float32(1-x)-f[0])
					v := &voxels[at+x+beamSide*(y+beamSide*z)]
					v.energy = v.energy.Add(energy.Mul(w))
					v.toward = v.toward.Sub(dir.Mul(w * weight))
					v.distance += distance * w * weight
					v.weight += w * weight
				}
			}
		}
	}
}
