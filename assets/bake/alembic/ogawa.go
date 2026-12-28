// Package alembic reads Alembic caches (.abc) in the Ogawa container: the
// tree of objects, their properties and the samples over time. It reads what
// a mesh cache needs and nothing else, and never trusts an offset or a count
// in the file.
//
// The layout follows the public description of the format in Alembic's
// AbcCoreOgawa library, https://github.com/alembic/alembic.
package alembic

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strings"
)

// ErrFormat is a file that is not a whole Ogawa archive.
var ErrFormat = errors.New("alembic: corrupt file")

// ErrHDF5 is a cache in the older container.
var ErrHDF5 = errors.New("alembic: the file uses the old HDF5 container; export it again as Ogawa")

const (
	dataBit   = 1 << 63 // of a child's offset
	keyBytes  = 16      // a sample starts with its hash
	maxDepth  = 128
	maxGroups = 1 << 20
	maxPaths  = 1 << 28 // bytes, since each object and property repeats the names above it
)

// file is the container: groups of offsets, and blocks of data.
type file struct {
	b      []byte
	groups int
	heads  int // bytes of the lists of objects and properties read so far
	paths  int // bytes of their paths
}

func corrupt(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrFormat, fmt.Sprintf(format, args...))
}

// group is a list of children. An empty one has none.
type group struct {
	f        *file
	children []byte // offsets, eight bytes each
}

func (f *file) group(at uint64) (group, error) {
	g := group{f: f}
	if at&^dataBit == 0 {
		return g, nil
	}
	if f.groups++; f.groups > maxGroups {
		return g, corrupt("more than %d groups", maxGroups)
	}
	size := uint64(len(f.b))
	if at&dataBit != 0 || at < 16 || at > size-8 {
		return g, corrupt("a group at %#x of %#x", at, size)
	}
	n := binary.LittleEndian.Uint64(f.b[at:])
	if n > (size-8-at)/8 {
		return g, corrupt("a group of %d children at %#x", n, at)
	}
	g.children = f.b[at+8:][:n*8]
	return g, nil
}

func (g group) len() int { return len(g.children) / 8 }

func (g group) offset(i int) uint64 { return binary.LittleEndian.Uint64(g.children[8*i:]) }

func (g group) isData(i int) bool { return i >= 0 && i < g.len() && g.offset(i)&dataBit != 0 }

func (g group) group(i int) (group, error) {
	if i < 0 || i >= g.len() || g.isData(i) {
		return group{}, corrupt("child %d of %d is not a group", i, g.len())
	}
	return g.f.group(g.offset(i))
}

func (g group) data(i int) ([]byte, error) {
	if !g.isData(i) {
		return nil, corrupt("child %d of %d is not data", i, g.len())
	}
	at, size := g.offset(i)&^dataBit, uint64(len(g.f.b))
	if at == 0 {
		return nil, nil
	}
	if at < 16 || at > size-8 {
		return nil, corrupt("data at %#x of %#x", at, size)
	}
	n := binary.LittleEndian.Uint64(g.f.b[at:])
	if n > size-8-at {
		return nil, corrupt("%d bytes of data at %#x", n, at)
	}
	return g.f.b[at+8:][:n], nil
}

// head reads the last child of a group: the list of what the others are. A
// writer gives each group its own list, so they fit into the file together.
// Small files that share one many times would take gigabytes.
func (g group) head() ([]byte, error) {
	b, err := g.data(g.len() - 1)
	if err != nil {
		return nil, err
	}
	if g.f.heads += len(b); g.f.heads > len(g.f.b) {
		return nil, corrupt("lists of objects and properties that are longer than the file")
	}
	return b, nil
}

// path is that of an object or property below dir.
func (f *file) path(dir, name string) (string, error) {
	if f.paths += len(dir) + 1 + len(name); f.paths > maxPaths {
		return "", corrupt("paths of more than %d bytes", maxPaths)
	}
	return dir + "/" + name, nil
}

// Archive is an open cache. It keeps the file's bytes.
type Archive struct {
	Root     *Object
	Metadata Metadata
	sampling []Sampling
	metadata []Metadata
}

// Metadata is what the writer says about an object or property.
type Metadata map[string]string

func parseMetadata(s string) Metadata {
	m := Metadata{}
	for part := range strings.SplitSeq(s, ";") {
		if k, v, ok := strings.Cut(part, "="); ok {
			m[k] = v
		}
	}
	return m
}

// Sampling is when the samples of a property are.
type Sampling struct {
	times []float64
	cycle float64 // seconds from one round of times to the next, 0 if they do not repeat
}

