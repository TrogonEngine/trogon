package gameplay

import (
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestResponsePreviewAndReset(t *testing.T) {
	base := gfx.DefaultMeshInstance()
	base.Material = uuid.NewV4()
	r := DefaultMaterialResponse()
	r.Material = uuid.NewV4()
	r.Tint = mgl32.Vec4{1, 0, 0, 1}
	mesh := base
	for _, value := range []float32{1, .5, .5, .25, 0} {
		r.Value = value
		r.step(&mesh, false)
		if want := r.Preview(base, value); mesh != want || mesh.Color[1] != 1-value {
			t.Fatal(value, mesh, want)
		}
		if (mesh.Material == r.Material) != (value >= .5) {
			t.Fatal("threshold", value)
		}
	}
	if mesh != base || r.Active {
		t.Fatal("did not restore mesh")
	}
	mesh.Material = uuid.NewV4()
	r.Input = ResponseFlag
	r.step(&mesh, true)
	if mesh.Material != r.Material {
		t.Fatal("flag")
	}
	current := r.BaseMaterial
	r.Reset(&mesh)
	if mesh.Material != current || current == base.Material {
		t.Fatal("stale base material")
	}
}
