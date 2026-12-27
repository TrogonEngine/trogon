// Package vdb reads the scalar grids of OpenVDB files: density, temperature
// and flames, as fluid simulations write them.
//
// It follows the file layout of OpenVDB's own reader (format 222 and later,
// https://www.openvdb.org/documentation/doxygen/): Museth 2013, VDB:
// High-Resolution Sparse Volumes with Dynamic Topology. It reads grids of
// type Tree_float_5_4_3, stored whole or as half floats, without compression
// or with zip and active mask compression.
package vdb

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"math/bits"
	"strings"

	"github.com/go-gl/mathgl/mgl64"
)

// ErrUnsupported is a valid file that this package does not read.
var ErrUnsupported = errors.New("vdb: unsupported")

var errDamaged = errors.New("vdb: damaged file")

const (
	oldestVersion = 222 // compression chosen for each grid
	latestVersion = 225

	compressZip   = 1
	compressMask  = 2
	compressBlosc = 4

	floatTree  = "Tree_float_5_4_3"
	halfSuffix = "_HalfFloat"

	// LeafSide is the number of voxels along a side of a leaf.
	LeafSide = 8
	leafSize = LeafSide * LeafSide * LeafSide
)

// File is an open file. It keeps the bytes given to Open.
type File struct {
	Grids []Info
	data  []byte
}

// Info describes a grid without reading it.
type Info struct {
	Name string
	Type string // as the file names it, such as Tree_float_5_4_3
	Half bool   // stored as half floats

	at     int64
	parent string // that this grid shares its tree with
}

// Open reads the list of grids.
func Open(data []byte) (*File, error) {
	r := &reader{data: data}
	if r.u64() != 0x56444220 {
		return nil, errors.New("vdb: not an OpenVDB file")
	}
	version := r.u32()
	r.skip(8) // the library's own version
	seekable := r.u8() != 0
	r.skip(36) // a random name
	if r.err != nil {
		return nil, r.err
	}
	if version < oldestVersion || version > latestVersion {
		return nil, fmt.Errorf("%w: file format %d; this reads %d to %d", ErrUnsupported, version, oldestVersion, latestVersion)
	}
	if !seekable {
		return nil, fmt.Errorf("%w: a file that was written as a stream, without the places of its grids", ErrUnsupported)
	}
	r.metadata(nil)
	n := r.count(1 << 16)
	f := &File{data: data}
	for range n {
		g := Info{Name: r.text(), Type: r.text(), parent: r.text()}
		// Grids of the same name are told apart by a number after this byte.
		g.Name, _, _ = strings.Cut(g.Name, "\x1e")
		g.Type, g.Half = strings.CutSuffix(g.Type, halfSuffix)
		g.at = int64(r.u64())
		r.skip(8)
		end := r.u64()
		next := r.at
		r.at = int(min(end, uint64(len(data)))) // the end of the grid
		if r.err == nil && r.at < next {
			r.err = errDamaged // the entries would be read again
		}
		if r.err != nil {
			return nil, r.err
		}
		f.Grids = append(f.Grids, g)
	}
	return f, nil
}

// Leaf holds the voxels of a cube of 8, Z fastest and X slowest.
type Leaf struct {
	Origin [3]int32
	Values [leafSize]float32
	Active [leafSize / 64]uint64
}

// Tile is a cube of one value.
type Tile struct {
	Origin [3]int32
	Side   int32
	Value  float32
	Active bool
}

// Grid is a grid of floats.
type Grid struct {
	Name       string
	Class      string // "fog volume", "level set" or empty
	Background float32
	Transform  mgl64.Mat4 // from voxels to the space of the file
	Leaves     []Leaf
	Tiles      []Tile // that differ from the background or are active
	Repaired   int    // values that were not finite and became 0

	leaves map[[3]int32]int32
	tiles  map[[4]int32]int32 // by origin and side
}

// Float reads the first grid of that name. MaxLeaves bounds its memory: a
// leaf takes 2 kB.
func (f *File) Float(name string, maxLeaves int) (*Grid, error) {
	for i := range f.Grids {
		g := &f.Grids[i]
		if g.Name != name {
			continue
		}
		out, err := f.read(g, maxLeaves)
		if err != nil {
			return nil, fmt.Errorf("grid %q: %w", name, err)
		}
		return out, nil
	}
	return nil, fmt.Errorf("vdb: no grid named %q", name)
}

