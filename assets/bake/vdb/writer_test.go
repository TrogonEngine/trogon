package vdb

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"math"
	"math/bits"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl64"
)

// writer makes files for the tests, after the same description as the reader.
type writer struct {
	bytes.Buffer
	compression uint32
	half        bool
	background  float32
}

func (w *writer) put(v any) { _ = binary.Write(&w.Buffer, binary.LittleEndian, v) }
func (w *writer) text(s string) {
	w.put(uint32(len(s)))
	w.WriteString(s)
}

type testGrid struct {
	name, kind, class string
	background        float32
	mapKind           string
	mapData           []float64
	voxels            map[[3]int32]float32 // active
	tiles             []Tile
	off               map[[3]int32]float32 // inactive voxels that differ
}

func (w *writer) floats(v []float32) {
	if len(v) == 0 && w.half {
		return
	}
	var raw bytes.Buffer
	for _, x := range v {
		if w.half {
			_ = binary.Write(&raw, binary.LittleEndian, toHalf(x))
		} else {
			_ = binary.Write(&raw, binary.LittleEndian, x)
		}
	}
	if w.compression&compressZip == 0 {
		w.Write(raw.Bytes())
		return
	}
	var z bytes.Buffer
	c := zlib.NewWriter(&z)
	_, _ = c.Write(raw.Bytes())
	_ = c.Close()
	if z.Len() < raw.Len() {
		w.put(int64(z.Len()))
		w.Write(z.Bytes())
	} else {
		w.put(-int64(raw.Len()))
		w.Write(raw.Bytes())
	}
}

func toHalf(f float32) uint16 {
	b := math.Float32bits(f)
	if f == 0 {
		return uint16(b >> 16)
	}
	return uint16(b>>16&0x8000 | (b>>23&255-112)<<10 | b>>13&1023)
}

// values writes a node's values as the mask compression of OpenVDB does.
func (w *writer) values(v []float32, active []uint64) {
	var off []float32
	for i, x := range v {
		if active[i/64]>>(i%64)&1 == 0 && !slices.Contains(off, x) {
			off = append(off, x)
		}
	}
	bg := w.background
	second := make([]uint64, len(active))
	choose := func(x float32) {
		for i := range v {
			if v[i] == x && active[i/64]>>(i%64)&1 == 0 {
				second[i/64] |= 1 << (i % 64)
			}
		}
	}
	mask := true
	switch {
	case w.compression&compressMask == 0 || len(off) > 2:
		w.put(uint8(6))
		w.floats(v)
		return
	case len(off) == 0 || len(off) == 1 && off[0] == bg:
		w.put(uint8(0))
		mask = false
	case len(off) == 1 && off[0] == -bg:
		w.put(uint8(1))
		mask = false
	case len(off) == 1:
		w.put(uint8(2))
		w.put(off[0])
		mask = false
	case off[0] == bg && off[1] == -bg || off[1] == bg && off[0] == -bg:
		w.put(uint8(3))
		choose(bg)
	case off[0] == bg || off[1] == bg:
		w.put(uint8(4))
		if off[0] == bg {
			off[0], off[1] = off[1], off[0]
		}
		w.put(off[0])
		choose(bg)
	default:
		w.put(uint8(5))
		w.put(off)
		choose(off[1])
	}
	if mask {
		w.put(second)
	}
	var on []float32
	for i := range v {
		if active[i/64]>>(i%64)&1 != 0 {
			on = append(on, v[i])
		}
	}
	w.floats(on)
}

func corner(p [3]int32, side int32) [3]int32 {
	return [3]int32{p[0] &^ (side - 1), p[1] &^ (side - 1), p[2] &^ (side - 1)}
}

func (w *writer) node(g *testGrid, o [3]int32, log, child int, leaves map[[3]int32]bool, order *[][3]int32) {
	n, side := 1<<(3*log), int32(1)<<child
	at := func(i int) [3]int32 {
		m := 1<<log - 1
		return [3]int32{o[0] + int32(i>>(2*log)&m)*side, o[1] + int32(i>>log&m)*side, o[2] + int32(i&m)*side}
	}
	has, on, v := make([]uint64, n/64), make([]uint64, n/64), make([]float32, n)
	for i := range v {
		v[i] = g.background
		p := at(i)
		for l := range leaves {
			if corner(l, side) == p {
				has[i/64] |= 1 << (i % 64)
				v[i] = 0
			}
		}
		for _, t := range g.tiles {
			if t.Origin == p && t.Side == side {
				v[i] = t.Value
				if t.Active {
					on[i/64] |= 1 << (i % 64)
				}
			}
		}
	}
	w.put(has)
	w.put(on)
	w.values(v, on)
	for i := range v {
		if has[i/64]>>(i%64)&1 == 0 {
			continue
		}
		if child == 7 {
			w.node(g, at(i), 4, 3, leaves, order)
			continue
		}
		mask, _ := g.leaf(at(i))
		w.put(mask)
		*order = append(*order, at(i))
	}
}

