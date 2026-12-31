package render

import (
	"slices"
	"testing"

	"github.com/trogonengine/trogon/render/null"
)

func TestShadowPackRecovery(t *testing.T) {
	var p shadowPack
	for _, start := range []uint32{4, 12, 0, 8} {
		p.remove(shadowMeshRange{start: start, size: 4})
	}
	p.remove(shadowMeshRange{})
	if !slices.Equal(p.free, []shadowMeshRange{{size: 16}}) {
		t.Fatalf("free list did not coalesce: %+v", p.free)
	}
	d := null.New(null.Config{})
	defer d.Close()
	r := &Renderer{dev: d, cfg: Config{VRAMBudget: shadowPackBytes - 1}}
	p.enabled = true
	if p.init(r) || p.geometry != 0 {
		t.Fatal("allocation exceeded VRAM budget")
	}
	p.add(r, &MeshUpload{vertices: make([]byte, meshVertexStride), indices: make([]byte, 12)}, &mesh{})
	if p.geometry != 0 {
		t.Fatal("uploaded a mesh without memory headroom")
	}
	r.cfg.VRAMBudget = shadowPackBytes
	m := mesh{dynamic: true}
	u := MeshUpload{vertices: make([]byte, meshVertexStride), indices: make([]byte, 12)}
	p.add(r, &u, &m)
	if p.geometry != 0 {
		t.Fatal("dynamic vertices cannot be duplicated")
	}
	m.dynamic = false
	u.offset = 4
	p.add(r, &u, &m)
	if p.geometry != 0 {
		t.Fatal("streamed upload used synchronous copy")
	}
	u.offset = 0
	p.add(r, &u, &m)
	if m.packed.firstIndex != meshVertexStride/4 || m.packed.size != 2 {
		t.Fatalf("first range: %+v", m.packed)
	}
	var other mesh
	p.add(r, &u, &other)
	if other.packed.start != 2 || other.packed.firstIndex != 3*meshVertexStride/4 {
		t.Fatalf("next range: %+v", other.packed)
	}
	p.remove(m.packed)
	p.remove(other.packed)
	if !slices.Equal(p.free, []shadowMeshRange{{size: shadowPackBytes / meshVertexStride}}) {
		t.Fatalf("leaked geometry: %+v", p.free)
	}
}