// Step is the time between two samples of an even sampling, and 0 for any
// other.
func (s *Sampling) Step() float64 {
	if len(s.times) == 1 {
		return s.cycle
	}
	return 0
}

// At is the time of sample i in seconds.
func (s *Sampling) At(i int) float64 {
	n := len(s.times)
	if n == 0 {
		return 0
	}
	if s.cycle == 0 {
		return s.times[min(i, n-1)]
	}
	return s.times[i%n] + float64(float64(i/n)*s.cycle)
}

// reader takes numbers off a block.
type reader struct {
	b   []byte
	bad bool
}

func (r *reader) take(n uint64) []byte {
	if n > uint64(len(r.b)) {
		r.b, r.bad = nil, true
		return nil
	}
	out := r.b[:n]
	r.b = r.b[n:]
	return out
}

func (r *reader) u32() uint32 {
	if b := r.take(4); b != nil {
		return binary.LittleEndian.Uint32(b)
	}
	return 0
}

func (r *reader) f64() float64 {
	if b := r.take(8); b != nil {
		return math.Float64frombits(binary.LittleEndian.Uint64(b))
	}
	return 0
}

// sized reads a number of one, two or four bytes.
func (r *reader) sized(hint uint32) uint32 {
	switch hint {
	case 0:
		if b := r.take(1); b != nil {
			return uint32(b[0])
		}
	case 1:
		if b := r.take(2); b != nil {
			return uint32(binary.LittleEndian.Uint16(b))
		}
	case 2:
		return r.u32()
	default:
		r.b, r.bad = nil, true
	}
	return 0
}

// Open reads the tree of objects. The samples are read when they are asked
// for.
func Open(b []byte) (*Archive, error) {
	if len(b) >= 8 && string(b[:8]) == "\x89HDF\r\n\x1a\n" {
		return nil, ErrHDF5
	}
	if len(b) < 16 || string(b[:5]) != "Ogawa" {
		return nil, corrupt("no Ogawa header")
	}
	if b[5] != 0xff {
		return nil, corrupt("the program that wrote it did not finish")
	}
	if v := binary.BigEndian.Uint16(b[6:]); v != 1 {
		return nil, corrupt("container version %d", v)
	}
	f := &file{b: b}
	root, err := f.group(binary.LittleEndian.Uint64(b[8:]))
	if err != nil {
		return nil, err
	}
	// The children: the version of the archive, that of the library, the top
	// object, metadata, time samplings and shared metadata.
	if root.len() < 6 {
		return nil, corrupt("%d parts", root.len())
	}
	a := &Archive{metadata: []Metadata{{}}}
	text, err := root.data(3)
	if err != nil {
		return nil, err
	}
	a.Metadata = parseMetadata(string(text))
	if text, err = root.data(5); err != nil {
		return nil, err
	}
	for r := (reader{b: text}); len(r.b) > 0; {
		n := r.take(1)[0]
		a.metadata = append(a.metadata, parseMetadata(string(r.take(uint64(n)))))
		if r.bad {
			return nil, corrupt("shared metadata")
		}
	}
	if err := a.readSampling(root); err != nil {
		return nil, err
	}
	top, err := root.group(2)
	if err != nil {
		return nil, err
	}
	a.Root = &Object{Name: "ABC", archive: a}
	return a, a.Root.read(top, 0)
}

func (a *Archive) readSampling(root group) error {
	b, err := root.data(4)
	if err != nil {
		return err
	}
	for r := (reader{b: b}); len(r.b) > 0; {
		r.u32() // the most samples of any property that uses it
		s := Sampling{cycle: r.f64()}
		n := r.u32()
		times := reader{b: r.take(uint64(n) * 8)}
		if r.bad || n == 0 {
			return corrupt("time samplings")
		}
		for len(times.b) > 0 {
			t := times.f64()
			if math.IsNaN(t) || math.IsInf(t, 0) || len(s.times) > 0 && t < s.times[len(s.times)-1] {
				return corrupt("times out of order")
			}
			s.times = append(s.times, t)
		}
		if s.cycle >= math.MaxFloat64/33 { // written for times that do not repeat
			s.cycle = 0
		} else if !(s.cycle > 0) {
			return corrupt("a time sampling that repeats after %g seconds", s.cycle)
		}
		a.sampling = append(a.sampling, s)
	}
	if len(a.sampling) == 0 {
		a.sampling = []Sampling{{times: []float64{0}, cycle: 1}}
	}
	return nil
}

// Object is a node of the tree.
type Object struct {
	Name, Path string
	Metadata   Metadata
	Children   []*Object
	Properties []*Property
	archive    *Archive
}

