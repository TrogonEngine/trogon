package render

import (
	"encoding/binary"
	"hash/crc32"
	"math"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestVisibilityStorage(t *testing.T) {
	type v = mgl32.Vec3
	a, b := v{0, 0, -3}, v{0, 0, 3}
	cells := []VisibilityBox{{a, a}, {b, b}}
	wall := VisibilityBox{v{-2, -2, 0}, v{2, 2, 0}}
	objects := make([]VisibilityBox, 65)
	for i := range objects {
		objects[i] = cells[i%2]
	}
	set, err := BakeVisibility(cells, objects, []VisibilityBox{wall})
	if err != nil {
		t.Fatal(err)
	}
	data, err := set.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	buf := slices.Clone(data)
	loaded, err := ReadVisibility(buf)
	if err != nil {
		t.Fatal(err)
	}
	clear(buf)
	items := make([]gfx.Instance, len(objects))
	items[64].Mesh = 123
	if got := loaded.AppendVisible(nil, items, a); len(got) != 33 || got[32].Mesh != 123 {
		t.Fatalf("last visibility word lost: %v", got)
	}
	if got := loaded.AppendVisible(nil, items, b); len(got) != 32 {
		t.Fatalf("bad second cell: %v", got)
	}
	badSize, badBits, badCell := slices.Clone(data), slices.Clone(data), slices.Clone(data)
	binary.LittleEndian.PutUint64(badSize[4:], math.MaxUint64)
	badBits[36] ^= 1
	binary.LittleEndian.PutUint32(badCell[12:], math.Float32bits(float32(math.NaN())))
	end := len(data) - 4
	binary.LittleEndian.PutUint32(badCell[end:], crc32.ChecksumIEEE(badCell[:end]))
	for i, bad := range [][]byte{nil, data[:end], badSize, badBits, badCell} {
		if set, err := ReadVisibility(bad); err == nil || len(set.AppendVisible(nil, items, b)) != len(items) {
			t.Fatalf("damaged cache %d did not fail open", i)
		}
	}
}

func TestBakeVisibility(t *testing.T) {
	type v = mgl32.Vec3
	cells := []VisibilityBox{{v{-1, -1, -4}, v{1, 1, -2}}, {v{-1, -1, 2}, v{1, 1, 4}}}
	wall := VisibilityBox{v{-2, -2, 0}, v{2, 2, 0}}
	objects := []VisibilityBox{cells[1], cells[0], {v{0, 0, 2}, v{6, 1, 4}}, {v{0, 0, -1}, v{1, 1, 3}}}
	set, err := BakeVisibility(cells, objects, []VisibilityBox{wall})
	if err != nil {
		t.Fatal(err)
	}
	items := []gfx.Instance{{Mesh: 1}, {Mesh: 2}, {Mesh: 3}, {Mesh: 4}}
	a, b := v{0, 0, -3}, v{0, 0, 3}
	if got := set.AppendVisible(nil, items, a); len(got) != 3 || got[0].Mesh != 2 {
		t.Fatal(got)
	}
	if got := set.AppendVisible(nil, items, b); len(got) != 3 || got[1].Mesh != 3 {
		t.Fatal(got)
	}
	if len(set.AppendVisible(nil, items, a, b)) != 4 || len(set.AppendVisible(nil, items, v{})) != 4 {
		t.Fatal("missing visible instances")
	}
	left, right := wall, wall
	left.Max[0], right.Min[0] = -.1, .1
	open, err := BakeVisibility(cells, objects, []VisibilityBox{left, right})
	if err != nil || len(open.AppendVisible(nil, items, a)) != 4 {
		t.Fatal("culled through doorway", err)
	}
}
