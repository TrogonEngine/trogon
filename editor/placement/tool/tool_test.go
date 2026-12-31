package tool

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

func TestBuild(t *testing.T) {
	in, err := ParseInputs([]byte(`{"count":2,"spacing":1.5,"label":"Floor","reverse":true}`))
	if err != nil {
		t.Fatal(err)
	}
	r, err := build(in, func(b *Builder) {
		count := b.Int("count", 4, 1, 1024)
		spacing := b.Number("spacing", 2, 0, 10)
		label := b.Text("label", "Marker")
		if b.Bool("reverse", false) {
			spacing = -spacing
		}
		for i := range count {
			b.Place(label, float64(i)*spacing, 0, 0).Key = fmt.Sprint(i)
		}
	})
	if err != nil || len(r.Objects) != 2 || r.Objects[1].Key != "1" || r.Objects[1].Name != "Floor" || r.Objects[1].Position[0] != -1.5 {
		t.Fatal(r, err)
	}
	r.Parameters[0].Value = float64(4)
	if in.Validate(r.Parameters) == nil {
		t.Fatal("accepted a tool ignoring an override")
	}
}

func TestInvalidDeclarations(t *testing.T) {
	for i, place := range []func(*Builder){
		func(b *Builder) { b.Bool("x", true); b.Bool("x", false) },
		func(b *Builder) { b.Text("../x", "bad") },
		func(b *Builder) { b.Int("count", 5, 1, 2) },
		func(b *Builder) { b.Number("count", 1, 0, math.Inf(1)) },
		func(b *Builder) { b.Text("label", strings.Repeat("x", 256)) },
		func(b *Builder) {
			for i := range 65 {
				b.Bool(fmt.Sprintf("x%d", i), true)
			}
		},
		func(b *Builder) {
			for range MaxObjects + 1 {
				b.Place("", 0, 0, 0)
			}
		},
	} {
		if result, err := build(nil, place); err == nil || len(result.Objects) > 0 {
			t.Errorf("accepted declaration %d", i)
		}
	}
}
