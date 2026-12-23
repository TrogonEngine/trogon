package assets

import (
	"fmt"
	"math"
)

// ChunkModelLights lists light instances in ascending node order.
var ChunkModelLights = TagOf("LGHT")

// ModelLightKind identifies the distribution of an imported punctual light.
type ModelLightKind uint32

const (
	ModelLightPoint ModelLightKind = iota
	ModelLightSpot
	ModelLightDirectional
)

// ModelLight is attached to a node. Directional and spot lights shine along
// local -Z. The transform supplies position and orientation, never intensity.
type ModelLight struct {
	Name         string
	Kind         ModelLightKind
	Color        [3]float32 // linear RGB, each channel in [0, 1]
	Intensity    float32    // candela for point/spot, lux for directional
	Range        float32    // metres, zero for an unspecified range
	Inner, Outer float32    // spot cone half-angles in radians
}

// Validate checks the light independently of its node.
func (l ModelLight) Validate() error {
	if l.Kind > ModelLightDirectional {
		return fmt.Errorf("%w: unknown light kind %d", ErrCorrupt, l.Kind)
	}
	for _, c := range l.Color {
		if !(c >= 0 && c <= 1) {
			return fmt.Errorf("%w: light color outside [0,1]", ErrCorrupt)
		}
	}
	if !(l.Intensity >= 0 && l.Intensity <= math.MaxFloat32) {
		return fmt.Errorf("%w: invalid light intensity", ErrCorrupt)
	}
	if !(l.Range >= 0 && l.Range <= math.MaxFloat32) || (l.Kind == ModelLightDirectional && l.Range != 0) {
		return fmt.Errorf("%w: invalid light range", ErrCorrupt)
	}
	if l.Kind == ModelLightSpot {
		if !(0 <= l.Inner && l.Inner < l.Outer && l.Outer <= math.Pi/2) {
			return fmt.Errorf("%w: invalid spot cone", ErrCorrupt)
		}
	} else if l.Inner != 0 || l.Outer != 0 {
		return fmt.Errorf("%w: cone requires a spot light", ErrCorrupt)
	}
	return nil
}

func (m *Model) encodeLights() []byte {
	var e enc
	for i, n := range m.Nodes {
		l := n.Light
		if l == nil {
			continue
		}
		e.u32(uint32(i))
		e.u32(uint32(l.Kind))
		e.str(l.Name)
		for _, c := range l.Color {
			e.f32(c)
		}
		e.f32(l.Intensity)
		e.f32(l.Range)
		e.f32(l.Inner)
		e.f32(l.Outer)
	}
	return e.b
}

func (m *Model) decodeLights(raw []byte, lim Limits) error {
	d := dec{b: raw, maxStr: lim.MaxStringBytes}
	var next uint64
	// Each record consumes at least 40 bytes and one distinct model node.
	for d.off < len(raw) && d.err == nil {
		i := uint64(d.u32())
		if i < next || i >= uint64(len(m.Nodes)) {
			d.fail("invalid light node %d", i)
			break
		}
		next = i + 1
		l := &ModelLight{Kind: ModelLightKind(d.u32()), Name: d.str()}
		for j := range l.Color {
			l.Color[j] = d.f32()
		}
		l.Intensity, l.Range = d.f32(), d.f32()
		l.Inner, l.Outer = d.f32(), d.f32()
		m.Nodes[i].Light = l
	}
	return d.err
}
