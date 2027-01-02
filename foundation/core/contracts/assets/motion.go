package assets

import (
	"fmt"
	"math"
)

// Motion data is optional. Static models retain their original NODE payload.
var ChunkMotion = TagOf("ANIM")

type Influence struct {
	Joints  [4]uint16 // indices into the binding's palette
	Weights [4]float32
}
type Binding struct {
	Node        uint32        // mesh node
	Joints      []uint32      // model node indices in palette order
	InverseBind [][16]float32 // column major
	Vertices    []Influence   // same vertex order as the mesh
}

type Property uint8

const (
	Translation Property = iota
	Rotation
	Scale
)

type Keyframe struct {
	Tick  float32    // 60 Hz, including sub-tick resampling
	Value [4]float32 // xyz or quaternion xyzw
}
type Channel struct {
	Node uint32
	Path Property
	Step bool
	Keys []Keyframe
}
type Animation struct {
	Name     string
	Duration uint16
	Bounds   AABB
	Channels []Channel
	Morphs   []MorphTrack
}

func finiteMotion(v ...float32) bool {
	for _, f := range v {
		if math.IsNaN(float64(f)) || math.IsInf(float64(f), 0) {
			return false
		}
	}
	return true
}
func (m *Model) validateMotion() error {
	bad := func(what string) error { return fmt.Errorf("%w: model %q invalid %s", ErrCorrupt, m.Name, what) }
	bound := map[uint32]bool{}
	for _, b := range m.Bindings {
		if int64(b.Node) >= int64(len(m.Nodes)) || m.Nodes[b.Node].Mesh.IsZero() || bound[b.Node] || len(b.Joints) == 0 || len(b.Joints) > 65536 || len(b.Joints) != len(b.InverseBind) || len(b.Vertices) == 0 {
			return bad("skin")
		}
		bound[b.Node] = true
		seen := map[uint32]bool{}
		for i, n := range b.Joints {
			if int64(n) >= int64(len(m.Nodes)) || seen[n] || !finiteMotion(b.InverseBind[i][:]...) {
				return bad("joint")
			}
			seen[n] = true
		}
		for _, v := range b.Vertices {
			var total float64
			for i, w := range v.Weights {
				if int(v.Joints[i]) >= len(b.Joints) || !(w >= 0 && w <= 1) {
					return bad("influence")
				}
				total += float64(w)
			}
			if math.Abs(total-1) > 1e-6 {
				return bad("weight sum")
			}
		}
	}
	for _, a := range m.Animations {
		if a.Duration == 0 || len(a.Channels)+len(a.Morphs) == 0 {
			return bad("animation")
		}
		for i, x := range a.Bounds.Min {
			if !(x <= a.Bounds.Max[i]) || !finiteMotion(x, a.Bounds.Max[i]) {
				return bad("clip bounds")
			}
		}
		seen := map[[2]uint32]bool{}
		for _, ch := range a.Channels {
			p := [2]uint32{ch.Node, uint32(ch.Path)}
			if int64(ch.Node) >= int64(len(m.Nodes)) || ch.Path > Scale || len(ch.Keys) == 0 || seen[p] {
				return bad("track")
			}
			seen[p] = true
			prev := float32(-1)
			for _, k := range ch.Keys {
				if !(k.Tick >= 0 && k.Tick > prev && k.Tick <= float32(a.Duration)) || !finiteMotion(k.Value[:]...) {
					return bad("keyframe")
				}
				if ch.Path == Rotation {
					var n float64
					for _, v := range k.Value {
						n += float64(v) * float64(v)
					}
					if math.Abs(n-1) > 1e-4 {
						return bad("rotation")
					}
				}
				prev = k.Tick
			}
		}
	}
	return nil
}
func (m *Model) encodeMotion() []byte {
	var e enc
	e.u32(uint32(len(m.Bindings)))
	for _, b := range m.Bindings {
		e.u32(b.Node)
		e.u32(uint32(len(b.Joints)))
		for j, id := range b.Joints {
			e.u32(id)
			for _, x := range b.InverseBind[j] {
				e.f32(x)
			}
		}
		e.u32(uint32(len(b.Vertices)))
		for _, v := range b.Vertices {
			for _, j := range v.Joints {
				e.u16(j)
			}
			for _, w := range v.Weights {
				e.f32(w)
			}
		}
	}
	e.u32(uint32(len(m.Animations)))
	for _, a := range m.Animations {
		e.str(a.Name)
		e.u16(a.Duration)
		for i := range 3 {
			e.f32(a.Bounds.Min[i])
			e.f32(a.Bounds.Max[i])
		}
		e.u32(uint32(len(a.Channels)))
		for _, ch := range a.Channels {
			e.u32(ch.Node)
			e.u8(uint8(ch.Path))
			e.bool(ch.Step)
			e.u32(uint32(len(ch.Keys)))
			for _, k := range ch.Keys {
				e.f32(k.Tick)
				for _, x := range k.Value {
					e.f32(x)
				}
			}
		}
	}
	return e.b
}
func (m *Model) decodeMotion(data []byte, lim Limits) error {
	d := dec{b: data, maxStr: lim.MaxStringBytes}
	for range d.count("bindings", lim.MaxNodes, 12) {
		b := Binding{Node: d.u32()}
		n := d.count("bones", min(lim.MaxNodes, 65536), 68)
		b.Joints = make([]uint32, n)
		b.InverseBind = make([][16]float32, n)
		for j := range n {
			b.Joints[j] = d.u32()
			for i := range 16 {
				b.InverseBind[j][i] = d.f32()
			}
		}
		b.Vertices = make([]Influence, d.count("skin vertices", lim.MaxVertices, 24))
		for i := range b.Vertices {
			v := &b.Vertices[i]
			for j := range 4 {
				v.Joints[j] = d.u16()
			}
			for j := range 4 {
				v.Weights[j] = d.f32()
			}
		}
		m.Bindings = append(m.Bindings, b)
	}
	for range d.count("animations", lim.MaxGLTFElements, 34) {
		a := Animation{Name: d.str(), Duration: d.u16()}
		for i := range 3 {
			a.Bounds.Min[i] = d.f32()
			a.Bounds.Max[i] = d.f32()
		}
		for range d.count("channels", lim.MaxGLTFElements, 10) {
			ch := Channel{Node: d.u32(), Path: Property(d.u8()), Step: d.bool()}
			ch.Keys = make([]Keyframe, d.count("keys", lim.MaxVertices, 20))
			for i := range ch.Keys {
				k := &ch.Keys[i]
				k.Tick = d.f32()
				for j := range 4 {
					k.Value[j] = d.f32()
				}
			}
			a.Channels = append(a.Channels, ch)
		}
		m.Animations = append(m.Animations, a)
	}
	d.end()
	return d.err
}
