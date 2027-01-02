package gfx

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
)

func morphNames(n int) []string {
	names := make([]string, n)
	for i := range names {
		names[i] = fmt.Sprintf("shape/%d", i)
	}
	return names
}

func TestMorphWeights(t *testing.T) {
	m, err := NewMorphWeights(morphNames(MaxMorphWeights)...)
	if err != nil {
		t.Fatal(err)
	}
	if m.Len() != MaxMorphWeights {
		t.Fatalf("%d targets", m.Len())
	}
	for i, n := range morphNames(MaxMorphWeights) {
		if m.Index(n) != i || m.At(i) != 0 || !m.Set(n, float32(i)+0.5) {
			t.Fatalf("target %q is at %d with weight %v", n, m.Index(n), m.At(i))
		}
	}
	for i := range MaxMorphWeights {
		if m.At(i) != float32(i)+0.5 {
			t.Errorf("weight %d is %v: two targets share a field", i, m.At(i))
		}
	}
	before := m
	if m.Set("no such shape", 1) || m.Set(strings.Repeat("x", core.MaxTextLen+1), 1) || m != before {
		t.Error("an unknown name changed a weight")
	}
	if d := DefaultMorphWeights(); d.Len() != 0 || d.Set("shape/0", 1) || d.Targets.Element() != core.KindText {
		t.Errorf("default %+v", d)
	}
}

func TestNewMorphWeightsRejects(t *testing.T) {
	for name, names := range map[string][]string{
		"too many": morphNames(MaxMorphWeights + 1),
		"empty":    {"a", ""},
		"repeated": {"a", "b", "a"},
		"invalid":  {"a\xff"},
		"too long": {strings.Repeat("x", core.MaxTextLen+1)},
	} {
		if _, err := NewMorphWeights(names...); err == nil || !strings.HasPrefix(err.Error(), "gfx: ") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAddMorphs(t *testing.T) {
	var p FramePacket
	a := p.AddMorphs([]float32{0, 0.5, 0, -1})
	b := p.AddMorphs([]float32{0, 0})
	c := p.AddMorphs([]float32{2})
	if a != (MorphRange{0, 2}) || b.Count != 0 || c != (MorphRange{2, 1}) {
		t.Fatalf("ranges %v %v %v", a, b, c)
	}
	want := []MorphWeight{{1, 0.5}, {3, -1}, {0, 2}}
	for i, w := range want {
		if p.Morphs[i] != w {
			t.Errorf("weight %d is %v, want %v", i, p.Morphs[i], w)
		}
	}
	p.Reset()
	if len(p.Morphs) != 0 || cap(p.Morphs) < 3 {
		t.Errorf("after reset: length %d, capacity %d", len(p.Morphs), cap(p.Morphs))
	}
}

func TestMorphWeightsAllocateNothing(t *testing.T) {
	m, err := NewMorphWeights(morphNames(52)...)
	if err != nil {
		t.Fatal(err)
	}
	weights := make([]float32, 52)
	var p FramePacket
	p.AddMorphs([]float32{1, 1, 1, 1})
	if n := testing.AllocsPerRun(100, func() {
		p.Reset()
		m.Set("shape/51", 1)
		m.SetAt(3, float32(math.Pi))
		for i := range weights {
			weights[i] = m.At(i)
		}
		p.AddMorphs(weights)
	}); n != 0 {
		t.Errorf("%v allocations", n)
	}
	if len(p.Morphs) != 2 {
		t.Errorf("%v", p.Morphs)
	}
}

// Weights that another package computes, such as characters.Weight of a
// character's animation, go to an entity by name.
func ExampleMorphWeights() {
	type weight struct {
		Morph string
		Value float64
	}
	frame := []weight{{"blink", 1}, {"smile", 0.25}}

	face, err := NewMorphWeights("smile", "blink", "jaw open")
	if err != nil {
		panic(err)
	}
	for _, w := range frame {
		face.Set(w.Morph, float32(w.Value))
	}
	face.Set("jaw open", 0.5) // gameplay has the last word
	fmt.Println(face.At(0), face.At(1), face.At(2))
	// Output: 0.25 1 0.5
}

func BenchmarkMorphWeightsSet(b *testing.B) {
	m, _ := NewMorphWeights(morphNames(52)...)
	b.ReportAllocs()
	for b.Loop() {
		m.Set("shape/51", 1)
	}
}
