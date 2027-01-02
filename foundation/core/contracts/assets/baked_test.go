package assets

import (
	"errors"
	"reflect"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestBakedMeshRoundTrip(t *testing.T) {
	m := &Mesh{Name: "flag", Layout: AttrPosition | AttrNormal, VertexCount: 3, Vertices: make([]byte, 3*24), IndexFormat: Index16, Indices: []byte{0, 0, 1, 0, 2, 0},
		Materials: []GUID{{}}, Submeshes: []Submesh{{IndexCount: 3}}}
	m.Baked = &gfx.BakedMotion{Vertices: 3, Data: make([]uint32, 3*3*gfx.BakedWords), Clips: []gfx.BakedClip{
		{Name: "wave", Steps: 2, Rate: 24, Loop: true, Max: [3]float32{1, 2, 3}}, {Name: "rest", First: 2, Steps: 1, Rate: 1}}}
	for i := range m.Baked.Data {
		m.Baked.Data[i] = uint32(i) * 0x01020304
	}
	b := EncodeMesh(GUID{1}, m)
	_, got, err := DecodeMesh(b, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Baked, m.Baked) {
		t.Errorf("got %+v, want %+v", got.Baked, m.Baked)
	}
	if d, err := got.MeshData(); err != nil || d.Baked != got.Baked {
		t.Errorf("the renderer gets %v, %v", d.Baked, err)
	}
	if got.ClipIndex("rest") != 1 || got.ClipIndex("run") != -1 {
		t.Error("the names of the clips are lost")
	}
	lim := DefaultLimits()
	lim.MaxBakedWords = 26
	if _, _, err := DecodeMesh(b, lim); !errors.Is(err, ErrLimit) {
		t.Errorf("past the limit: %v", err)
	}
	m.Baked.Clips[1].First = 9
	if _, _, err = DecodeMesh(EncodeMesh(GUID{1}, m), DefaultLimits()); !errors.Is(err, ErrCorrupt) {
		t.Errorf("a clip past the data: %v", err)
	}
}
