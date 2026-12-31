package render

import (
	"bytes"
	"encoding/binary"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/core/contracts/gfx"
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
	if m.packed.firstIndex != shadowPositionStride/4 || m.packed.size != 2 {
		t.Fatalf("first range: %+v", m.packed)
	}
	var other mesh
	p.add(r, &u, &other)
	if other.packed.start != 2 || other.packed.firstIndex != 3*shadowPositionStride/4 {
		t.Fatalf("next range: %+v", other.packed)
	}
	p.remove(m.packed)
	p.remove(other.packed)
	if !slices.Equal(p.free, []shadowMeshRange{{size: shadowPackBytes / shadowPositionStride}}) {
		t.Fatalf("leaked geometry: %+v", p.free)
	}
}

func TestShadowPackPositionBits(t *testing.T) {
	d := null.New(null.Config{})
	defer d.Close()
	r := &Renderer{dev: d, cfg: Config{VRAMBudget: shadowPackBytes}}
	p := shadowPack{enabled: true}
	for _, stride := range []int{meshVertexStride, extraStride} {
		m := mesh{extra: stride == extraStride}
		src := make([]byte, 3*stride)
		for i := range src {
			src[i] = byte(i + 1)
		}
		expected := []byte{}
		for i := range 3 {
			expected = append(expected, src[i*stride:i*stride+shadowPositionStride]...)
		}
		p.add(r, &MeshUpload{vertices: src, indices: make([]byte, 12)}, &m)
		if !bytes.Equal(p.positions, expected) || m.packed.size != 4 || m.packed.firstIndex != (m.packed.start+3)*shadowPositionStride/4 {
			t.Fatalf("stride %d: packed range %+v, bytes %x", stride, m.packed, p.positions)
		}
	}
	bad := mesh{extra: true}
	p.add(r, &MeshUpload{vertices: make([]byte, meshVertexStride), indices: make([]byte, 12)}, &bad)
	if bad.packed.size != 0 {
		t.Fatal("incomplete extra vertex was accepted")
	}
}

func TestShadowPackLargeJobs(t *testing.T) {
	d := null.New(null.Config{})
	defer d.Close()
	r := &Renderer{dev: d}
	s := &r.gpuCasters
	s.active = 3
	const words = 3 + 1 + 2 + 3 // original jobs, header, small records, private jobs
	s.blockData = make([]byte, words*gpuCasterBlockSize)
	id, err := d.CreateBuffer(&gfx.BufferDesc{Size: uint64(len(s.blockData)), Usage: gfx.BufferStorage | gfx.BufferCopyDst})
	if err != nil {
		t.Fatal(err)
	}
	s.blocks = id
	for i := range s.active {
		job := gpuCasterBlock{Span: [4]uint32{10 + i, 64, 10 + i, i}, Draw: [4]uint32{30, 60 + i, 64 * i, 0}}
		job.Encode(s.blockData[int(i)*gpuCasterBlockSize:])
	}
	original := bytes.Clone(s.blockData[:3*gpuCasterBlockSize])
	p := shadowPack{records: make([]gpuCasterBlock, 2),
		large: []packedBatch{{0, 320, 41}, {2, 720, 99}}}
	if err := p.upload(r); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(original, s.blockData[:len(original)]) {
		t.Fatal("serial jobs changed")
	}
	header := s.blockData[3*gpuCasterBlockSize:]
	if s.stats.PackedGroups != 1 || binary.LittleEndian.Uint32(header) != 4 || binary.LittleEndian.Uint32(header[4:]) != 2 || binary.LittleEndian.Uint32(header[8:]) != 3 {
		t.Fatal("incorrect packed job header")
	}
	cloned := s.blockData[6*gpuCasterBlockSize:]
	if !bytes.Equal(cloned[gpuCasterBlockSize:2*gpuCasterBlockSize], original[gpuCasterBlockSize:2*gpuCasterBlockSize]) {
		t.Fatal("unpacked job changed")
	}
	for i, b := range p.large {
		data := cloned[int(b.slot)*gpuCasterBlockSize:]
		get := func(index int) uint32 { return binary.LittleEndian.Uint32(data[index*4:]) }
		if get(3) != 6+uint32(i) || get(5) != b.firstIndex || get(6) != 64*b.slot || get(7) != b.baseVertex {
			t.Fatalf("packed job %d: %x", i, data[:gpuCasterBlockSize])
		}
	}
}
