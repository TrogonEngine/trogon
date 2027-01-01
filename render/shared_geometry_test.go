package render

import (
	"errors"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/render/null"
)

type failedIndexUpload struct {
	gfx.Device
	writes int
}

func (d *failedIndexUpload) WriteBuffer(id gfx.BufferID, offset uint64, data []byte) error {
	d.writes++
	if d.writes == 2 {
		return errors.New("failed index transfer")
	}
	return d.Device.WriteBuffer(id, offset, data)
}

func TestSharedGeometryRanges(t *testing.T) {
	d := null.New(null.Config{})
	defer d.Close()
	r := &Renderer{dev: d}
	s := &r.packedShadows
	s.enabled = true
	var meshes [3]mesh
	meshes[1].extra = true
	for i := range meshes {
		m := &meshes[i]
		stride := meshVertexStride
		if m.extra {
			stride = extraStride
		}
		u := MeshUpload{vertices: make([]byte, 5*stride), indices: make([]byte, 36)}
		s.add(r, &u, m)
		v, idx, first, base := r.geometry(m)
		if v == 0 || v != idx || v != s.full.geometry || v == s.geometry || m.shared.size == 0 || uint32(base)*uint32(stride) != m.shared.start*sharedUnit || first*4 != uint32(base+5)*uint32(stride) {
			t.Fatalf("layout %d, range %+v, buffers %d/%d, first %d, base %d", stride, m.shared, v, idx, first, base)
		}
		if i > 0 && m.shared.start < meshes[i-1].shared.start+meshes[i-1].shared.size {
			t.Fatal("overlapping ranges")
		}
	}
	for _, i := range []int{1, 2, 0} {
		s.full.remove(meshes[i].shared)
	}
	if !slices.Equal(s.full.free, []shadowMeshRange{{size: shadowPackBytes / sharedUnit}}) {
		t.Fatalf("fragmented %+v", s.full.free)
	}
}

func TestSharedGeometryFallback(t *testing.T) {
	d := null.New(null.Config{})
	defer d.Close()
	r := &Renderer{dev: &failedIndexUpload{Device: d}}
	s := &r.packedShadows
	s.enabled = true
	u := MeshUpload{vertices: make([]byte, 3*meshVertexStride), indices: make([]byte, 12)}
	for _, m := range []mesh{{dynamic: true}, {cut: true}, {joints: 1}, {morphs: &meshMorphs{}}} {
		s.add(r, &u, &m)
		if m.shared.size != 0 || s.full.geometry != 0 {
			t.Fatal("mutable geometry entered the shared stream")
		}
	}
	m := mesh{vbuf: 9, ibuf: 10, ranges: make([]shadowBox, 1)}
	u.offset = 4
	s.add(r, &u, &m)
	if s.full.geometry != 0 {
		t.Fatal("streamed upload exceeded transfer budget")
	}
	u.offset = 0
	s.add(r, &u, &m)
	if v, i, f, b := r.geometry(&m); v != 9 || i != 10 || f != 0 || b != 0 || s.full.geometry == 0 {
		t.Fatal("published a partial write")
	}
	s.add(r, &u, &m)
	if m.shared.size == 0 || m.shared.start != 0 {
		t.Fatal("failed transfer consumed capacity")
	}
}
