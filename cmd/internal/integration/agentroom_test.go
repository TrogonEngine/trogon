//go:build agentapi

package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	assetsplugin "github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/scene/scenerender"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// TestAgentBuildsRoomAndCaptures is the M2 exit gate end to end, on the
// software renderer: an agent builds a room through cmd.batch (meshes
// named by asset GUID, a light, a sun), takes captures until its meshes
// have loaded and the renderer has settled, and checks the image: each
// object shows its colour where it projects. Then it removes one object
// and sees it gone.
func TestAgentBuildsRoomAndCaptures(t *testing.T) {
	if testing.Short() || raceDetector {
		t.Skip("software rendering is slow under -race or -short")
	}
	api := startRenderApp(t)
	c := connect(t, api)
	c.ok(agent.MethodSessionOpen, agent.OpenParams{AgentID: "a", Token: token, APIVersion: agent.APIVersion}, nil)
	const w = "edit:room1"
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: w}, nil)

	type fields = map[string]json.RawMessage
	at := func(pos, scale [3]float32) fields {
		return fields{"position": raw(pos), "scale": raw(scale)}
	}
	mesh := func(s shapes.Shape, color [4]float32) fields {
		return fields{"mesh": raw(shapes.MeshGUID(s).String()), "color": raw(color)}
	}
	red, green, blue, grey := [4]float32{0.9, 0.08, 0.08, 1}, [4]float32{0.08, 0.8, 0.1, 1}, [4]float32{0.08, 0.15, 0.9, 1}, [4]float32{0.6, 0.6, 0.6, 1}
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: w, Commands: []agent.BatchCommand{
		{Op: agent.OpSpawn, Entity: id(1), Name: "floor", Components: map[string]fields{
			"world.transform": at([3]float32{0, 0, 0}, [3]float32{4, 1, 3}), "gfx.mesh_instance": mesh(shapes.Floor, grey)}},
		{Op: agent.OpSpawn, Entity: id(2), Name: "back wall", Components: map[string]fields{
			"world.transform": at([3]float32{0, 1.5, -3}, [3]float32{4, 1.5, 0.1}), "gfx.mesh_instance": mesh(shapes.Cube, green)}},
		{Op: agent.OpSpawn, Entity: id(3), Name: "left wall", Components: map[string]fields{
			"world.transform": at([3]float32{-4, 1.5, 0}, [3]float32{0.1, 1.5, 3}), "gfx.mesh_instance": mesh(shapes.Cube, blue)}},
		{Op: agent.OpSpawn, Entity: id(4), Name: "ball", Components: map[string]fields{
			"world.transform": at([3]float32{0, 0.8, 0}, [3]float32{0.8, 0.8, 0.8}), "gfx.mesh_instance": mesh(shapes.Sphere, red)}},
		{Op: agent.OpSpawn, Entity: id(5), Name: "lamp", Components: map[string]fields{
			"world.transform": {"position": raw([3]float32{1.5, 2.5, 1.5})},
			"gfx.light":       {"intensity": raw(5), "range": raw(10)}}},
		{Op: agent.OpSpawn, Entity: id(6), Name: "sun", Components: map[string]fields{
			// Turned -60 degrees about X: shining down and towards -Z.
			"world.transform": {"rotation": raw([4]float32{-0.5, 0, 0, 0.8660254})},
			"gfx.sun":         {"ambient": raw(0.2)}}},
	}}, nil)

	cam := agent.Camera{Eye: [3]float32{5, 4, 7}, Target: [3]float32{0, 1, 0}}
	const width, height = 320, 180
	capture := func(when string) (image.Image, agent.CaptureResult) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Minute)
		for {
			var res agent.CaptureResult
			c.ok(agent.MethodViewportCapture, agent.ViewportParams{World: w, Camera: &cam, Width: width, Height: height}, &res)
			if res.PendingLoads == 0 && res.Settled {
				img, err := png.Decode(bytes.NewReader(res.PNG))
				if err != nil {
					t.Fatalf("%s: %v", when, err)
				}
				return img, res
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: the capture never settled: %d loads pending, settled %v", when, res.PendingLoads, res.Settled)
			}
			time.Sleep(10 * time.Millisecond) // frames run meanwhile; loads complete there
		}
	}

	// Where a world point lands in the capture, with the camera's matrices.
	view := mgl32.LookAtV(cam.Eye, cam.Target, mgl32.Vec3{0, 1, 0})
	proj := gfx.PerspectiveReverseZ(1, float32(width)/height, 0.1)
	pixel := func(p mgl32.Vec3) (int, int) {
		t.Helper()
		c := proj.Mul4(view).Mul4x1(p.Vec4(1))
		x, y := c[0]/c[3], c[1]/c[3]
		if x < -0.95 || x > 0.95 || y < -0.95 || y > 0.95 {
			t.Fatalf("%v projects outside the capture: (%v, %v)", p, x, y)
		}
		return int((x + 1) / 2 * width), int((1 - y) / 2 * height)
	}
	type colour int
	const (
		isRed colour = iota
		isGreen
		isBlue
		isGrey
	)
	names := [...]string{"red", "green", "blue", "grey"}
	is := func(img image.Image, p mgl32.Vec3, want colour) bool {
		r, g, b, _ := img.At(pixel(p)).RGBA()
		r, g, b = r>>8, g>>8, b>>8
		dom := func(x, y, z uint32) bool { return x > 40 && x*10 > y*13 && x*10 > z*13 }
		switch want {
		case isRed:
			return dom(r, g, b)
		case isGreen:
			return dom(g, r, b)
		case isBlue:
			return dom(b, r, g)
		default:
			return r > 40 && max(r, g, b)*10 < min(r, g, b)*13
		}
	}
	samples := []struct {
		what string
		p    mgl32.Vec3
		want colour
	}{
		{"ball", mgl32.Vec3{0, 0.8, 0}, isRed},
		{"back wall", mgl32.Vec3{-2, 2.2, -2.9}, isGreen},
		{"left wall", mgl32.Vec3{-3.9, 1.5, 1.5}, isBlue},
		{"floor", mgl32.Vec3{2, 0, 1.5}, isGrey},
	}
	img, res := capture("the room")
	if dir := os.Getenv("GOD3_CAPTURE_DIR"); dir != "" {
		_ = os.WriteFile(filepath.Join(dir, "agent-room.png"), res.PNG, 0o644)
	}
	if res.Backend != string(gfx.BackendSoftware) || res.Revision == 0 {
		t.Errorf("capture from %q at revision %d", res.Backend, res.Revision)
	}
	for _, s := range samples {
		if !is(img, s.p, s.want) {
			x, y := pixel(s.p)
			t.Errorf("the %s at pixel (%d, %d) is %v, not %s", s.what, x, y, img.At(x, y), names[s.want])
		}
	}

	// Remove the ball: the floor shows where it was.
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: w, Commands: []agent.BatchCommand{{Op: agent.OpDespawn, Entity: id(4)}}}, nil)
	img, res2 := capture("without the ball")
	if res2.Revision <= res.Revision {
		t.Errorf("revision %d after the edit, %d before", res2.Revision, res.Revision)
	}
	if x, y := pixel(mgl32.Vec3{0, 0.8, 0}); is(img, mgl32.Vec3{0, 0.8, 0}, isRed) {
		t.Errorf("the ball is still drawn at (%d, %d) after despawn: %v", x, y, img.At(x, y))
	}
	if !is(img, mgl32.Vec3{2, 0, 1.5}, isGrey) {
		t.Error("the floor is gone after despawning the ball")
	}
}

