package render

import (
	"encoding/binary"
	"fmt"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// A cut keeps the builder's leaf permutation and the ranges covered by
// its internal nodes. Positions and normals come from the raster buffer.
type displacedRefit struct {
	levels                   []uint8
	faces                    []displacedFace
	table, vertices          gfx.BufferID
	words                    uint32
	revision, builds, refits uint64
	fitted, epoch            uint64
}

func (c *displacedRefit) topology(r *Renderer, m *rtMesh) error {
	part := &m.parts[0]
	n := len(part.tree)
	if c.table == 0 {
		data := make([]uint32, 4+4*n+len(part.corners))
		data[0], data[1], data[2], data[3] = m.nodeOff, m.triOff, c.words, uint32(n)
		copy(data[4+4*n:], part.corners)
		// The builder splits the corner permutation into contiguous ranges.
		for i := n - 1; i >= 0; i-- {
			node := part.tree[i]
			row := data[4+i*4:]
			row[2], row[3] = node.leftOrFirst, node.count
			if node.count > 0 {
				row[0], row[1] = node.leftOrFirst*3, (node.leftOrFirst+node.count)*3
			} else {
				left := 4 + int(node.leftOrFirst)*4
				row[0], row[1] = data[left], data[left+5]
			}
		}
		buf, err := r.dev.CreateBuffer(&gfx.BufferDesc{Label: "displace.refit", Size: uint64(len(data)) * 4, Usage: gfx.BufferStorage | gfx.BufferCopyDst, Tag: gfx.MemMesh})
		if err != nil {
			return err
		}
		if err := r.dev.WriteBuffer(buf, 0, uint32Bytes(data)); err != nil {
			r.Defer(buf.Resource())
			return err
		}
		c.table = buf
		return nil
	}
	var offsets [8]byte
	binary.LittleEndian.PutUint32(offsets[:], m.nodeOff)
	binary.LittleEndian.PutUint32(offsets[4:], m.triOff)
	return r.dev.WriteBuffer(c.table, 0, offsets[:])
}

func (s *displacements) refitRays(r *Renderer, meshes []*rtMesh) error {
	if s.refitPipe == 0 {
		if s.refitLayout == 0 {
			layout := layoutDisplaceRefit()
			for i := range layout.Entries {
				layout.Entries[i].Visibility = gfx.StageCompute
			}
			var err error
			s.refitLayout, err = r.dev.CreateBindGroupLayout(&layout)
			if err != nil {
				return err
			}
		}
		if err := r.computePipelines("displace_refit.wgsl", "displace.refit", []gfx.BindGroupLayoutID{s.refitLayout}, map[string]*gfx.PipelineID{"cs_cut_refit": &s.refitPipe}); err != nil {
			return err
		}
	}
	var cmd gfx.CommandList
	var pending []*displacedRefit
	for _, m := range meshes {
		c := m.cut
		if c.fitted == c.revision && c.epoch == s.refitEpoch {
			continue
		}
		if len(pending) == 0 {
			cmd.BeginCompute()
			cmd.SetPipeline(s.refitPipe)
		}
		pending = append(pending, c)
		if err := c.topology(r, m); err != nil {
			return fmt.Errorf("render: cut topology: %w", err)
		}
		bind := displaceRefitBindings{CutInfo: c.table, CutVertices: c.vertices, CutNodes: r.rt.blasNodes, CutTriangles: r.rt.blasTris}
		group, err := r.dev.CreateBindGroup(&gfx.BindGroupDesc{Label: "displace.refit", Layout: s.refitLayout, Entries: bind.entries()})
		if err != nil {
			return err
		}
		r.Defer(group.Resource())
		cmd.SetBindGroup(0, group)
		count := m.nNodes
		x := min(count, uint32(r.limits.MaxComputeWorkgroupsPerDimension))
		cmd.Dispatch(x, (count+x-1)/x, 1)
	}
	if len(pending) == 0 {
		return nil
	}
	cmd.EndPass()
	index, err := r.dev.Submit(&cmd)
	if err == nil {
		r.last = index
		for _, c := range pending {
			c.fitted, c.epoch = c.revision, s.refitEpoch
		}
	}
	return err
}
