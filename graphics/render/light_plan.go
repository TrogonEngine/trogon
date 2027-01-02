package render

import (
	"bytes"
	"math"
	"unsafe"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// One retained packet per view. The records, masks and bins already live in
// lightBuffers. A hit can bypass scoring, sorting, culling and encoding, even
// when other parts of the frame have changed.
type lightPlan struct {
	lights                 []gfx.Light
	visible                []rankedLight // includes overflow, so we can detect a budget crossing
	local, pixel, overflow int
	valid                  bool
}

type rankedLight struct {
	index int32
	score float32
}

// Reuse only a fixed point of the selection bonus. The caller rules out
// newly preferred lights. A previous stamp still present below identifies a
// light that lost the bonus. Another ranking pass is required in either case.
func (p *lightPlan) remember(r *Renderer, t *viewTargets, lights []gfx.Light, preferred []uint64, overflow int) {
	for i := range lights {
		if lights[i].Shadows || preferred[i] == t.frames-1 {
			return
		}
	}
	p.lights = append(p.lights[:0], lights...)
	p.local, p.pixel, p.overflow = r.cfg.LocalLights, r.cfg.PixelLights, overflow
	p.valid = true
}

func (p *lightPlan) reuse(r *Renderer, t *viewTargets, lights []gfx.Light, near float32) bool {
	lb := &t.lb
	if !p.valid || len(lights) != len(p.lights) || p.local != r.cfg.LocalLights || p.pixel != r.cfg.PixelLights ||
		lb.dirty || lb.filled != lb.len() || lb.onGPU != (lb.gpu != nil && len(lights) >= gpuClusterThreshold) {
		return false
	}
	if i := changedLight(p.lights, lights); i >= 0 {
		if lb.onGPU {
			return false
		}
		// Bound the insertion work for a busy packet. Detect extra edits
		// before moving any records, including edits at the last index.
		var edits [8]int
		n := 0
		for {
			if n == len(edits) || lights[i].Shadows {
				return false
			}
			edits[n] = i
			n++
			next := changedLight(p.lights[i+1:], lights[i+1:])
			if next < 0 {
				break
			}
			i += next + 1
		}
		// Each insertion leaves a complete packed set. A later miss can
		// rebuild from it using the original frame's preference stamps.
		for _, id := range edits[:n] {
			if !p.update(lb, id, &lights[id], r.frame.CameraPos.Vec3(), near) {
				return false
			}
		}
	}
	// Maintain the exact frame stamps for the next real edit, ray lighting
	// and the reference renderer. Never advance on a partially checked packet.
	priority := priorityCount(r.cfg)
	t.previousLights = t.previousLights[:0]
	for slot, light := range p.visible[:lb.filled] {
		if slot < priority {
			t.previousLights = append(t.previousLights, selectedLight{light.index, lights[light.index]})
		}
		t.picked[light.index] = t.frames
		if slot < p.pixel {
			t.favored[light.index] = t.frames
		}
	}
	return true
}

// A single edited, selected light can move within its existing priority
// group. No other scores change. Check the two budget boundaries before
// touching anything so a miss always falls back to the original selection.
func (p *lightPlan) update(lb *lightBuffers, i int, light *gfx.Light, eye mgl32.Vec3, near float32) bool {
	old := 0
	for old < lb.filled && p.visible[old].index != int32(i) {
		old++
	}
	if old == lb.filled || !sameOwner(&p.lights[i], light) {
		return false
	}
	score, lit := lightScore(light, eye, p.pixel == 0 || old < p.pixel)
	span := lightSpan(light, lb.view, lb.proj, near)
	if !lit || span.empty() {
		return false
	}
	pos := old
	for pos > 0 && compareLights(int32(i), p.visible[pos-1].index, score, p.visible[pos-1].score) < 0 {
		pos--
	}
	for pos+1 < len(p.visible) && compareLights(int32(i), p.visible[pos+1].index, score, p.visible[pos+1].score) > 0 {
		pos++
	}
	if pos >= lb.filled || (pos < p.pixel) != (old < p.pixel) {
		return false
	}
	if pos != old {
		// Shift unchanged records with their intersections. The destination
		// of the mover keeps its old bin until setBin records its own delta.
		dst, src, n := old, old+1, pos-old
		if pos < old {
			dst, src, n = pos+1, pos, old-pos
		}
		// Both sides of the move are available now. Patch before the
		// overlapping copy so a long shift never overflows the delta log.
		lb.indexData = lb.indexData[:cap(lb.indexData)]
		for j := range n {
			prev := &lb.bins[dst+j]
			lb.patchBin(dst+j, prev.occupied, prev.hits[:], &lb.bins[src+j])
		}
		copy(p.visible[dst:dst+n], p.visible[src:src+n])
		copy(lb.bins[dst:dst+n], lb.bins[src:src+n])
		copy(lb.lightData[dst*gpuLightSize:(dst+n)*gpuLightSize], lb.lightData[src*gpuLightSize:(src+n)*gpuLightSize])
	}
	p.visible[pos] = rankedLight{int32(i), score}
	p.lights[i] = *light
	lb.setBin(pos, light, span)
	var g gpuLight
	encodeLight(&g, light, -1)
	g.Encode(lb.lightData[pos*gpuLightSize:])
	if pos != old && !lb.dirty {
		// The incoming light may have the destination's exact volume.
		// The shifted neighbors still need their new masks uploaded.
		lb.finishClusters(lb.filled)
	} else {
		lb.fill()
	}
	return true
}

// Equal bytes prove all fields are unchanged. Unequal bytes may just be
// padding, so use the field comparison to locate the first real edit.
// Both slices have the same length and are borrowed only for this call.
func changedLight(a, b []gfx.Light) int {
	data := func(s []gfx.Light) []byte {
		return unsafe.Slice((*byte)(unsafe.Pointer(unsafe.SliceData(s))), len(s)*int(unsafe.Sizeof(gfx.Light{})))
	}
	if bytes.Equal(data(a), data(b)) {
		return -1
	}
	for i := range a {
		if !identicalLight(&a[i], &b[i]) {
			return i
		}
	}
	return -1
}

func equalMatrixBits(a, b *mgl32.Mat4) bool {
	for i := range a {
		if math.Float32bits(a[i]) != math.Float32bits(b[i]) {
			return false
		}
	}
	return true
}

// Match the entire record, including signed zeros. No approximate comparisons
// or hashes can turn a changed input into a hit.
func identicalLight(a, b *gfx.Light) bool {
	return a.Spectrum == b.Spectrum && a.Projector == b.Projector && a.Type == b.Type && a.Shadows == b.Shadows &&
		a.TwoSided == b.TwoSided && a.Pattern == b.Pattern && a.Channels == b.Channels && a.Image == b.Image &&
		equalVecBits(&a.Position, &b.Position) && equalVecBits(&a.Direction, &b.Direction) &&
		equalVecBits(&a.Color, &b.Color) && equalVecBits(&a.Up, &b.Up) &&
		math.Float32bits(a.Intensity) == math.Float32bits(b.Intensity) &&
		math.Float32bits(a.Range) == math.Float32bits(b.Range) &&
		math.Float32bits(a.Inner) == math.Float32bits(b.Inner) &&
		math.Float32bits(a.Outer) == math.Float32bits(b.Outer) &&
		math.Float32bits(a.ShadowNear) == math.Float32bits(b.ShadowNear) &&
		math.Float32bits(a.Radius) == math.Float32bits(b.Radius) &&
		math.Float32bits(a.Width) == math.Float32bits(b.Width) &&
		math.Float32bits(a.Height) == math.Float32bits(b.Height) &&
		math.Float32bits(a.Volumetric) == math.Float32bits(b.Volumetric) &&
		math.Float32bits(a.Profile[0]) == math.Float32bits(b.Profile[0]) &&
		math.Float32bits(a.Profile[1]) == math.Float32bits(b.Profile[1]) &&
		math.Float32bits(a.Profile[2]) == math.Float32bits(b.Profile[2]) &&
		math.Float32bits(a.Profile[3]) == math.Float32bits(b.Profile[3])
}

func equalVecBits(a, b *mgl32.Vec3) bool {
	return ((math.Float32bits(a[0]) ^ math.Float32bits(b[0])) |
		(math.Float32bits(a[1]) ^ math.Float32bits(b[1])) |
		(math.Float32bits(a[2]) ^ math.Float32bits(b[2]))) == 0
}

// sameOwner reports whether b can be the light a a frame later, or another
// one that took its place in the packet. Lights have no name, so allow one
// kind of change at a time: a step to the side or a turn, a new colour, or
// another strength.
func sameOwner(a, b *gfx.Light) bool {
	c, changes := *a, 0
	if a.Position != b.Position || a.Direction != b.Direction {
		step := .25 * max(.5, effectiveRange(b))
		if a.Position.Sub(b.Position).LenSqr() > step*step {
			return false
		}
		c.Position, c.Direction = b.Position, b.Direction
		changes++
	}
	if a.Color != b.Color {
		c.Color = b.Color
		changes++
	}
	if a.Intensity != b.Intensity || a.Range != b.Range {
		c.Intensity, c.Range = b.Intensity, b.Range
		changes++
	}
	return changes <= 1 && c == *b
}