// startRenderApp starts an App that renders on the software backend: the
// world store, an asset registry serving the test scene's meshes, the scene
// renderer and the agent API. It skips the test without an adapter.
func startRenderApp(t *testing.T) *agentapi.Plugin {
	t.Helper()
	src := assetsplugin.NewMemSource()
	for _, b := range shapes.Assets() {
		if err := src.Put(b); err != nil {
			t.Fatal(err)
		}
	}
	api := agentapi.NewPlugin(agentapi.Config{Tokens: []agentapi.Token{{AgentID: "a", Token: token,
		Scopes: []agent.Scope{agent.ScopeRead, agent.ScopeSim, agent.ScopeEditAll, agent.ScopeCapture}}}})
	app := core.NewApp(wgpu.NewPlugin(wgpu.Config{Backend: gfx.BackendSoftware}), render.NewPlugin(render.Config{}),
		store.NewPlugin(), assetsplugin.NewPlugin(assetsplugin.Config{Source: src}), scenerender.NewPlugin(scenerender.Config{}), api)
	if err := app.Start(); err != nil {
		if errors.Is(err, gfx.ErrNoAdapter) {
			t.Skipf("no software adapter: %v", err)
		}
		t.Fatal(err)
	}
	group := core.NewTaskGroup(context.Background(), "test.driver", nil)
	if err := group.Go("drive", func(ctx context.Context) error {
		return api.Driver(time.Millisecond).Drive(ctx, app)
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := group.Shutdown(30 * time.Second); err != nil {
			t.Errorf("driver: %v", err)
		}
		if err := app.Shutdown(); err != nil {
			t.Errorf("shutdown: %v", err)
		}
	})
	return api
}
