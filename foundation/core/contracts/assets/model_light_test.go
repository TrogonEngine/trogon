package assets

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"reflect"
	"testing"
)

func TestModelLights(t *testing.T) {
	guid, lim := NewGUID(), DefaultLimits()
	m := &Model{Nodes: []ModelNode{
		{Parent: -1},
		{Parent: 0, Mesh: NewGUID(), Light: &ModelLight{Name: "lamp", Kind: ModelLightPoint, Intensity: 4, Color: [3]float32{1, .2, .7}}},
		{Parent: 0, Light: &ModelLight{Kind: ModelLightSpot, Range: 6, Inner: .3, Outer: math.Pi / 2}},
		{Parent: -1, Light: &ModelLight{Kind: ModelLightDirectional, Intensity: 0}},
	}}
	encoded := EncodeModel(guid, m)
	id, got, err := DecodeModel(encoded, lim)
	if err != nil || id != guid || !reflect.DeepEqual(got, m) || !bytes.Equal(encoded, EncodeModel(id, got)) {
		t.Fatalf("model lights round trip changed data: %+v, %v", got, err)
	}
	lim.MaxStringBytes = 3
	if _, _, err := DecodeModel(encoded, lim); !errors.Is(err, ErrLimit) {
		t.Fatalf("light name limit: %v", err)
	}
	m.Nodes = m.Nodes[:1]
	c, err := DecodeContainer(EncodeModel(guid, m), DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Chunk(ChunkModelLights); ok {
		t.Fatal("wrote an empty light chunk")
	}
}

func TestBadModelLights(t *testing.T) {
	for _, l := range []ModelLight{
		{Kind: 3}, {Color: [3]float32{0, 0, 1.01}}, {Color: [3]float32{float32(math.NaN())}},
		{Intensity: -1}, {Intensity: float32(math.Inf(1))}, {Range: -1}, {Kind: ModelLightDirectional, Range: 1},
		{Outer: 1}, {Kind: ModelLightSpot, Inner: 1, Outer: 1}, {Kind: ModelLightSpot, Outer: 1.6},
	} {
		m := &Model{Nodes: []ModelNode{{Parent: -1, Light: &l}}}
		if _, _, err := DecodeModel(EncodeModel(NewGUID(), m), DefaultLimits()); !errors.Is(err, ErrCorrupt) {
			t.Errorf("invalid light %+v returned %v", l, err)
		}
	}
	m := &Model{Nodes: []ModelNode{{Parent: -1, Light: &ModelLight{Name: "lamp"}}}}
	b := m.encodeLights()
	check := func(raw []byte) {
		t.Helper()
		var dst = Model{Nodes: make([]ModelNode, 1)}
		if err := dst.decodeLights(raw, DefaultLimits()); !errors.Is(err, ErrCorrupt) {
			t.Fatalf("malformed light chunk (%d bytes): %v", len(raw), err)
		}
	}
	for i := 1; i < len(b); i++ {
		check(b[:i])
	}
	check(append(bytes.Clone(b), b...))
	binary.LittleEndian.PutUint32(b, 1)
	check(b)
}