func (g *testGrid) leaf(o [3]int32) ([]uint64, []float32) {
	mask, v := make([]uint64, leafSize/64), make([]float32, leafSize)
	for i := range v {
		p := [3]int32{o[0] + int32(i>>6), o[1] + int32(i>>3&7), o[2] + int32(i&7)}
		v[i] = g.background
		if x, ok := g.voxels[p]; ok {
			v[i] = x
			mask[i/64] |= 1 << (i % 64)
		} else if x, ok := g.off[p]; ok {
			v[i] = x
		}
	}
	return mask, v
}

func (w *writer) grid(g *testGrid) {
	w.background = g.background
	w.put(w.compression)
	w.put(uint32(1))
	w.text("class")
	w.text("string")
	w.text(g.class)
	w.text(g.mapKind)
	w.put(g.mapData)
	w.put(uint32(1))
	leaves, roots := map[[3]int32]bool{}, map[[3]int32]bool{}
	for p := range g.voxels {
		leaves[corner(p, 8)] = true
		roots[corner(p, 4096)] = true
	}
	for p := range g.off {
		leaves[corner(p, 8)] = true
	}
	var top []Tile
	for _, t := range g.tiles {
		if t.Side == 4096 {
			top = append(top, t)
		} else {
			roots[corner(t.Origin, 4096)] = true
		}
	}
	w.put(g.background)
	w.put(uint32(len(top)))
	w.put(uint32(len(roots)))
	for _, t := range top {
		w.put(t.Origin)
		w.put(t.Value)
		w.put(t.Active)
	}
	var order [][3]int32
	for o := range roots {
		w.put(o)
		w.node(g, o, 5, 7, leaves, &order)
	}
	for _, o := range order {
		mask, v := g.leaf(o)
		w.put(mask)
		w.values(v, mask)
	}
}

// file writes a whole file.
func file(compression uint32, half bool, grids ...*testGrid) []byte {
	w := &writer{compression: compression, half: half}
	w.put(uint64(0x56444220))
	w.put([]uint32{224, 13, 0})
	w.put(uint8(1))
	w.WriteString("01234567-0123-0123-0123-0123456789ab")
	w.put(uint32(0))
	w.put(uint32(len(grids)))
	for _, g := range grids {
		w.text(g.name)
		kind := g.kind
		if kind == "" {
			kind = floatTree
		}
		if half {
			kind += halfSuffix
		}
		w.text(kind)
		w.text("")
		place := w.Len()
		w.put([3]uint64{})
		start := w.Len()
		w.grid(g)
		for i, v := range []int{start, start, w.Len()} {
			binary.LittleEndian.PutUint64(w.Bytes()[place+8*i:], uint64(v))
		}
	}
	return w.Bytes()
}

func scaling(t, s mgl64.Vec3) (string, []float64) {
	return "ScaleTranslateMap", append(append(t[:], s[:]...), make([]float64, 12)...)
}

func cube(lo, hi int32, value func(x, y, z int32) float32) map[[3]int32]float32 {
	out := map[[3]int32]float32{}
	for x := lo; x <= hi; x++ {
		for y := lo; y <= hi; y++ {
			for z := lo; z <= hi; z++ {
				out[[3]int32{x, y, z}] = value(x, y, z)
			}
		}
	}
	return out
}

func TestToHalf(t *testing.T) {
	for _, v := range []float32{0, 1, -2.5, .125, 1000} {
		if half(toHalf(v)) != v {
			t.Fatal(v, half(toHalf(v)))
		}
	}
	if bits.OnesCount16(toHalf(1)) != 4 || half(1) != 1./(1<<24) || !math.IsInf(float64(half(0x7c00)), 1) {
		t.Fatal("half floats")
	}
}
