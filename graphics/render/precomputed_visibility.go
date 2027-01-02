package render

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// VisibilityBox encloses a camera cell or a static object in world space.
// For an occluder the box must be entirely opaque, including its interior.
// A zero thickness wall works. Split walls around windows and doorways.
type VisibilityBox struct{ Min, Max mgl32.Vec3 }

func (b VisibilityBox) valid() bool {
	return finite(b.Min[:]...) && finite(b.Max[:]...) && b.contains(b.Min)
}

func (b VisibilityBox) contains(p mgl32.Vec3) bool {
	for i := range 3 {
		if !(p[i] >= b.Min[i] && p[i] <= b.Max[i]) {
			return false
		}
	}
	return true
}

// A box hides another if all sight lines cross one of its internal
// rectangles. For fixed endpoint depths, each transverse extreme uses
// the corresponding pair of transverse bounds. Interpolation weights
// vary monotonically with each endpoint depth, so the four depth pairs
// cover all extrema, even when the camera moves around the cell.
func (wall VisibilityBox) hides(camera, object VisibilityBox) bool {
	for axis := range 3 {
		a, b := camera, object
		if a.Min[axis] > b.Max[axis] {
			a, b = b, a
		}
		lo, hi := max(wall.Min[axis], a.Max[axis]), min(wall.Max[axis], b.Min[axis])
		if lo > hi {
			continue
		}
		plane := (float64(lo) + float64(hi)) * .5
		if plane <= float64(a.Max[axis]) || plane >= float64(b.Min[axis]) {
			continue
		}
		hidden := true
		for _, x := range [2]float32{a.Min[axis], a.Max[axis]} {
			for _, y := range [2]float32{b.Min[axis], b.Max[axis]} {
				t := (plane - float64(x)) / (float64(y) - float64(x))
				for j := range 3 {
					if j == axis {
						continue
					}
					near := (1-t)*float64(a.Min[j]) + t*float64(b.Min[j])
					far := (1-t)*float64(a.Max[j]) + t*float64(b.Max[j])
					if near <= float64(wall.Min[j]) || far >= float64(wall.Max[j]) {
						hidden = false
					}
				}
			}
		}
		if hidden {
			return true
		}
	}
	return false
}

// VisibilitySet keeps one bit per static object per camera cell. It is
// immutable. Rebuild if objects, camera cells, or occluders move.
type VisibilitySet struct {
	cells  []VisibilityBox
	count  int
	hidden [][]uint64
}

// BakeVisibility precomputes conservative visibility for a fixed object order.
// Only a single, fully covering occluder may reject an object. Partial
// coverage by multiple occluders keeps the object visible.
func BakeVisibility(cells, objects, occluders []VisibilityBox) (*VisibilitySet, error) {
	for group, list := range [][]VisibilityBox{cells, objects, occluders} {
		for i, b := range list {
			if !b.valid() {
				return nil, fmt.Errorf("render: invalid visibility box %d in set %d", i, group)
			}
		}
	}
	v := &VisibilitySet{cells: slices.Clone(cells), count: len(objects), hidden: make([][]uint64, len(cells))}
	for i, c := range cells {
		bits := make([]uint64, (len(objects)+63)/64)
		for j, obj := range objects {
			for _, wall := range occluders {
				if wall.hides(c, obj) {
					bits[j/64] |= 1 << uint(j%64)
					break
				}
			}
		}
		v.hidden[i] = bits
	}
	return v, nil
}

// MarshalBinary stores cell bounds and hidden bits in bake order. The static
// objects and occluders are not needed at load time. Cache this with the scene.
func (v *VisibilitySet) MarshalBinary() ([]byte, error) {
	if v == nil || uint64(len(v.cells)) > math.MaxUint32 || uint64(v.count) > math.MaxUint32 {
		return nil, fmt.Errorf("render: invalid visibility dimensions")
	}
	order := binary.LittleEndian
	data := order.AppendUint32([]byte("TPVS"), uint32(len(v.cells)))
	data = order.AppendUint32(data, uint32(v.count))
	for i, cell := range v.cells {
		for _, p := range [2]mgl32.Vec3{cell.Min, cell.Max} {
			for _, f := range p {
				data = order.AppendUint32(data, math.Float32bits(f))
			}
		}
		for _, bits := range v.hidden[i] {
			data = order.AppendUint64(data, bits)
		}
	}
	return order.AppendUint32(data, crc32.ChecksumIEEE(data)), nil
}

// ReadVisibility loads a baked set without retaining data. On error, a nil
// set leaves all objects visible, so callers can discard a damaged cache.
func ReadVisibility(data []byte) (*VisibilitySet, error) {
	order := binary.LittleEndian
	if len(data) < 16 || string(data[:4]) != "TPVS" {
		return nil, fmt.Errorf("render: invalid visibility header")
	}
	n, count := uint64(order.Uint32(data[4:])), uint64(order.Uint32(data[8:]))
	words := (count + 63) / 64
	// Check the dimensions in wide arithmetic before allocating either slice.
	if count > math.MaxInt || n*(24+8*words) != uint64(len(data)-16) {
		return nil, fmt.Errorf("render: invalid visibility dimensions")
	}
	end := len(data) - 4
	if crc32.ChecksumIEEE(data[:end]) != order.Uint32(data[end:]) {
		return nil, fmt.Errorf("render: corrupt visibility data")
	}
	v := &VisibilitySet{cells: make([]VisibilityBox, n), count: int(count), hidden: make([][]uint64, n)}
	data = data[12:end]
	for i := range v.cells {
		cell := &v.cells[i]
		for _, p := range []*mgl32.Vec3{&cell.Min, &cell.Max} {
			for k := range p {
				p[k] = math.Float32frombits(order.Uint32(data))
				data = data[4:]
			}
		}
		if !cell.valid() {
			return nil, fmt.Errorf("render: invalid visibility cell %d", i)
		}
		v.hidden[i] = make([]uint64, words)
		for k := range v.hidden[i] {
			v.hidden[i][k] = order.Uint64(data)
			data = data[8:]
		}
	}
	return v, nil
}

// AppendVisible appends every instance potentially visible to any eye.
// Supply only the static list in bake order. Keep the original for
// off-camera shadows, mirrors and GI. Uncovered cameras fail open.
func (v *VisibilitySet) AppendVisible(dst, static []gfx.Instance, eyes ...mgl32.Vec3) []gfx.Instance {
	if v == nil || len(static) != v.count || len(eyes) == 0 {
		return append(dst, static...)
	}
	var local [4][]uint64
	sets := local[:0]
	for _, eye := range eyes {
		i := slices.IndexFunc(v.cells, func(b VisibilityBox) bool { return b.contains(eye) })
		if i < 0 {
			return append(dst, static...)
		}
		sets = append(sets, v.hidden[i])
	}
	for i, in := range static {
		for _, hidden := range sets {
			if hidden[i/64]&(1<<uint(i%64)) == 0 {
				dst = append(dst, in)
				break
			}
		}
	}
	return dst
}
