package render

import (
	"encoding/binary"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Each previous pose occupies the unused tail of the lamp sampling
// table. A scene with a full table still traces both paths, but pixels
// without a reliable pose start afresh.
//
// The last word of record i holds the previous index of the present
// instance i and tells whether its pose stayed. The bit above that tells
// the same of the instance that had index i in the previous frame.
const (
	pathGlassWords  = 13
	pathGlassStayed = 1 << 16
	pathGlassStill  = 1 << 17
)

type pathGlassKey struct {
	motion uint64
	slot   int32
}
type pathGlassPose struct {
	model    mgl32.Mat4
	mesh     gfx.MeshID
	material gfx.MaterialID
	part     uint32
	index    uint32
	animated bool
}
type pathGlassMotion struct {
	previous, current map[pathGlassKey]pathGlassPose
	data              []byte
	count             int // records of the last frame
}

func (g *pathTargets) uploadGlassMotion(r *Renderer, p *gfx.FramePacket, v *gfx.View, kept bool) error {
	m := &g.glass
	clear(m.current)
	order := r.rt.tlas.order
	lights := r.path.lights.count
	n := min(len(order), (pathMaxLights-lights)*pathLightWords/pathGlassWords)
	if m.current == nil {
		m.current = make(map[pathGlassKey]pathGlassPose, n)
	}
	records := n
	if kept {
		records = min(max(n, m.count), (pathMaxLights-lights)*pathLightWords/pathGlassWords)
	}
	m.count = n
	m.data = slices.Grow(m.data[:0], records*pathGlassWords*4)[:records*pathGlassWords*4]
	clear(m.data)
	var shift mgl32.Vec3
	for axis := range 3 {
		shift[axis] = float32(g.last.origin[axis] - v.Lens.Origin[axis])
	}
	for j, slot := range order[:n] {
		k := r.rt.instOrder[slot]
		if k < 0 || int(k) >= len(p.Instances) {
			continue
		}
		in := &p.Instances[k]
		key := pathGlassKey{motion: in.MotionID}
		if key.motion == 0 {
			key.slot = k
		}
		pose := pathGlassPose{model: in.Transform, mesh: in.Mesh, material: in.Material, part: in.Submesh, index: uint32(j + 1),
			animated: in.Palette != 0 || in.Morphs.Count != 0}
		m.current[key] = pose
		old, ok := m.previous[key]
		if !kept || !ok || old.mesh != pose.mesh || old.material != pose.material || old.part != pose.part || old.animated || pose.animated {
			continue
		}
		// Put the previous world point in the current floating origin.
		b := m.data[j*pathGlassWords*4:]
		still := true
		for axis := range 3 {
			row := old.model.Row(axis)
			row[3] += shift[axis]
			putFloats(b[axis*16:], row[:])
			still = still && row == pose.model.Row(axis)
		}
		flags := binary.LittleEndian.Uint32(b[48:])
		putU32(b[48:], flags|old.index)
		if still && int(old.index) <= records {
			putU32(b[48:], flags|old.index|pathGlassStayed)
			was := m.data[(int(old.index)-1)*pathGlassWords*4+48:]
			putU32(was, binary.LittleEndian.Uint32(was)|pathGlassStill)
		}
	}
	m.previous, m.current = m.current, m.previous
	putU32(g.header[47*4:], uint32(records))
	if records == 0 {
		return nil
	}
	for i := range g.tiles {
		if err := r.dev.WriteBuffer(g.tiles[i].buf, uint64(pathHeaderWords+pathLTCWords+lights*pathLightWords)*4, m.data); err != nil {
			return err
		}
	}
	return nil
}