func (f *File) read(g *Info, maxLeaves int) (*Grid, error) {
	if g.Type != floatTree {
		return nil, fmt.Errorf("%w: type %s; only %s is read", ErrUnsupported, g.Type, floatTree)
	}
	if g.parent != "" {
		return nil, fmt.Errorf("%w: it is an instance of %q", ErrUnsupported, g.parent)
	}
	if g.at < 0 || g.at >= int64(len(f.data)) {
		return nil, errDamaged
	}
	r := &reader{data: f.data, at: int(g.at)}
	r.compression = r.u32()
	if r.compression&compressBlosc != 0 {
		return nil, fmt.Errorf("%w: Blosc compression; save the file again with zip or no compression", ErrUnsupported)
	}
	if r.compression&^(compressZip|compressMask) != 0 {
		return nil, fmt.Errorf("%w: compression %#x", ErrUnsupported, r.compression)
	}
	out := &Grid{Name: g.Name, leaves: map[[3]int32]int32{}, tiles: map[[4]int32]int32{}}
	r.metadata(func(key, kind string, value []byte) {
		if key == "class" && kind == "string" {
			out.Class = string(value)
		}
	})
	var err error
	if out.Transform, err = r.transform(); err != nil {
		return nil, err
	}
	if n := r.u32(); r.err == nil && n != 1 {
		return nil, fmt.Errorf("%w: %d buffers in a tree", ErrUnsupported, n)
	}
	r.half, r.maxLeaves = g.Half, maxLeaves
	r.tree(out)
	return out, r.err
}

type reader struct {
	data        []byte
	at          int
	err         error
	compression uint32
	half        bool
	maxLeaves   int
	background  float32
	unzip       io.ReadCloser
	raw         []byte
	masks       [][leafSize / 64]uint64
}

func (r *reader) take(n uint64) []byte {
	if r.err == nil && n > uint64(len(r.data)-r.at) {
		r.err = errDamaged
	}
	if r.err != nil {
		return nil
	}
	b := r.data[r.at : r.at+int(n)]
	r.at += int(n)
	return b
}

func (r *reader) skip(n uint64) { r.take(n) }

func (r *reader) u8() uint8 {
	if b := r.take(1); b != nil {
		return b[0]
	}
	return 0
}

func (r *reader) u32() uint32 {
	if b := r.take(4); b != nil {
		return binary.LittleEndian.Uint32(b)
	}
	return 0
}

func (r *reader) u64() uint64 {
	if b := r.take(8); b != nil {
		return binary.LittleEndian.Uint64(b)
	}
	return 0
}

func (r *reader) f32() float32 { return math.Float32frombits(r.u32()) }

func (r *reader) count(most uint32) uint32 {
	n := r.u32()
	if n > most {
		r.err = errDamaged
		return 0
	}
	return n
}

func (r *reader) text() string { return string(r.take(uint64(r.count(1 << 16)))) }

func (r *reader) metadata(each func(key, kind string, value []byte)) {
	for range r.count(1 << 16) {
		key, kind := r.text(), r.text()
		value := r.take(uint64(r.u32()))
		if r.err != nil {
			return
		}
		if each != nil {
			each(key, kind, value)
		}
	}
}

func (r *reader) vec() (v mgl64.Vec3) {
	for i := range v {
		v[i] = math.Float64frombits(r.u64())
	}
	return v
}

// transform reads a map from voxels to world. The scale maps also store what
// follows from the scale.
func (r *reader) transform() (mgl64.Mat4, error) {
	m := mgl64.Ident4()
	kind := r.text()
	switch kind {
	case "UniformScaleMap", "ScaleMap":
		s := r.vec()
		r.skip(4 * 24)
		m = mgl64.Scale3D(s[0], s[1], s[2])
	case "TranslationMap":
		t := r.vec()
		m = mgl64.Translate3D(t[0], t[1], t[2])
	case "UniformScaleTranslateMap", "ScaleTranslateMap":
		t, s := r.vec(), r.vec()
		r.skip(4 * 24)
		m = mgl64.Translate3D(t[0], t[1], t[2]).Mul4(mgl64.Scale3D(s[0], s[1], s[2]))
	case "AffineMap", "UnitaryMap":
		// Rows, for vectors that stand on the left: the same numbers in the
		// same order as our columns.
		for i := range m {
			m[i] = math.Float64frombits(r.u64())
		}
	default:
		if r.err != nil {
			return m, r.err
		}
		return m, fmt.Errorf("%w: a transform of type %q", ErrUnsupported, kind)
	}
	for _, v := range m {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return m, errDamaged
		}
	}
	if r.err == nil && !(math.Abs(m.Det()) > 1e-30) {
		return m, errDamaged
	}
	return m, r.err
}

