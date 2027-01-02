package assets_test

import (
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"testing"
)

func TestGeometryRules(t *testing.T) {
	id := assets.NewGUID()
	r := assets.GeometryRules{{Folder: "a", Disabled: true}, {Folder: ".", PixelError: 2}, {Mesh: id, PixelError: .5}, {Folder: "a/props", PageKiB: 32}}
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	if !r.Resolve(assets.GUID{}, "a/file.glb").Disabled || r.Resolve(id, "a/file.glb").PixelError != .5 || r.Resolve(assets.GUID{}, "a/props/x/y.glb").PageKiB != 32 || r.Resolve(assets.GUID{}, "ab/z.glb").PixelError != 2 {
		t.Fatal("wrong rule")
	}
	for _, bad := range []assets.GeometryRule{{}, {Folder: "a"}, {Folder: "../a"}, {Folder: "b", Mesh: id}, {Mesh: assets.NewGUID(), PageKiB: -1}} {
		if append(r, bad).Validate() == nil {
			t.Fatal(bad)
		}
	}
}
