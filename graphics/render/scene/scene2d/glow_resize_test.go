package scene2d

import (
	"slices"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
)

func TestGlowReusesRoundedSizes(t *testing.T) {
	dev, err := wgpu.Open(wgpu.Config{Backend: gfx.BackendSoftware, NoFallback: true})
	if err != nil {
		t.Fatal(err)
	}
	defer dev.Close()
	r, err := render.New(dev, render.Config{NoBackgroundPrewarm: true})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	p, err := Register(r)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	v, err := p.glowView(0, 1919, 1079)
	if err != nil {
		t.Fatal(err)
	}
	groups := slices.Clone(v.groups)
	ids, sizes := slices.Clone(v.textures), slices.Clone(v.sizes)
	v, err = p.glowView(0, 1920, 1080)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(v.sizes, sizes) {
		t.Fatal("different resolutions at mip levels")
	}
	if !slices.Equal(ids, v.textures) || !slices.Equal(groups, v.groups) {
		t.Errorf("recreated targets %v -> %v despite equal sizes %v", ids, v.textures, sizes)
	}

	v, err = p.glowView(0, 1921, 1080)
	if err != nil {
		t.Fatal(err)
	}
	if v.sizes[0] != [2]uint32{961, 540} || slices.Equal(ids, v.textures) {
		t.Fatal("stale glow size", v.sizes)
	}
}
