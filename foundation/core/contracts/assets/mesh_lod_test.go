package assets_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// lodMesh is the test triangle with two LODs and meshlets on every level.
func lodMesh() *assets.Mesh {
	m := testMesh()
	ml := []gfx.Meshlet{{IndexCount: 3, Center: mgl32.Vec3{1, 0, 0}, Radius: 1.5, ConeAxis: mgl32.Vec3{0, 0, 1}, ConeCutoff: 0.5, ConeApex: mgl32.Vec3{1, 0, 0}}}
	m.Meshlets = ml
	m.LODs = []assets.MeshLOD{
		{Indices: []byte{0, 0, 1, 0, 2, 0}, Error: 0.01, Meshlets: ml},
		{Indices: []byte{2, 0, 1, 0, 0, 0}, Error: 0.5},
	}
	return m
}

func TestMeshLODsRoundTrip(t *testing.T) {
	lim := assets.DefaultLimits()
	in := lodMesh()
	_, out, err := assets.DecodeMesh(assets.EncodeMesh(assets.NewGUID(), in), lim)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(out.LODs, in.LODs) || !reflect.DeepEqual(out.Meshlets, in.Meshlets) {
		t.Fatalf("LODs %+v meshlets %+v, want %+v %+v", out.LODs, out.Meshlets, in.LODs, in.Meshlets)
	}
	d, err := out.MeshData()
	if err != nil {
		t.Fatal(err)
	}
	if len(d.LODs) != 2 || !reflect.DeepEqual(d.LODs[1].Indices, []uint32{2, 1, 0}) || d.LODs[0].Error != 0.01 ||
		len(d.LODs[0].Meshlets) != 1 || len(d.Meshlets) != 1 {
		t.Errorf("MeshData LODs %+v meshlets %+v", d.LODs, d.Meshlets)
	}
}

func TestMeshFormatVersion1StillDecodes(t *testing.T) {
	lim := assets.DefaultLimits()
	c, err := assets.DecodeContainer(assets.EncodeMesh(assets.NewGUID(), testMesh()), lim)
	if err != nil {
		t.Fatal(err)
	}
	c.FormatVersion = 1
	if _, _, err := assets.DecodeMesh(c.Encode(), lim); err != nil {
		t.Errorf("DecodeMesh of version 1: %v", err)
	}
	if _, _, err := assets.Decode(c.Encode(), lim); err != nil {
		t.Errorf("Decode of version 1: %v", err)
	}
	// A version 1 mesh cannot claim LODs.
	c, _ = assets.DecodeContainer(assets.EncodeMesh(assets.NewGUID(), lodMesh()), lim)
	c.FormatVersion = 1
	if _, _, err := assets.DecodeMesh(c.Encode(), lim); !errors.Is(err, assets.ErrCorrupt) {
		t.Errorf("version 1 with LODs: %v", err)
	}
}

func TestMeshLODValidation(t *testing.T) {
	lim := assets.DefaultLimits()
	for i, f := range []func(*assets.Mesh){
		func(m *assets.Mesh) { m.LODs[0].Indices = []byte{0, 0, 1, 0, 9, 0} },
		func(m *assets.Mesh) { m.LODs[0].Indices = []byte{0, 0, 1, 0} },
		func(m *assets.Mesh) { m.Meshlets[0].IndexCount = 6 },
		func(m *assets.Mesh) {
			m.Submeshes = append(m.Submeshes, m.Submeshes[0])
		},
	} {
		m := lodMesh()
		m.Meshlets = append([]gfx.Meshlet(nil), m.Meshlets...)
		f(m)
		if _, _, err := assets.DecodeMesh(assets.EncodeMesh(assets.NewGUID(), m), lim); !errors.Is(err, assets.ErrCorrupt) {
			t.Errorf("case %d: %v, want ErrCorrupt", i, err)
		}
	}
}
