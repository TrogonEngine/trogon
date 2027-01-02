package dynamicgi

import (
	_ "embed"
	"encoding/binary"
	"fmt"
	"math"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

//go:embed carry.wgsl
var carryShader string

// Unlit in the fourth word of a filtered probe's second history row marks one
// without any light yet. The receiver leaves its share to the environment.
const Unlit = -1

// UnlitOffset is where that word is in a filtered buffer of n probes.
func UnlitOffset(n, probe int) int { return 48*(n+probe) + 28 }

// Move replaces the scene's grids and starts a new sweep. The geometry, its
// tree and the pipelines stay. Volume returns another volume afterwards, and
// the next ComputeFiltered needs a buffer laid out for it.
func (s *Scene) Move(regions []Region) error {
	next, err := NewRegionScene(regions, len(s.grid.dirs), s.bounces)
	if err != nil {
		return err
	}
	s.grid = next.grid
	if c := s.gpu; c != nil {
		c.queue = probeQueue{}
		c.dirsDirty, c.baseDirty = true, true
		c.affected = dependencies{}
	}
	s.restartProbes()
	return nil
}

const (
	carryHeader = 8
	carryExact  = 1 << 31
)

// carryPlan finds each new probe's source among the old ones: the probe at the
// same place, else the nearest one of the finest grid around it. A probe
// outside all old grids takes the closest one, unless it has authored light
// or is so far away that the light there says nothing.
func carryPlan(dst []uint32, old, now []Region, authored bool) []uint32 {
	for _, r := range now {
		v := gfx.IrradianceVolume{Min: r.Min, Max: r.Max, Res: r.Res}
		cell := r.cell()
		for i := range r.count() {
			at := probe(&v, i)
			var inside, near uint32
			nearest := float32(math.MaxFloat32)
			first := 0
			for _, o := range old {
				index, stride := 0, 1
				step := o.cell()
				same := true
				var away, longest float32
				for axis, n := range o.Res {
					k := 0
					if n > 1 {
						k = min(n-1, max(0, int(math.Round(float64((at[axis]-o.Min[axis])/step[axis])))))
					}
					place := o.Min[axis] + float32(float32(k)*step[axis])
					if n == 1 {
						place = (o.Min[axis] + o.Max[axis]) / 2
					}
					slack := float32(1e-3) * max(step[axis], 1e-3)
					same = same && abs(step[axis]-cell[axis]) <= slack && abs(place-at[axis]) <= slack
					away = max(away, o.Min[axis]-at[axis]-slack, at[axis]-o.Max[axis]-slack)
					longest = max(longest, o.Max[axis]-o.Min[axis])
					index += k * stride
					stride *= n
				}
				word := uint32(first+index) + 1
				first += o.count()
				if same {
					inside = word | carryExact
					break
				}
				if away <= 0 && inside == 0 {
					inside = word
				}
				if away < nearest && away <= longest/2 {
					nearest, near = away, word
				}
			}
			if inside == 0 && !authored {
				inside = near
			}
			dst = append(dst, inside)
		}
	}
	return dst
}

func (r Region) cell() (step [3]float32) {
	for axis, n := range r.Res {
		step[axis] = (r.Max[axis] - r.Min[axis]) / float32(max(n-1, 1))
	}
	return step
}

// Carry fills the new grids with the light the old ones hold in from, so that
// a moved grid does not go dark until its probes are visited. Call it between
// the upload of to, whose layout is that of now, and ComputeFiltered. Both
// buffers must have been made for the same src. With authored, probes outside
// the old grids keep what was uploaded. The caller releases what is returned
// once the submission has passed.
func (s *Scene) Carry(from, to gfx.BufferID, old, now []Region, src Sources, authored bool) (idx gfx.SubmissionIndex, used []gfx.Resource, err error) {
	c := s.gpu
	total := func(regions []Region) (n, extra uint32) {
		for _, r := range regions {
			n += uint32(r.count())
		}
		extra = 7 * n
		if len(regions) > 1 {
			extra += 3 * uint32(len(regions))
		}
		return n, extra
	}
	before, oldExtra := total(old)
	count, extra := total(now)
	if c == nil || before == 0 || int(count) != len(s.grid.base) {
		return 0, nil, fmt.Errorf("dynamicgi: carried grids do not match the scene")
	}
	words := make([]uint32, carryHeader, carryHeader+int(count))
	copy(words, []uint32{before, count, oldExtra, extra})
	if src.Quadratic {
		words[4] = 1
	}
	words = carryPlan(words, old, now, authored)
	data := make([]byte, 0, 4*len(words))
	for _, w := range words {
		data = binary.LittleEndian.AppendUint32(data, w)
	}
	if err := c.initCarry(); err != nil {
		return 0, nil, err
	}
	plan, err := c.dev.CreateBuffer(&gfx.BufferDesc{Label: "dynamicgi.carry", Size: uint64(len(data)), Usage: gfx.BufferStorage | gfx.BufferCopyDst, Tag: gfx.MemMesh})
	if err != nil {
		return 0, nil, err
	}
	used = append(used, plan.Resource())
	if err := c.dev.WriteBuffer(plan, 0, data); err != nil {
		return 0, used, err
	}
	group, err := c.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "dynamicgi.carry", Layout: c.carryLayout, Entries: []gfx.BindGroupEntry{
		{Binding: 0, Buffer: plan}, {Binding: 1, Buffer: from}, {Binding: 2, Buffer: to},
	}})
	if err != nil {
		return 0, used, err
	}
	used = append(used, group.Resource())
	var cmd gfx.CommandList
	cmd.BeginCompute()
	cmd.SetPipeline(c.carryPipe)
	cmd.SetBindGroup(0, group)
	cmd.Dispatch((count+63)/64, 1, 1)
	cmd.EndPass()
	idx, err = c.dev.Submit(&cmd)
	return idx, used, err
}

func (c *compute) initCarry() error {
	if c.carryPipe != 0 {
		return nil
	}
	shader, err := c.dev.CreateShader(&gfx.ShaderDesc{Label: "dynamicgi.carry", WGSL: carryShader})
	if err != nil {
		return err
	}
	defer c.dev.Release(shader.Resource())
	if c.carryLayout == 0 {
		if c.carryLayout, err = c.dev.CreateBindGroupLayout(&gfx.BindGroupLayoutDesc{Label: "dynamicgi.carry", Entries: []gfx.BindingLayout{
			{Binding: 0, Visibility: gfx.StageCompute, Type: gfx.BindingReadOnlyStorageBuffer},
			{Binding: 1, Visibility: gfx.StageCompute, Type: gfx.BindingReadOnlyStorageBuffer},
			{Binding: 2, Visibility: gfx.StageCompute, Type: gfx.BindingStorageBuffer},
		}}); err != nil {
			return err
		}
	}
	c.carryPipe, err = c.dev.CreateComputePipeline(&gfx.ComputePipelineDesc{Label: "dynamicgi.carry", Shader: shader, Entry: "main", BindGroupLayouts: []gfx.BindGroupLayoutID{c.carryLayout}})
	return err
}