// Schema is the kind of object, such as "AbcGeom_PolyMesh_v1".
func (o *Object) Schema() string { return o.Metadata["schema"] }

// Property returns the property at a path of names, or nil.
func (o *Object) Property(names ...string) *Property { return find(o.Properties, names) }

func find(list []*Property, names []string) *Property {
	for _, p := range list {
		if len(names) > 0 && p.Name == names[0] {
			if len(names) == 1 {
				return p
			}
			return find(p.Children, names[1:])
		}
	}
	return nil
}

func (a *Archive) shared(i uint32) (Metadata, error) {
	if int64(i) >= int64(len(a.metadata)) {
		return nil, corrupt("metadata %d of %d", i, len(a.metadata))
	}
	return a.metadata[i], nil
}

// read fills in the object from its group: its properties, a group for each
// child, and the children's names.
func (o *Object) read(g group, depth int) error {
	if depth > maxDepth {
		return corrupt("objects nested more than %d deep", maxDepth)
	}
	n := g.len()
	if n == 0 {
		return nil
	}
	if !g.isData(0) {
		props, err := g.group(0)
		if err != nil {
			return err
		}
		if o.Properties, err = o.archive.properties(props, o.Path, depth); err != nil {
			return err
		}
	}
	if !g.isData(n - 1) {
		return nil
	}
	b, err := g.head()
	if err != nil || len(b) <= 32 {
		return err // two hashes and no child
	}
	for r := (reader{b: b[:len(b)-32]}); len(r.b) > 0; {
		c := &Object{Name: string(r.take(uint64(r.u32()))), archive: o.archive}
		if c.Path, err = g.f.path(o.Path, c.Name); err != nil {
			return err
		}
		if index := r.sized(0); index == 0xff {
			c.Metadata = parseMetadata(string(r.take(uint64(r.u32()))))
		} else if c.Metadata, err = o.archive.shared(index); err != nil {
			return err
		}
		if r.bad {
			return corrupt("the names of the children of %q", o.Path)
		}
		group, err := g.group(len(o.Children) + 1)
		if err != nil {
			return err
		}
		if err := c.read(group, depth+1); err != nil {
			return err
		}
		o.Children = append(o.Children, c)
	}
	return nil
}

// Type is the type of a property's numbers.
type Type uint8

// The types, as the file numbers them.
const (
	Bool Type = iota
	Uint8
	Int8
	Uint16
	Int16
	Uint32
	Int32
	Uint64
	Int64
	Float16
	Float32
	Float64
	String
	WideString
)

var typeBytes = [...]int{1, 1, 1, 2, 2, 4, 4, 8, 8, 2, 4, 8, 0, 0}

// Property is a value over time, an array of values over time, or a set of
// properties.
type Property struct {
	Name     string
	Metadata Metadata
	Children []*Property // of a set
	Set      bool
	Array    bool
	Type     Type
	Extent   int // numbers in one value, such as 3 for a point
	Samples  int
	Sampling *Sampling

	path        string
	first, last uint32 // samples between which the value changes
	group       group
}

// Child returns the property at a path of names inside a set, or nil.
func (p *Property) Child(names ...string) *Property { return find(p.Children, names) }

func (a *Archive) properties(g group, path string, depth int) ([]*Property, error) {
	if depth > maxDepth {
		return nil, corrupt("properties nested more than %d deep", maxDepth)
	}
	n := g.len()
	if n == 0 || !g.isData(n-1) {
		return nil, nil
	}
	b, err := g.head()
	if err != nil {
		return nil, err
	}
	var out []*Property
	for r := (reader{b: b}); len(r.b) > 0; {
		info := r.u32()
		hint := info >> 2 & 3
		p := &Property{Set: info&3 == 0, Array: info&2 != 0}
		if !p.Set {
			p.Type, p.Extent = Type(info>>4&15), int(info>>12&0xff)
			if int(p.Type) >= len(typeBytes) || p.Extent == 0 {
				return nil, corrupt("a property of type %d with %d numbers in %q", p.Type, p.Extent, path)
			}
			next := r.sized(hint)
			switch {
			case info&0x200 != 0:
				p.first, p.last = r.sized(hint), r.sized(hint)
			case info&0x800 == 0 && next > 0:
				p.first, p.last = 1, next-1
			}
			sampling := uint32(0)
			if info&0x100 != 0 {
				sampling = r.sized(hint)
			}
			if int64(sampling) >= int64(len(a.sampling)) || next > 1<<28 {
				return nil, corrupt("a property with %d samples and time sampling %d in %q", next, sampling, path)
			}
			p.Samples, p.Sampling = int(next), &a.sampling[sampling]
		}
		p.Name = string(r.take(uint64(r.sized(hint))))
		if p.path, err = g.f.path(path, p.Name); err != nil {
			return nil, err
		}
		if index := info >> 20 & 0xff; index == 0xff {
			p.Metadata = parseMetadata(string(r.take(uint64(r.sized(hint)))))
		} else if p.Metadata, err = a.shared(index); err != nil {
			return nil, err
		}
		if r.bad {
			return nil, corrupt("the properties of %q", path)
		}
		if p.group, err = g.group(len(out)); err != nil {
			return nil, err
		}
		if p.Set {
			if p.Children, err = a.properties(p.group, p.path, depth+1); err != nil {
				return nil, err
			}
		}
		out = append(out, p)
	}
	return out, nil
}

