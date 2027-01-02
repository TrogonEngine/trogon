package film

import (
	"bytes"
	"io"
	"math"
	"testing"

	"github.com/trogonengine/trogon/graphics/render"
)

func TestDeepEXR(t *testing.T) {
	f := &render.ReferenceFrame{Width: 2, Height: 2, Deep: [][]render.DeepSample{
		{{Z: 1, ZBack: 2, Alpha: .25, Color: [3]float32{.2, .1, .5}}, {Z: 4, ZBack: 4, Alpha: 1, Color: [3]float32{1, .2, .3}}},
		nil,
		{{Z: 2, ZBack: 2, Alpha: .5, Color: [3]float32{1, 2, 3}}},
		{{Z: 5, ZBack: 5, Alpha: 1, Color: [3]float32{1, 0, 0}}},
	}}
	var b bytes.Buffer
	if err := DeepEXR(&b, f); err != nil {
		t.Fatal(err)
	}
	data := b.Bytes()
	if le.Uint32(data[4:]) != 0x802 {
		t.Fatal("missing deep flag")
	}
	cursor := 8
	for data[cursor] != 0 {
		for range 2 {
			cursor += bytes.IndexByte(data[cursor:], 0) + 1
		}
		cursor += 4 + int(le.Uint32(data[cursor:]))
	}
	cursor++
	for y := range 2 {
		off := int(le.Uint64(data[cursor+8*y:]))
		if off != cursor+16+y*(28+8+48) {
			t.Fatal("offset", off)
		}
		row := data[off:]
		if le.Uint32(row) != uint32(y) || le.Uint64(row[4:]) != 8 || le.Uint64(row[12:]) != 48 || le.Uint64(row[20:]) != 48 || le.Uint32(row[28:]) != uint32(2-y) || le.Uint32(row[32:]) != 2 {
			t.Fatal("scanline", y)
		}
		if y == 0 {
			for i, v := range []float32{.25, 1, .5, .3, .1, .2, .2, 1, 1, 4, 2, 4} {
				if math.Float32frombits(le.Uint32(row[36+4*i:])) != v {
					t.Fatal("deep sample", i)
				}
			}
		}
	}
	f.Deep[0][1].Z = 1.5
	if err := DeepEXR(io.Discard, f); err == nil {
		t.Fatal("accepted overlap")
	}
	f.Deep[0][1].Z = 4
	f.Deep[0][0].Alpha = float32(math.NaN())
	if err := DeepEXR(io.Discard, f); err == nil {
		t.Fatal("accepted NaN")
	}
}
