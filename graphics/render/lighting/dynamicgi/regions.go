package dynamicgi

import (
	"encoding/binary"
	"fmt"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Region describes one regular grid in a shared probe buffer. Supply the
// finest regions first so the receiver can fade to coarser coverage.
type Region struct {
	Min, Max mgl32.Vec3
	Res      [3]int
}

func (r Region) count() int { return r.Res[0] * r.Res[1] * r.Res[2] }

const regionBytes = 48

// NewRegionScene shares geometry, acceleration structures and a single
// update queue across all regions. For multiple grids, Volume is a flat
// array in region order. ComputeFiltered requires AppendRegions after
// the per-probe storage. Single grids keep the regular volume layout.
func NewRegionScene(regions []Region, rays, bounces int) (*Scene, error) {
	if len(regions) == 0 {
		return nil, fmt.Errorf("dynamicgi: empty region list")
	}
	r := regions[0]
	v := gfx.IrradianceVolume{Min: r.Min, Max: r.Max, Res: r.Res}
	if len(regions) == 1 {
		return NewScene(v, rays, bounces)
	}
	total := 0
	for _, box := range regions {
		n := 1
		for axis, res := range box.Res {
			span := box.Max[axis] - box.Min[axis]
			if !finite(span) || span < 0 || span == 0 && res > 1 || res < 1 || res > gfx.MaxIrradianceProbes/n {
				return nil, fmt.Errorf("dynamicgi: invalid probe region")
			}
			v.Min[axis] = min(v.Min[axis], box.Min[axis])
			v.Max[axis] = max(v.Max[axis], box.Max[axis])
			n *= res
		}
		total += n
		if total > gfx.MaxIrradianceProbes {
			return nil, fmt.Errorf("dynamicgi: regions exceed %d probes", gfx.MaxIrradianceProbes)
		}
	}
	v.Res = [3]int{total, 1, 1}
	if v.Max[0] == v.Min[0] {
		v.Max[0] = v.Min[0] + 1
	}
	s, err := NewScene(v, rays, bounces)
	if err != nil {
		return nil, err
	}
	s.grid.regions = slices.Clone(regions)
	return s, nil
}

// AppendRegions writes the table consumed by probe tracing and lighting.
// The offsets are probe indices, independent of the coefficient layout.
func (s *Scene) AppendRegions(dst []byte) []byte {
	first := 0
	for _, r := range s.grid.regions {
		for _, v := range [...]mgl32.Vec4{r.Min.Vec4(float32(first)), r.Max.Vec4(float32(r.count())), {float32(r.Res[0]), float32(r.Res[1]), float32(r.Res[2]), float32(first + r.count())}} {
			for _, x := range v {
				dst = binary.LittleEndian.AppendUint32(dst, math.Float32bits(x))
			}
		}
		first += r.count()
	}
	return dst
}

func (g *Grid) local(k int) (gfx.IrradianceVolume, int) {
	for _, r := range g.regions {
		if k < r.count() {
			return gfx.IrradianceVolume{Min: r.Min, Max: r.Max, Res: r.Res}, k
		}
		k -= r.count()
	}
	return *g.current, k
}

// ProbePosition locates a flat probe index in its own region.
func (s *Scene) ProbePosition(k int) mgl32.Vec3 {
	v, i := s.grid.local(k)
	return probe(&v, i)
}

// Interleave regions at the start of a new scene. A second camera
// should see updates in the first frame even on a small budget.
func (q *probeQueue) initGrid(g *Grid) {
	if len(q.order) == len(g.base) {
		return
	}
	q.init(len(g.base))
	if len(g.regions) == 0 {
		return
	}
	used := 0
	for j := 0; used < len(q.order); j++ {
		start := 0
		for _, r := range g.regions {
			if j < r.count() {
				q.order[used] = uint32(start + j)
				used++
			}
			start += r.count()
		}
	}
}