// Constant reports whether every sample has the same value.
func (p *Property) Constant() bool { return p.Samples <= 1 || p.first == 0 && p.last == 0 }

// Same reports whether samples i and j have the same value because the file
// has it once.
func (p *Property) Same(i, j int) bool { return p.stored(i) == p.stored(j) }

// stored is where in the file sample i is. Equal ones at the start and end
// are there once.
func (p *Property) stored(i int) int {
	at := uint32(min(max(i, 0), p.Samples-1))
	switch {
	case p.Constant() || at < p.first:
		return 0
	case at >= p.last:
		return int(p.last-p.first) + 1
	}
	return int(at-p.first) + 1
}

// Bytes returns the numbers of sample i, little-endian.
func (p *Property) Bytes(i int) ([]byte, error) {
	if p.Set || p.Samples == 0 {
		return nil, corrupt("%q has no samples", p.path)
	}
	at := p.stored(i)
	if p.Array {
		at *= 2 // the dimensions follow each one
	}
	b, err := p.group.data(at)
	if err != nil {
		return nil, fmt.Errorf("%q: %w", p.path, err)
	}
	if len(b) == 0 {
		return nil, nil
	}
	if len(b) < keyBytes {
		return nil, corrupt("%q has a sample of %d bytes", p.path, len(b))
	}
	b = b[keyBytes:]
	if n := typeBytes[p.Type] * p.Extent; n > 0 && (len(b)%n != 0 || !p.Array && len(b) != n) {
		return nil, corrupt("%q has a sample of %d bytes for values of %d", p.path, len(b), n)
	}
	return b, nil
}

// Floats appends the numbers of sample i to dst.
func (p *Property) Floats(dst []float32, i int) ([]float32, error) {
	b, err := p.Bytes(i)
	if err != nil {
		return dst, err
	}
	le := binary.LittleEndian
	switch p.Type {
	case Float16:
		for ; len(b) >= 2; b = b[2:] {
			dst = append(dst, half(le.Uint16(b)))
		}
	case Float32:
		for ; len(b) >= 4; b = b[4:] {
			dst = append(dst, math.Float32frombits(le.Uint32(b)))
		}
	case Float64:
		for ; len(b) >= 8; b = b[8:] {
			dst = append(dst, float32(math.Float64frombits(le.Uint64(b))))
		}
	default:
		return dst, corrupt("%q holds no floating-point numbers", p.path)
	}
	return dst, nil
}

// Doubles returns the numbers of sample i.
func (p *Property) Doubles(i int) ([]float64, error) {
	if p.Type != Float64 {
		f, err := p.Floats(nil, i)
		out := make([]float64, len(f))
		for k, x := range f {
			out[k] = float64(x)
		}
		return out, err
	}
	b, err := p.Bytes(i)
	out := make([]float64, len(b)/8)
	for k := range out {
		out[k] = math.Float64frombits(binary.LittleEndian.Uint64(b[8*k:]))
	}
	return out, err
}

// Ints returns the 32-bit integers of sample i.
func (p *Property) Ints(i int) ([]int32, error) {
	if p.Type != Int32 && p.Type != Uint32 {
		return nil, corrupt("%q holds no 32-bit integers", p.path)
	}
	b, err := p.Bytes(i)
	out := make([]int32, len(b)/4)
	for k := range out {
		out[k] = int32(binary.LittleEndian.Uint32(b[4*k:]))
	}
	return out, err
}

// half converts a 16-bit float.
func half(h uint16) float32 {
	sign, exp, frac := uint32(h&0x8000)<<16, uint32(h>>10&31), uint32(h&0x3ff)
	switch exp {
	case 0:
		return math.Float32frombits(sign|0x3f800000) * float32(frac) / (1 << 24)
	case 31:
		return math.Float32frombits(sign | 0x7f800000 | frac<<13)
	}
	return math.Float32frombits(sign | (exp+112)<<23 | frac<<13)
}