func (r *reader) tree(g *Grid) {
	g.Background = r.f32()
	r.background = g.Background
	tiles, children := r.u32(), r.u32()
	for range tiles {
		o := r.origin()
		v, active := r.f32(), r.u8() != 0
		if r.err != nil {
			return
		}
		g.tile(o, 4096, v, active)
	}
	for range children {
		o := r.origin()
		r.node(g, o, 5, 7)
		if r.err != nil {
			return
		}
	}
	// The voxels follow the shape of the whole tree, in the same order.
	for i := range g.Leaves {
		l := &g.Leaves[i]
		b := r.take(leafSize / 8) // the mask again
		if b == nil {
			return
		}
		for k := range l.Active {
			l.Active[k] = binary.LittleEndian.Uint64(b[8*k:])
		}
		r.values(l.Values[:], l.Active[:])
		if r.err != nil {
			return
		}
		for k, v := range l.Values {
			l.Values[k] = g.repair(v)
		}
	}
}

func (r *reader) origin() (o [3]int32) {
	for i := range o {
		o[i] = int32(r.u32())
		if o[i]&7 != 0 || o[i] > 1<<24 || o[i] < -1<<24 {
			r.err = errDamaged
		}
	}
	return o
}

// node reads an inner node of 2^log children a side, each of 2^child voxels.
func (r *reader) node(g *Grid, origin [3]int32, log, child int) {
	n := 1 << (3 * log)
	has, on := r.mask(n), r.mask(n)
	values := make([]float32, n)
	r.values(values, on)
	if r.err != nil {
		return
	}
	at := func(i int) [3]int32 {
		side := 1<<log - 1
		return [3]int32{origin[0] + int32(i>>(2*log)&side)<<child, origin[1] + int32(i>>log&side)<<child, origin[2] + int32(i&side)<<child}
	}
	for i, v := range values {
		if active := on[i/64]>>(i%64)&1 != 0; has[i/64]>>(i%64)&1 == 0 && (active || v != g.Background) {
			g.tile(at(i), 1<<child, v, active)
		}
	}
	for w, b := range has {
		for ; b != 0; b &= b - 1 {
			o := at(w*64 + bits.TrailingZeros64(b))
			if child == 7 {
				r.node(g, o, 4, 3)
			} else {
				r.skip(leafSize / 8)
				if len(g.Leaves) >= r.maxLeaves {
					r.err = fmt.Errorf("vdb: more than %d leaves of voxels", r.maxLeaves)
				}
				g.leaves[o] = int32(len(g.Leaves))
				g.Leaves = append(g.Leaves, Leaf{Origin: o})
			}
			if r.err != nil {
				return
			}
		}
	}
}

func (g *Grid) tile(o [3]int32, side int32, v float32, active bool) {
	g.tiles[[4]int32{o[0], o[1], o[2], side}] = int32(len(g.Tiles))
	g.Tiles = append(g.Tiles, Tile{o, side, g.repair(v), active})
}

// repair keeps one bad value of a simulation from spoiling the largest value
// and the blends around it.
func (g *Grid) repair(v float32) float32 {
	if v-v != 0 { // NaN or infinite
		g.Repaired++
		return 0
	}
	return v
}

func (r *reader) mask(n int) []uint64 {
	b := r.take(uint64(n / 8))
	out := make([]uint64, n/64)
	if b != nil {
		for i := range out {
			out[i] = binary.LittleEndian.Uint64(b[8*i:])
		}
	}
	return out
}

