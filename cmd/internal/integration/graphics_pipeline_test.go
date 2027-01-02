package integration

import (
	"bytes"
	"image"
	"os"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/content/assets/bake/ktx2"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/effects"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/scene/scene2d"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func graphicsDevice(t *testing.T, cfg render.Config) *render.Renderer {
	t.Helper()
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires an explicit Vulkan device")
	}
	dev, err := wgpu.Open(wgpu.Config{Backend: gfx.BackendVulkan})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := dev.Close(); err != nil {
			t.Error(err)
		}
	})
	cfg.AntiAliasing, cfg.ShadowSize, cfg.ProbeSize = render.AAOff, 512, 16
	r, err := render.New(dev, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := r.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := r.PrewarmBuiltins(); err != nil {
		t.Fatal(err)
	}
	return r
}

func graphicsFrame(t *testing.T, r *render.Renderer, p *gfx.FramePacket) *image.NRGBA {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		p.Frame++
		if err := r.Render(p); err != nil {
			t.Fatal(err)
		}
		// ReadView waits for GPU completion. Submitting again just because
		// the previous frame is still running can keep the queue busy forever.
		status := r.Settled(p.Revision)
		for status.PendingPipelines != 0 && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
			status = r.Settled(p.Revision)
		}
		if !status.Incomplete && status.PendingProbes == 0 && status.PendingPipelines == 0 {
			img := image.NewNRGBA(image.Rect(0, 0, int(p.Views[0].Width), int(p.Views[0].Height)))
			if err := r.ReadView(0, img.Pix); err != nil {
				t.Fatal(err)
			}
			if r.Settled(p.Revision).Settled {
				return img
			}
		}
	}
	t.Fatalf("scene did not settle: %+v", r.Settled(p.Revision))
	return nil
}

