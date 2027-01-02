// Package abctest writes small Alembic files for tests, following the same
// description of the format as package
package abctest

import (
	"bytes"
	"encoding/binary"
	"math"
)

// Type is the type of a property's numbers, as a file holds it.
type Type uint8

// The types that the tests write.
const (
	Bool    Type = 0
	Uint8   Type = 1
	Uint32  Type = 5
	Int32   Type = 6
	Float32 Type = 10
	Float64 Type = 11
)

// Prop is a property. Without samples it is a set of others.
type Prop struct {
	Name, Metadata string
	Array          bool
	Type           Type
	Extent         int
	Sampling       int
	Samples        [][]byte
	Children       []Prop
}

// Object is a node of the tree.
type Object struct {
	Name, Metadata string
	Props          []Prop
	Children       []Object
}

// Times is a time sampling: Step seconds between samples, or the given times
// if Step is 0.
type Times struct {
	Start, Step float64
	Times       []float64
}

// F32, F64, I32 and U8 are samples of numbers.
func F32(v ...float32) []byte {
	var b []byte
	for _, x := range v {
		b = binary.LittleEndian.AppendUint32(b, math.Float32bits(x))
	}
	return b
}

// F64 is a sample of doubles.
func F64(v ...float64) []byte {
	var b []byte
	for _, x := range v {
		b = binary.LittleEndian.AppendUint64(b, math.Float64bits(x))
	}
	return b
}

// I32 is a sample of integers.
func I32(v ...int32) []byte {
	var b []byte
	for _, x := range v {
		b = binary.LittleEndian.AppendUint32(b, uint32(x))
	}
	return b
}

type writer struct{ b []byte }

const dataBit = 1 << 63

func (w *writer) data(parts ...[]byte) uint64 {
	n := 0
	for _, p := range parts {
		n += len(p)
	}
	if n == 0 {
		return dataBit
	}
	at := uint64(len(w.b))
	w.b = binary.LittleEndian.AppendUint64(w.b, uint64(n))
	for _, p := range parts {
		w.b = append(w.b, p...)
	}
	return at | dataBit
}

func (w *writer) group(children ...uint64) uint64 {
	if len(children) == 0 {
		return 0
	}
	at := uint64(len(w.b))
	w.b = binary.LittleEndian.AppendUint64(w.b, uint64(len(children)))
	for _, c := range children {
		w.b = binary.LittleEndian.AppendUint64(w.b, c)
	}
	return at
}

func u32(v int) []byte { return binary.LittleEndian.AppendUint32(nil, uint32(v)) }

// props writes a set of properties and returns its group.
func (w *writer) props(list []Prop) uint64 {
	if len(list) == 0 {
		return 0
	}
	var children []uint64
	var head []byte
	for _, p := range list {
		const hint = 1 // sizes of two bytes
		info := uint32(hint)<<2 | 0xff<<20
		if len(p.Samples) == 0 {
			children = append(children, w.props(p.Children))
			head = append(head, u32(int(info))...)
		} else {
			first, last := 0, 0
			for i := 1; i < len(p.Samples); i++ {
				if !bytes.Equal(p.Samples[i], p.Samples[i-1]) {
					if last = i; first == 0 {
						first = i
					}
				}
			}
			var group []uint64
			for i, s := range p.Samples {
				if i > 0 && (i < first || i > last || last == 0) {
					continue
				}
				group = append(group, w.data(make([]byte, 16), s))
				if p.Array {
					group = append(group, dataBit) // as many as there is data for
				}
			}
			children = append(children, w.group(group...))
			info |= 1
			if p.Array {
				info = info&^1 | 2
			}
			info |= uint32(p.Type)<<4 | uint32(p.Extent)<<12
			tail := binary.LittleEndian.AppendUint16(nil, uint16(len(p.Samples)))
			switch {
			case last == 0:
				info |= 0x800
			case first != 1 || last != len(p.Samples)-1:
				info |= 0x200
				tail = binary.LittleEndian.AppendUint16(binary.LittleEndian.AppendUint16(tail, uint16(first)), uint16(last))
			}
			if p.Sampling != 0 {
				info |= 0x100
				tail = binary.LittleEndian.AppendUint16(tail, uint16(p.Sampling))
			}
			head = append(append(head, u32(int(info))...), tail...)
		}
		for _, s := range []string{p.Name, p.Metadata} {
			head = append(binary.LittleEndian.AppendUint16(head, uint16(len(s))), s...)
		}
	}
	return w.group(append(children, w.data(head))...)
}

func (w *writer) object(o *Object) uint64 {
	children := []uint64{w.props(o.Props)}
	var head []byte
	for i := range o.Children {
		c := &o.Children[i]
		children = append(children, w.object(c))
		head = append(append(head, u32(len(c.Name))...), c.Name...)
		head = append(append(append(head, 0xff), u32(len(c.Metadata))...), c.Metadata...)
	}
	return w.group(append(children, w.data(head, make([]byte, 32)))...)
}

// Write returns a file with the objects at the top.
func Write(times []Times, objects ...Object) []byte {
	w := &writer{b: []byte("Ogawa\xff\x00\x01\x00\x00\x00\x00\x00\x00\x00\x00")}
	top := w.object(&Object{Children: objects})
	var sampling []byte
	for _, t := range append([]Times{{Step: 1}}, times...) {
		list, step := t.Times, t.Step
		if step == 0 {
			step = math.MaxFloat64 / 32
		} else {
			list = []float64{t.Start}
		}
		sampling = append(append(append(sampling, u32(1)...), F64(step)...), u32(len(list))...)
		sampling = append(sampling, F64(list...)...)
	}
	root := w.group(w.data(u32(0)), w.data(u32(10803)), top, w.data([]byte("_ai_Application=abctest")), w.data(sampling), dataBit)
	binary.LittleEndian.PutUint64(w.b[8:], root)
	return w.b
}

// Mesh is a polygon mesh object with positions over time.
func Mesh(name string, sampling int, counts, indices []int32, extra []Prop, positions ...[]byte) Object {
	return Object{Name: name, Metadata: "schema=AbcGeom_PolyMesh_v1", Props: []Prop{{Name: ".geom", Metadata: "schema=AbcGeom_PolyMesh_v1", Children: append([]Prop{
		{Name: "P", Metadata: "geoScope=vtx;interpretation=point", Array: true, Type: Float32, Extent: 3, Sampling: sampling, Samples: positions},
		{Name: ".faceIndices", Array: true, Type: Int32, Extent: 1, Samples: [][]byte{I32(indices...)}},
		{Name: ".faceCounts", Array: true, Type: Int32, Extent: 1, Samples: [][]byte{I32(counts...)}},
	}, extra...)}}}
}

// Xform is a transform object. ops are pairs of an operation's number and
// its hint, as the file has them, and vals the numbers over time.
func Xform(name string, sampling int, ops []byte, channels int, vals [][]byte, children ...Object) Object {
	return Object{Name: name, Metadata: "schema=AbcGeom_Xform_v3", Children: children, Props: []Prop{{Name: ".xform", Metadata: "schema=AbcGeom_Xform_v3", Children: []Prop{
		{Name: ".inherits", Type: Bool, Extent: 1, Samples: [][]byte{{1}}},
		{Name: ".ops", Type: Uint8, Extent: len(ops), Samples: [][]byte{ops}},
		{Name: ".vals", Type: Float64, Extent: channels, Sampling: sampling, Samples: vals},
	}}}}
}
