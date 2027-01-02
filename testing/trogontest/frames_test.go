package trogontest_test

import (
	"runtime"
	"testing"
	"time"

	assetsplugin "github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"github.com/trogonengine/trogon/testing/trogontest"
)

// FrameUntil runs frames until requested assets finish loading, also with
// one CPU.
func TestFrameUntilAssetsLoaded(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	src := assetsplugin.NewMemSource()
	for _, b := range shapes.Assets() {
		if err := src.Put(b); err != nil {
			t.Fatal(err)
		}
	}
	app := core.NewApp(assetsplugin.NewPlugin(assetsplugin.Config{Source: src}))
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	}()
	reg := app.MustResource[assets.Registry]()
	scope, err := reg.NewScope("test")
	if err != nil {
		t.Fatal(err)
	}
	var handles []assets.Handle
	for _, shape := range []shapes.Shape{shapes.Cube, shapes.Sphere, shapes.Floor} {
		h, err := reg.Request(scope, shapes.MeshGUID(shape), assets.KindMesh)
		if err != nil {
			t.Fatal(err)
		}
		handles = append(handles, h)
	}
	if trogontest.AssetsLoaded(app) {
		t.Fatal("no loads pending right after the requests")
	}
	frames := trogontest.FrameUntil(t, app, time.Second/60, "the meshes", func() bool { return trogontest.AssetsLoaded(app) })
	for _, h := range handles {
		if st := reg.Status(h); st.State != assets.StateReady {
			t.Fatalf("%v: %v %v", st.GUID, st.State, st.Err)
		}
	}
	t.Logf("loaded in %d frames", frames)
}

// An app without an asset registry has nothing to wait for.
func TestAssetsLoadedWithoutRegistry(t *testing.T) {
	app := core.NewApp()
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	if !trogontest.AssetsLoaded(app) {
		t.Fatal("pending loads without a registry")
	}
	if n := trogontest.FrameUntil(t, app, time.Second/60, "first frame", func() bool { return true }); n != 1 {
		t.Fatalf("ran %d frames, want 1", n)
	}
}

// Until calls the test's own step until it reports true.
func TestUntil(t *testing.T) {
	calls := 0
	if n := trogontest.Until(t, "the third call", func() bool { calls++; return calls == 3 }); n != 3 || calls != 3 {
		t.Fatalf("returned %d after %d calls, want 3", n, calls)
	}
}