// Bake a two-frame atlas, preserve the encoded levels through KTX2, then
// sample both frames on the device. A decoder on the host cannot satisfy
// this test on an adapter without the requested texture feature.
func TestVulkanKTX2ParticleAtlas(t *testing.T) {
	r := graphicsDevice(t, render.Config{})
	pass, err := scene2d.Register(r)
	if err != nil {
		t.Fatal(err)
	}
	defer pass.Close()
	scene := scene2d.Scene{Width: 32, Height: 32, Camera: scene2d.Camera{Scale: 1}}
	system, err := effects.New(effects.Effect{Name: "atlas", Flat: true, Budget: 1 << 20, Sources: []effects.Source{{
		Name: "spark", Bursts: []effects.Burst{{Count: 1}}, Duration: 60, Lifetime: 60,
		Size: mgl32.Vec2{12, 12}, Color: mgl32.Vec4{1, 1, 1, 1},
		Look: effects.Look{Texture: "atlas.ktx2", Atlas: [2]uint16{2, 1}, Flipbook: effects.Flipbook{Frames: 2}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	packet := gfx.FramePacket{Views: []gfx.View{{Width: 32, Height: 32, View: mgl32.Ident4(), Proj: gfx.PerspectiveReverseZ(1, 1, .1)}}}
	pixels := make([]byte, 64*32*4)
	for i := range 64 * 32 {
		pixels[i*4+(i%64)/32] = 255
		pixels[i*4+3] = 255
	}
	for _, tc := range []struct {
		target string
		want   assets.TextureFormat
	}{
		{"mobile", assets.TexASTC4x4SRGB}, {"android-etc2", assets.TexETC2RGB8SRGB},
	} {
		t.Run(tc.target, func(t *testing.T) {
			if !r.Caps().Features.Has(tc.want.GFX().Feature()) {
				t.Skipf("adapter lacks native %s", tc.want)
			}
			cfg := bake.TextureSettings{Target: tc.target}
			tx, _, err := bake.BakeTexture("atlas", pixels, 64, 32, cfg, assets.DefaultLimits())
			if err != nil {
				t.Fatal(err)
			}
			f, err := ktx2.FromTexture(tx)
			if err != nil {
				t.Fatal(err)
			}
			encoded, err := f.Encode()
			if err != nil {
				t.Fatal(err)
			}
			imported, _, err := bake.ImportKTX2("atlas.ktx2", encoded, cfg, assets.DefaultLimits())
			if err != nil {
				t.Fatal(err)
			}
			if imported.Format != tc.want || len(imported.Mips) != len(tx.Mips) {
				t.Fatalf("got %v and %d mips", imported.Format, len(imported.Mips))
			}
			for i, level := range imported.Mips {
				if !bytes.Equal(level, tx.Mips[i]) {
					t.Fatalf("changed level %d", i)
				}
			}
			data := imported.TextureData()
			tex, err := r.UploadTexture(&data)
			if err != nil {
				t.Fatal(err)
			}
			play := effects.Play{Textures: func(name string) gfx.TextureID {
				if name != "atlas.ktx2" {
					t.Fatalf("unexpected texture %q", name)
				}
				return tex
			}}
			for frame, tick := range []uint64{1, 45} {
				particle := gfx.FramePacket{}
				system.Append(&particle, play, tick, 0)
				pass.Show(&scene, nil, scene2d.Effects{Packet: &particle, X: 16.5, Y: 16.5, Unit: 1})
				c := graphicsFrame(t, r, &packet).NRGBAAt(16, 16)
				t.Logf("native %s frame %d pixel %v", tc.want, frame, c)
				if (frame == 0 && (c.R < 200 || c.G > 35)) || (frame == 1 && (c.G < 200 || c.R > 35)) || c.B > 35 {
					t.Errorf("wrong frame %d: %v", frame, c)
				}
			}
			pass.Show(&scene, nil)
			if err := r.DestroyTexture(tex); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestVulkanAreaLightRoom(t *testing.T) {
	r := graphicsDevice(t, render.Config{VirtualShadows: true, DynamicGI: render.GIConfig{Enabled: true, Rays: 128, Bounces: 1, ProbeBudget: 18}})
	white := mgl32.Vec4{1, 1, 1, 1}
	mesh, err := r.CreateMesh(shapes.CubeMesh())
	if err != nil {
		t.Fatal(err)
	}
	box := func(x, y, z, w, h, d float32) gfx.Instance {
		return gfx.Instance{Mesh: mesh, Transform: mgl32.Translate3D(x, y, z).Mul4(mgl32.Scale3D(w, h, d)), Color: white}
	}
	p := gfx.FramePacket{
		Views:       []gfx.View{{Width: 64, Height: 64, View: mgl32.LookAtV(mgl32.Vec3{0, 4, 2}, mgl32.Vec3{0, 0, -1}, mgl32.Vec3{0, 1, 0}), Proj: gfx.PerspectiveReverseZ(1, 1, .1)}},
		Environment: gfx.Environment{NoBloom: true, NoAO: true, NoContactShadows: true, Irradiance: &gfx.IrradianceVolume{Min: mgl32.Vec3{-3, .3, -2.5}, Max: mgl32.Vec3{3, 2, 1}, Res: [3]int{3, 2, 3}, SH: make([][4][3]float32, 18)}},
		Instances:   []gfx.Instance{box(0, -.1, 0, 6, .1, 6), box(0, 2, -3.1, 6, 2, .1)},
		Lights:      []gfx.Light{{Type: gfx.LightRect, Position: mgl32.Vec3{0, 1.5, -1.5}, Direction: mgl32.Vec3{0, 0, -1}, Color: white.Vec3(), Intensity: 32, Range: 6, Width: 3, Height: 1, Shadows: true}},
	}
	// The floor in front of the one-sided light only receives its bounce.
	floor := func() int {
		im := graphicsFrame(t, r, &p)
		if n, enabled := r.GIProgress(); !enabled || n != 0 {
			t.Fatal("GPU irradiance did not settle", n, enabled)
		}
		sum := 0
		for x := 16; x < 48; x++ {
			sum += int(im.NRGBAAt(x, 48).R)
		}
		return sum / 32
	}
	bounce := floor()
	p.Lights[0].Direction = mgl32.Vec3{0, 1, 0}
	away := floor()
	t.Logf("floor with bounce %d, facing sky %d", bounce, away)
	if bounce < away+12 {
		t.Errorf("area light did not illuminate the floor indirectly")
	}
	// With GI and ambient disabled, only the direct disc shadow changes.
	if err := r.SetDynamicGI(render.GIConfig{}); err != nil {
		t.Fatal(err)
	}
	p.Environment.Irradiance = nil
	p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 6, 0}, mgl32.Vec3{}, mgl32.Vec3{0, 0, -1})
	p.Instances[1] = box(-3, 1.5, 0, 3, .04, 5)
	p.Lights[0] = gfx.Light{Type: gfx.LightDisc, Position: mgl32.Vec3{-1.5, 3, 0}, Direction: mgl32.Vec3{0, -1, 0}, Color: white.Vec3(), Intensity: 8, Range: 12, Width: .2, Shadows: true}
	shadow := graphicsFrame(t, r, &p).NRGBAAt(38, 32)
	repeat := graphicsFrame(t, r, &p).NRGBAAt(38, 32)
	if shadow != repeat || r.ShadowCacheStats().Reused == 0 {
		t.Errorf("stationary shadow missed cache: %v", r.ShadowCacheStats())
	}
	p.Lights[0].Shadows = false
	lit := graphicsFrame(t, r, &p).NRGBAAt(38, 32)
	t.Logf("shadowed %v, unshadowed %v", shadow, lit)
	if int(lit.R) < int(shadow.R)+50 {
		t.Errorf("missing area shadow")
	}
}

// Verify the authored look, emitter and 3D depth pass as one pipeline.
func TestVulkanParticleDepth(t *testing.T) {
	r := graphicsDevice(t, render.Config{})
	tex, err := r.UploadTexture(&gfx.TextureData{Width: 2, Height: 1, Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{{255, 0, 0, 255, 0, 255, 0, 255}}})
	if err != nil {
		t.Fatal(err)
	}
	mesh, err := r.CreateMesh(shapes.CubeMesh())
	if err != nil {
		t.Fatal(err)
	}
	system, err := effects.New(effects.Effect{Name: "soft", Budget: 1 << 20, Sources: []effects.Source{{
		Name: "spark", Bursts: []effects.Burst{{Count: 1}}, Duration: 60, Lifetime: 60,
		Size: mgl32.Vec2{2, 2}, Color: mgl32.Vec4{1, 1, 1, 1},
		Look: effects.Look{Texture: "spark", Atlas: [2]uint16{2, 1}, Soft: 1, Flipbook: effects.Flipbook{Frames: 2}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	draw := func(z float32, tick uint64) [2]int {
		p := gfx.FramePacket{
			Views:       []gfx.View{{Width: 32, Height: 32, View: mgl32.Ident4(), Proj: gfx.PerspectiveReverseZ(1, 1, .1)}},
			Instances:   []gfx.Instance{{Mesh: mesh, Transform: mgl32.Translate3D(0, 0, -4).Mul4(mgl32.Scale3D(4, 4, 1)), Color: mgl32.Vec4{0, 0, 0, 1}}},
			Environment: gfx.Environment{NoBloom: true, NoAO: true},
		}
		system.Append(&p, effects.Play{Pose: effects.Pose{Position: mgl32.Vec3{0, 0, z}}, Textures: func(string) gfx.TextureID { return tex }}, tick, 0)
		pixel := graphicsFrame(t, r, &p).NRGBAAt(16, 16)
		return [2]int{int(pixel.R), int(pixel.G)}
	}
	red, green, near := draw(-1.5, 1), draw(-1.5, 45), draw(-2.95, 45)
	t.Logf("red and green channels at frame 0 %v, frame 1 %v, frame 1 near wall %v", red, green, near)
	if red[0] < 180 || red[1] > 40 || green[1] < 180 || green[0] > 40 || near[1] >= green[1]/2 {
		t.Fatal("incorrect atlas frame or depth fade")
	}
}
