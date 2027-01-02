package integration_test

import (
	"testing"
	"time"
	"uuid"

	assetsplugin "github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// TestVRAMAccountFollowsTheRenderer: the scene renderer reports the
// renderer's GPU memory into the asset plugin's VRAM account (§6 VRAM
// accounting), so the account's totals match the renderer's by category,
// follow an upload and its release, and the asset loader drops top mips of
// a texture that would not fit next to what the renderer already holds.
func TestVRAMAccountFollowsTheRenderer(t *testing.T) {
	// A 256x256 RGBA8 texture with its mip chain: about 341 KiB, 256 KiB of
	// it the top level.
	tex := &assets.Texture{Name: "big", Format: assets.TexRGBA8, Width: 256, Height: 256}
	for i := range assets.MaxMips(256, 256) {
		w, h := tex.MipSize(i)
		tex.Mips = append(tex.Mips, make([]byte, assets.TexRGBA8.MipBytes(w, h)))
	}
	texG := assets.NewGUID()
	src := assetsplugin.NewMemSource()
	if err := src.Put(assets.EncodeTexture(texG, tex)); err != nil {
		t.Fatal(err)
	}
	a := startScene(t, src)
	vram := a.app.MustResource[assets.VRAM]()
	r := a.app.MustResource[gfx.Renderer]()
	frame := func() {
		t.Helper()
		if err := a.app.Frame(time.Second / 60); err != nil {
			t.Fatal(err)
		}
	}
	// check compares the account with the renderer's memory by category.
	check := func(when string) assets.VRAMStats {
		t.Helper()
		live := r.Stats().Memory.Live
		got := vram.Stats()
		want := assets.VRAMStats{
			Textures:      int64(live[gfx.MemTexture]),
			Meshes:        int64(live[gfx.MemMesh]),
			Buffers:       int64(live[gfx.MemUniform] + live[gfx.MemInstance]),
			RenderTargets: int64(live[gfx.MemRenderTarget] + live[gfx.MemShadow] + live[gfx.MemProbe]),
			Other:         int64(live[gfx.MemOther]),
		}
		if got.Used != int64(live.Total()) || got.Textures != want.Textures || got.Meshes != want.Meshes ||
			got.Buffers != want.Buffers || got.RenderTargets != want.RenderTargets || got.Other != want.Other {
			t.Fatalf("%s: account %+v, renderer %v (total %d)", when, got, live, live.Total())
		}
		return got
	}

	// A camera, so the renderer draws a view every frame.
	cam := a.spawn(t, 1, uuid.UUID{}, world.IdentityTransform(), nil)
	if _, err := a.s.Add(cam, gfx.CameraComponentID); err != nil {
		t.Fatal(err)
	}
	if vram.Stats().Used != 0 {
		t.Fatal("the account holds memory before any frame")
	}
	// The report runs before the frame is drawn, so it lags the renderer
	// by a frame: the first frame's view targets are seen in the second.
	frame()
	frame()
	before := check("after the first frames")
	if before.Used == 0 || before.RenderTargets == 0 {
		t.Fatalf("no renderer memory reported: %+v", before)
	}

	// An upload is reported the next frame, and so is its release once the
	// renderer has freed it.
	up := tex.TextureData()
	id, err := r.UploadTexture(&up)
	if err != nil {
		t.Fatal(err)
	}
	frame()
	if s := check("after an upload"); s.Textures-before.Textures != tex.GPUBytes() {
		t.Fatalf("textures grew by %d bytes, want %d", s.Textures-before.Textures, tex.GPUBytes())
	}
	if err := r.DestroyTexture(id); err != nil {
		t.Fatal(err)
	}
	for range 8 { // deferred past the frames in flight
		frame()
	}
	if s := check("after the release"); s.Textures != before.Textures {
		t.Fatalf("textures %d after the release, want %d", s.Textures, before.Textures)
	}

	// A budget with room for the texture beside the renderer's memory only
	// without its top level: the loader leaves the top level out. Without
	// the report the account would see the whole budget free.
	vram.SetBudget(before.Used + 128<<10)
	s, err := a.app.MustResource[assets.Registry]().NewScope("vram-test")
	if err != nil {
		t.Fatal(err)
	}
	reg := a.app.MustResource[assets.Registry]()
	h, err := reg.Request(s, texG, assets.KindTexture)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for reg.Status(h).State == assets.StatePending {
		if time.Now().After(deadline) {
			t.Fatal("the texture did not load")
		}
		frame()
		time.Sleep(time.Millisecond)
	}
	got, ok := reg.Texture(h)
	if !ok || got.Width != 128 || got.GPUBytes() > 128<<10 {
		t.Fatalf("loaded %dx%d (%d bytes, ok %v) with 128 KiB of headroom; want the 128x128 chain", got.Width, got.Height, got.GPUBytes(), ok)
	}
	if st := vram.Stats(); st.MipsDropped != 1 {
		t.Fatalf("%d mips dropped, want 1", st.MipsDropped)
	}
	if err := reg.ReleaseScope(s); err != nil {
		t.Fatal(err)
	}
}
