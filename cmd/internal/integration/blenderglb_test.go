package integration_test

import (
	"context"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	assetsplugin "github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/scene/scenerender"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"github.com/trogonengine/trogon/graphics/render/testscene"
)

// TestBlenderGLBLitAndShadowed is the M2 exit gate "a Blender .glb renders
// lit and shadowed", on the software renderer. A model exported by Blender
// (plugins/assets/bake/testdata/blender-crate.py) is baked, its nodes
// placed as entities, and drawn by the scene renderer with a floor and a
// shadow-casting sun. Each material shows its colour where its part
// projects, the crate's two materials included (one mesh, two submeshes),
// and the floor behind the crate is in shadow.
func TestBlenderGLBLitAndShadowed(t *testing.T) {
	if testing.Short() || raceDetector {
		t.Skip("software rendering is slow under -race or -short")
	}
	glb, err := os.ReadFile("testdata/blender-crate.glb")
	if err != nil {
		t.Fatal(err)
	}
	in := bake.NewImportContext("models/blender-crate.glb", assets.NewGUID(), glb, nil, assets.Limits{},
		func(string) ([]byte, error) { return nil, os.ErrNotExist })
	if err := (bake.GLTFImporter{}).Import(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	src := assetsplugin.NewMemSource()
	var model *assets.Model
	for _, o := range in.Outputs() {
		if err := src.Put(o.Data); err != nil {
			t.Fatal(err)
		}
		if o.Kind == assets.KindModel {
			_, a, err := assets.Decode(o.Data, assets.DefaultLimits())
			if err != nil {
				t.Fatal(err)
			}
			model = a.(*assets.Model)
		}
	}
	for _, b := range shapes.Assets() { // the floor
		if err := src.Put(b); err != nil {
			t.Fatal(err)
		}
	}

	const width, height = 320, 180
	app := core.NewApp(wgpu.NewPlugin(wgpu.Config{Backend: gfx.BackendSoftware}), render.NewPlugin(render.Config{}),
		store.NewPlugin(), assetsplugin.NewPlugin(assetsplugin.Config{Source: src}),
		scenerender.NewPlugin(scenerender.Config{Width: width, Height: height}))
	if err := app.Start(); err != nil {
		if errors.Is(err, gfx.ErrNoAdapter) {
			t.Skipf("no software adapter: %v", err)
		}
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Shutdown(); err != nil {
			t.Errorf("shutdown: %v", err)
		}
	})
	wd, err := app.CreateWorld(core.WorldConfig{Name: "edit:glb", Mode: core.WorldEdit})
	if err != nil {
		t.Fatal(err)
	}
	s, _ := world.StoreOf(wd)
	add := func(e world.Entity, c core.ComponentID) any {
		t.Helper()
		v, err := s.Add(e, c)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	spawn := func(n int, tr world.Transform) world.Entity {
		t.Helper()
		e, err := s.Spawn(id(n))
		if err != nil {
			t.Fatal(err)
		}
		*add(e, world.TransformComponentID).(*world.Transform) = tr
		return e
	}

	// The model's nodes, as entities.
	for i, n := range model.Nodes {
		tr := world.Transform{Position: n.Translation, Scale: n.Scale,
			Rotation: mgl32.Quat{W: n.Rotation[3], V: mgl32.Vec3{n.Rotation[0], n.Rotation[1], n.Rotation[2]}}}
		e := spawn(200+i, tr)
		if n.Parent >= 0 {
			add(e, world.ParentComponentID).(*world.Parent).Entity = id(200 + int(n.Parent))
		}
		if !n.Mesh.IsZero() {
			*add(e, gfx.MeshInstanceComponentID).(*gfx.MeshInstance) = gfx.MeshInstance{Mesh: n.Mesh.UUID(), Color: mgl32.Vec4{1, 1, 1, 1}}
		}
	}
	floorTr := world.IdentityTransform()
	floorTr.Scale = mgl32.Vec3{4, 1, 4}
	floor := spawn(1, floorTr)
	*add(floor, gfx.MeshInstanceComponentID).(*gfx.MeshInstance) = gfx.MeshInstance{
		Mesh: shapes.MeshGUID(shapes.Floor).UUID(), Color: mgl32.Vec4{0.7, 0.7, 0.7, 1}}

	// The sun comes from the left and the front: it lights the crate's
	// front, and the crate's shadow falls behind it, to the right.
	sunDir := mgl32.Vec3{0.2, -1, -0.6}.Normalize()
	sunTr := world.IdentityTransform()
	sunTr.Rotation = mgl32.QuatBetweenVectors(mgl32.Vec3{0, 0, -1}, sunDir)
	sun := spawn(2, sunTr)
	*add(sun, gfx.SunComponentID).(*gfx.Sun) = gfx.Sun{Color: mgl32.Vec3{1, 1, 1}, Ambient: 0.15, Shadows: true}

	eye, at := mgl32.Vec3{4, 3, 3.5}, mgl32.Vec3{0, 0.6, 0}
	camTr := world.IdentityTransform()
	camTr.Position, camTr.Rotation = eye, testscene.LookRotation(eye, at)
	cam := spawn(3, camTr)
	*add(cam, gfx.CameraComponentID).(*gfx.Camera) = gfx.Camera{FovY: 0.8, Near: 0.1, Clear: mgl32.Vec4{0.05, 0.07, 0.12, 1}}

	// Run frames until every part is drawn with its materials loaded and
	// the renderer has settled (shadow and PBR pipelines built).
	ex := app.MustResource[gfx.SceneExtractor]()
	pix := make([]byte, width*height*4)
	want := 4 // the crate's two submeshes, the pillar, the floor
	good := 0
	// The software renderer builds about one pipeline per frame, and a frame
	// can take seconds on a small CI machine. Wait for as long as the test
	// binary allows, keeping a margin so the failure below is still reported.
	deadline := time.Now().Add(2 * time.Minute)
	if d, ok := t.Deadline(); ok {
		deadline = d.Add(-30 * time.Second)
	}
	for good < 2 {
		if time.Now().After(deadline) {
			t.Fatal("the model was not drawn in time")
		}
		if err := app.Frame(time.Second / 60); err != nil {
			t.Fatal(err)
		}
		var probe gfx.FramePacket
		pending, err := ex.ExtractWorld(wd, &probe)
		if err != nil {
			t.Fatal(err)
		}
		pk, ok := app.MustResource[*gfx.Packets]().Front()
		r := app.MustResource[gfx.Renderer]()
		if !ok || pending != 0 || len(pk.Instances) != want || len(pk.Views) != 1 {
			good = 0
			time.Sleep(time.Millisecond)
			continue
		}
		if err := r.ReadView(0, pix); err != nil {
			t.Fatal(err)
		}
		if r.Settled(pk.Revision).Settled {
			good++
		} else {
			good = 0
		}
	}
	img := &image.NRGBA{Pix: pix, Stride: 4 * width, Rect: image.Rect(0, 0, width, height)}
	if dir := os.Getenv("GOD3_CAPTURE_DIR"); dir != "" {
		f, err := os.Create(filepath.Join(dir, "blender-crate.png"))
		if err == nil {
			_ = png.Encode(f, img)
			_ = f.Close()
		}
	}

	view := mgl32.LookAtV(eye, at, mgl32.Vec3{0, 1, 0})
	proj := gfx.PerspectiveReverseZ(0.8, float32(width)/height, 0.1)
	at3 := func(p mgl32.Vec3) (r, g, b float64, x, y int) {
		t.Helper()
		c := proj.Mul4(view).Mul4x1(p.Vec4(1))
		nx, ny := c[0]/c[3], c[1]/c[3]
		if nx < -0.95 || nx > 0.95 || ny < -0.95 || ny > 0.95 {
			t.Fatalf("%v projects outside the image: (%v, %v)", p, nx, ny)
		}
		x, y = int((nx+1)/2*width), int((1-ny)/2*height)
		o := 4 * (y*width + x)
		return float64(pix[o]), float64(pix[o+1]), float64(pix[o+2]), x, y
	}
	check := func(what string, p mgl32.Vec3, ok func(r, g, b float64) bool) {
		t.Helper()
		r, g, b, x, y := at3(p)
		if !ok(r, g, b) {
			t.Errorf("%s at pixel (%d, %d) is (%v, %v, %v)", what, x, y, r, g, b)
		}
	}
	check("the crate's red top (its second submesh)", mgl32.Vec3{0, 1, 0.1}, func(r, g, b float64) bool {
		return r > 60 && r > 2*g && r > 2*b
	})
	check("the crate's wood front, in the sun", mgl32.Vec3{0, 0.5, 0.5}, func(r, g, b float64) bool {
		return r > 60 && g > 0.6*r && r > 1.1*b
	})
	check("the blue pillar (a child node)", mgl32.Vec3{0.3, 1.6, -0.3}, func(r, g, b float64) bool {
		return b > 60 && b > 1.3*r && b > 1.1*g
	})
	lum := func(p mgl32.Vec3) float64 {
		r, g, b, _, _ := at3(p)
		return 0.2126*r + 0.7152*g + 0.0722*b
	}
	lit, shadow := lum(mgl32.Vec3{1.8, 0, -0.6}), lum(mgl32.Vec3{0.6, 0, -0.8})
	if shadow > 0.6*lit {
		t.Errorf("the floor behind the crate (luminance %.0f) is not in shadow: the lit floor beside it is %.0f", shadow, lit)
	}
}