// values reads the values of a node. The byte before them says what the
// inactive ones are, where they are not stored.
func (r *reader) values(out []float32, active []uint64) {
	kind := r.u8()
	if kind > 6 {
		r.err = errDamaged
	}
	off := [2]float32{r.background, r.background}
	if kind != 0 {
		off[0] = -r.background
	}
	if kind == 2 || kind == 4 || kind == 5 {
		off[0] = r.f32()
	}
	if kind == 5 {
		off[1] = r.f32()
	}
	var second []uint64 // which inactive values are the second kind
	if kind >= 3 && kind <= 5 {
		second = r.mask(len(out))
	}
	n := len(out)
	if r.compression&compressMask != 0 && kind != 6 {
		n = 0
		for _, w := range active {
			n += bits.OnesCount64(w)
		}
	}
	size := 4
	if r.half {
		size = 2
	}
	b := r.buffer(n * size)
	if r.err != nil {
		return
	}
	k := 0
	for i := range out {
		if n != len(out) && active[i/64]>>(i%64)&1 == 0 {
			out[i] = off[0]
			if second != nil && second[i/64]>>(i%64)&1 != 0 {
				out[i] = off[1]
			}
			continue
		}
		if r.half {
			out[i] = half(binary.LittleEndian.Uint16(b[k:]))
		} else {
			out[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[k:]))
		}
		k += size
	}
}

// buffer reads n bytes of values.
func (r *reader) buffer(n int) []byte {
	if r.compression&compressZip == 0 {
		return r.take(uint64(n))
	}
	if n == 0 && r.half {
		return nil // half floats leave out the size of an empty buffer
	}
	size := int64(r.u64())
	if size <= 0 {
		// It did not get smaller.
		if size != -int64(n) {
			r.err = errDamaged
		}
		return r.take(uint64(n))
	}
	packed := r.take(uint64(size))
	if r.err != nil {
		return nil
	}
	var err error
	if r.unzip == nil {
		r.unzip, err = zlib.NewReader(bytes.NewReader(packed))
	} else {
		err = r.unzip.(zlib.Resetter).Reset(bytes.NewReader(packed), nil)
	}
	if cap(r.raw) < n {
		r.raw = make([]byte, n)
	}
	r.raw = r.raw[:n]
	if err == nil {
		_, err = io.ReadFull(r.unzip, r.raw)
	}
	if err != nil {
		r.err = errDamaged
		r.unzip = nil
		return nil
	}
	return r.raw
}

func half(v uint16) float32 {
	sign, e, m := uint32(v>>15)<<31, uint32(v>>10&31), uint32(v&1023)
	switch {
	case e == 31:
		return math.Float32frombits(sign | 0xff<<23 | m<<13)
	case e == 0:
		f := float32(m) / (1 << 24)
		if sign != 0 {
			f = -f
		}
		return f
	}
	return math.Float32frombits(sign | (e+112)<<23 | m<<13)
}

// At returns the value of a voxel.
func (g *Grid) At(x, y, z int32) float32 {
	if i, ok := g.leaves[[3]int32{x &^ 7, y &^ 7, z &^ 7}]; ok {
		return g.Leaves[i].Values[(x&7)<<6|(y&7)<<3|z&7]
	}
	if len(g.tiles) > 0 {
		for _, side := range [...]int32{8, 128, 4096} {
			if i, ok := g.tiles[[4]int32{x &^ (side - 1), y &^ (side - 1), z &^ (side - 1), side}]; ok {
				return g.Tiles[i].Value
			}
		}
	}
	return g.Background
}

// Bounds returns the first and the last voxels, along each axis, that hold
// more than the least value. It reports false if none does.
func (g *Grid) Bounds(least float32) (lo, hi [3]int32, ok bool) {
	lo, hi = [3]int32{math.MaxInt32, math.MaxInt32, math.MaxInt32}, [3]int32{math.MinInt32, math.MinInt32, math.MinInt32}
	add := func(o [3]int32, side int32) {
		ok = true
		for a := range 3 {
			lo[a], hi[a] = min(lo[a], o[a]), max(hi[a], o[a]+side-1)
		}
	}
	for i := range g.Tiles {
		if t := &g.Tiles[i]; t.Value > least {
			add(t.Origin, t.Side)
		}
	}
	for i := range g.Leaves {
		l := &g.Leaves[i]
		for k, v := range l.Values {
			if v > least {
				add([3]int32{l.Origin[0] + int32(k>>6), l.Origin[1] + int32(k>>3&7), l.Origin[2] + int32(k&7)}, 1)
			}
		}
	}
	return lo, hi, ok
}
