//go:build agentapi

package agentapi_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// fakeRenderer is the part of gfx.Renderer a capture uses. It paints
// every pixel one colour, so the test can see the readback went through.
type fakeRenderer struct {
	gfx.Renderer // nil: other methods are not used
	frames       []gfx.FramePacket
}

func (r *fakeRenderer) Caps() gfx.Caps { return gfx.Caps{Backend: "fake"} }

func (r *fakeRenderer) Render(p *gfx.FramePacket) error {
	r.frames = append(r.frames, gfx.FramePacket{Views: append([]gfx.View(nil), p.Views...), Instances: append([]gfx.Instance(nil), p.Instances...)})
	return nil
}

func (r *fakeRenderer) Settled(rev uint64) gfx.Settle {
	return gfx.Settle{Settled: true, Revision: rev}
}

func (r *fakeRenderer) ReadView(i int, dst []byte) error {
	for j := 0; j < len(dst); j += 4 {
		dst[j], dst[j+1], dst[j+2], dst[j+3] = 10, 200, 30, 255
	}
	return nil
}

// rendererPlugin stores a fake renderer as the gfx.Renderer resource.
type rendererPlugin struct {
	core.BasePlugin
	r *fakeRenderer
}

func (rendererPlugin) ID() string                  { return "test.renderer" }
func (rendererPlugin) Provides() []core.Capability { return []core.Capability{gfx.CapRenderer} }
func (p rendererPlugin) Init(app *core.App) error {
	app.SetResource[gfx.Renderer](p.r)
	return nil
}

func TestViewportDescribe(t *testing.T) {
	h := newHarness(t, agentapi.Config{})
	c := h.session("a", tokenA)
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "edit:room1"}, nil)
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room1", Commands: []agent.BatchCommand{
		box(1, "near", [3]float32{0, 0, 2}, [3]float32{2, 2, 2}, uuid.UUID{}),
		box(2, "far", [3]float32{0, 0, -6}, [3]float32{0.5, 0.5, 0.5}, uuid.UUID{}),
		box(3, "behind", [3]float32{0, 0, 30}, [3]float32{1, 1, 1}, uuid.UUID{}),
		box(4, "aside", [3]float32{40, 0, 0}, [3]float32{1, 1, 1}, uuid.UUID{}),
	}}, nil)
	cam := &agent.Camera{Eye: [3]float32{0, 0, 10}, Target: [3]float32{0, 0, 0}}
	var d agent.DescribeResult
	c.ok(agent.MethodViewportDescribe, agent.ViewportParams{World: "edit:room1", Camera: cam, Width: 200, Height: 100}, &d)
	if len(d.Visible) != 2 || d.Method != "bounds" {
		t.Fatalf("visible = %+v", d.Visible)
	}
	near, far := d.Visible[0], d.Visible[1]
	if near.Entity != id(1) || far.Entity != id(2) || near.Depth >= far.Depth {
		t.Errorf("order: %+v", d.Visible)
	}
	if near.Occlusion != "none" || far.Occlusion != "full" || len(far.OccludedBy) != 1 || far.OccludedBy[0] != id(1) {
		t.Errorf("occlusion: near %s, far %s by %v", near.Occlusion, far.Occlusion, far.OccludedBy)
	}
	if b := near.Box; b.X+b.W/2 < 95 || b.X+b.W/2 > 105 || b.Y+b.H/2 < 45 || b.Y+b.H/2 > 55 {
		t.Errorf("the box in front of the camera is not centred: %+v", b)
	}
	// The camera stays with the session.
	c.ok(agent.MethodViewportDescribe, agent.ViewportParams{World: "edit:room1", Width: 200, Height: 100}, &d)
	if d.Camera.Eye != cam.Eye {
		t.Errorf("session camera not kept: %+v", d.Camera)
	}
	c.fail(agent.MethodViewportDescribe, agent.ViewportParams{World: "edit:room1", Camera: &agent.Camera{}}, core.CodeInvalid)
}

// Straight down is the usual way to look at a plan. The top of the picture is
// then -Z, and +Z in a look straight up.
func TestCameraLooksStraightDown(t *testing.T) {
	fr := &fakeRenderer{}
	_, c := selectionRoom(t, agentapi.Config{}, rendererPlugin{r: fr})
	for _, y := range []float32{10, -10} {
		cam := &agent.Camera{Eye: [3]float32{0, y, 0}}
		var d agent.DescribeResult
		c.ok(agent.MethodViewportDescribe, agent.ViewportParams{World: selWorld, Camera: cam}, &d)
		if len(d.Visible) != 3 || d.Camera.Up != [3]float32{0, 0, -y / 10} {
			t.Errorf("from %g: %d entities in view with up %v", y, len(d.Visible), d.Camera.Up)
		}
		var s agent.SelectionResult
		c.ok(agent.MethodSelectionSet, agent.SelectionSetParams{World: selWorld, Camera: cam, Rect: &agent.Rect{W: 320, H: 180}}, &s)
		if len(s.Selection) != 3 {
			t.Errorf("from %g: %d selected, want 3", y, len(s.Selection))
		}
		c.ok(agent.MethodViewportCapture, agent.ViewportParams{World: selWorld, Camera: cam}, nil)
		for _, x := range fr.frames[len(fr.frames)-1].Views[0].View {
			if x != x {
				t.Fatalf("from %g: the view has NaN", y)
			}
		}
	}
	for _, up := range [][3]float32{{0, 1, 0}, {0, -2, 0}} {
		c.fail(agent.MethodViewportDescribe, agent.ViewportParams{World: selWorld, Camera: &agent.Camera{Eye: [3]float32{0, 10, 0}, Up: up}}, core.CodeInvalid)
	}
}

// The box of a floor that goes on behind the camera ends at the edge of the
// picture. It hides nothing that stands on it, and a pixel is of what is
// nearest there.
func TestFloorUnderTheCamera(t *testing.T) {
	_, c := selectionRoom(t, agentapi.Config{})
	one := [3]float32{1, 1, 1}
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: selWorld, Commands: []agent.BatchCommand{
		placed(50, "floor", uuid.UUID{}, [3]float32{0, -1, 0}, upright, [3]float32{100, 1, 100}),
		placed(51, "crate", uuid.UUID{}, [3]float32{0, 0, -8}, upright, one),
		placed(52, "cellar", uuid.UUID{}, [3]float32{0, -4, -8}, upright, one),
	}}, nil)
	cam := &agent.Camera{Eye: [3]float32{0, 1.7, 0}, Target: [3]float32{0, 1, -10}}
	var d agent.DescribeResult
	c.ok(agent.MethodViewportDescribe, agent.ViewportParams{World: selWorld, Camera: cam}, &d)
	boxes := map[uuid.UUID]agent.ScreenBox{}
	for _, b := range d.Visible {
		boxes[b.Entity] = b
	}
	if b := boxes[id(50)].Box; b.X != 0 || b.W != 320 || b.Y < 70 || b.Y > 90 || b.Y+b.H != 180 {
		t.Errorf("the floor is at %+v, want from the horizon to the lower edge", b)
	}
	if b := boxes[id(51)]; b.Occlusion != "none" {
		t.Errorf("the crate on the floor: %+v", b)
	}
	if b := boxes[id(52)]; b.Occlusion != "full" || !slices.Equal(b.OccludedBy, []uuid.UUID{id(50)}) {
		t.Errorf("the crate below the floor: %+v", b)
	}
	crate := boxes[id(51)].Box
	for _, tc := range []struct {
		at   [2]int
		want int
	}{
		{[2]int{300, 100}, 50}, {[2]int{300, 170}, 50}, {[2]int{300, 20}, 0},
		{[2]int{crate.X + crate.W/2, crate.Y + crate.H/2}, 51},
	} {
		var s agent.SelectionResult
		c.ok(agent.MethodSelectionSet, agent.SelectionSetParams{World: selWorld, Camera: cam, At: &tc.at}, &s)
		want := []uuid.UUID{}
		if tc.want != 0 {
			want = append(want, id(tc.want))
		}
		if got := selectedIDs(s.Selection); !slices.Equal(got, want) {
			t.Errorf("pixel %v: %v, want %v", tc.at, got, want)
		}
	}
}

func TestViewportCapture(t *testing.T) {
	fr := &fakeRenderer{}
	h := newHarness(t, agentapi.Config{}, rendererPlugin{r: fr})
	c := h.session("a", tokenA)
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "edit:room1"}, nil)
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: "edit:room1", Commands: room()}, nil)

	var capt agent.CaptureResult
	c.ok(agent.MethodViewportCapture, agent.ViewportParams{World: "edit:room1", WithIDs: true}, &capt)
	img, err := png.Decode(bytes.NewReader(capt.PNG))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 320 || b.Dy() != 180 || capt.Width != 320 || capt.Backend != "fake" {
		t.Errorf("capture %v, %dx%d from %q; want the low default 320x180", b, capt.Width, capt.Height, capt.Backend)
	}
	if r, g, _, _ := img.At(5, 5).RGBA(); r>>8 != 10 || g>>8 != 200 {
		t.Errorf("pixel = %v: the readback did not reach the PNG", img.At(5, 5))
	}
	if len(capt.Boxes) == 0 {
		t.Error("with_ids returned no boxes")
	}
	if len(fr.frames) != 1 || len(fr.frames[0].Views) != 1 || fr.frames[0].Views[0].Width != 320 {
		t.Errorf("renderer saw %+v", fr.frames)
	}

	c.ok(agent.MethodViewportCapture, agent.ViewportParams{World: "edit:room1", Width: 64, Height: 64, Crop: &agent.Rect{X: 8, Y: 8, W: 16, H: 8}}, &capt)
	img, err = png.Decode(bytes.NewReader(capt.PNG))
	if err != nil || img.Bounds().Dx() != 16 || img.Bounds().Dy() != 8 {
		t.Errorf("crop: %v, %v", img.Bounds(), err)
	}
	c.fail(agent.MethodViewportCapture, agent.ViewportParams{World: "edit:room1", Width: 64, Height: 64, Crop: &agent.Rect{X: 60, Y: 0, W: 16, H: 8}}, core.CodeInvalid)
	c.fail(agent.MethodViewportCapture, agent.ViewportParams{World: "edit:room1", Width: 4096}, core.CodeQuota)
}

func TestCaptureScreen(t *testing.T) {
	fr := &fakeRenderer{}
	var asked []string
	broken := errors.New("hud.screen:3: no widget Tetx")
	h := newHarness(t, agentapi.Config{Screen: func(_ context.Context, path string, w, h int) (*image.RGBA, error) {
		asked = append(asked, path)
		switch path {
		case "gone.screen":
			return nil, fmt.Errorf("open: %w", fs.ErrNotExist)
		case "broken.screen":
			return nil, broken
		case "small.screen":
			return image.NewRGBA(image.Rect(0, 0, 1, 1)), nil
		}
		// Half of white over the left pixels.
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := range h {
			img.SetRGBA(0, y, color.RGBA{128, 128, 128, 128})
			img.SetRGBA(1, y, color.RGBA{255, 0, 0, 255})
		}
		return img, nil
	}}, rendererPlugin{r: fr})
	c := h.session("a", tokenA)
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "edit:room1"}, nil)
	shot := func(screen string, cached bool) image.Image {
		t.Helper()
		var res agent.CaptureResult
		c.ok(agent.MethodViewportCapture, agent.ViewportParams{World: "edit:room1", Width: 8, Height: 4, Screen: screen}, &res)
		if res.Cached != cached {
			t.Errorf("screen %q: cached = %v, want %v", screen, res.Cached, cached)
		}
		img, err := png.Decode(bytes.NewReader(res.PNG))
		if err != nil {
			t.Fatal(err)
		}
		return img
	}
	at := func(img image.Image, x int) color.NRGBA {
		return color.NRGBAModel.Convert(img.At(x, 2)).(color.NRGBA)
	}
	plain := shot("", false)
	with := shot("screens/hud.screen", true)
	if got := at(with, 1); got != (color.NRGBA{255, 0, 0, 255}) {
		t.Errorf("an opaque pixel of the screen is %v", got)
	}
	if got, world := at(with, 0), at(plain, 0); got.R <= world.R || got.R >= 255 || got.A != 255 {
		t.Errorf("half of white over %v is %v", world, got)
	}
	if at(with, 5) != at(plain, 5) {
		t.Errorf("a clear pixel of the screen changed the world from %v to %v", at(plain, 5), at(with, 5))
	}
	if again := shot("", true); at(again, 1) != at(plain, 1) {
		t.Error("the screen was drawn into the cached capture")
	}
	for screen, code := range map[string]core.ErrorCode{
		"gone.screen": core.CodeNotFound, "broken.screen": core.CodeInvalid, "small.screen": core.CodeInternal,
	} {
		e := c.fail(agent.MethodViewportCapture, agent.ViewportParams{World: "edit:room1", Screen: screen}, code)
		if screen == "broken.screen" && !strings.Contains(e.Error(), broken.Error()) {
			t.Errorf("the agent cannot read what is wrong: %v", e)
		}
	}
	before := len(asked)
	for _, screen := range []string{"../hud.screen", "/hud.screen", `a\hud.screen`, "hud.png", "a/../../hud.screen"} {
		c.fail(agent.MethodViewportCapture, agent.ViewportParams{World: "edit:room1", Screen: screen}, core.CodeInvalid)
	}
	if len(asked) != before {
		t.Errorf("the host was asked for %v", asked[before:])
	}
	plainHost := newHarness(t, agentapi.Config{}, rendererPlugin{r: &fakeRenderer{}}).session("a", tokenA)
	plainHost.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "edit:room1"}, nil)
	plainHost.fail(agent.MethodViewportCapture, agent.ViewportParams{World: "edit:room1", Screen: "hud.screen"}, core.CodeInvalid)
}

func TestCaptureWithoutRenderer(t *testing.T) {
	h := newHarness(t, agentapi.Config{})
	c := h.session("a", tokenA)
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "edit:room1"}, nil)
	c.fail(agent.MethodViewportCapture, agent.ViewportParams{World: "edit:room1"}, core.CodeInvalid)
}

// shortTempDir returns a temporary directory with a short path: Unix
// socket paths are limited to about 100 bytes.
func shortTempDir(t *testing.T) string {
	dir, err := os.MkdirTemp("", "g3a")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func TestUnixSocketAndTokenFile(t *testing.T) {
	if runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
		t.Skip("no Unix sockets")
	}
	dir := shortTempDir(t)
	tokens := filepath.Join(dir, "tokens.json")
	b, _ := json.Marshal(map[string]any{"tokens": testTokens()})
	if err := os.WriteFile(tokens, b, 0o644); err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(dir, "agent.sock")
	if runtime.GOOS != "windows" {
		// A token file others can read is refused.
		p := agentapi.NewPlugin(agentapi.Config{TokenFile: tokens})
		app := core.NewApp(p)
		if err := app.Start(); err == nil || !strings.Contains(err.Error(), "0600") {
			t.Errorf("start with a 0644 token file: %v", err)
		}
		if err := os.Chmod(tokens, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var audit bytes.Buffer
	h := newHarness(t, agentapi.Config{TokenFile: tokens, SocketPath: sock, Tokens: []agentapi.Token{}, Audit: &audit})
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(sock)
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("socket mode: %v, %v", fi.Mode(), err)
		}
	}
	conn, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	c := &client{t: t, conn: conn, r: bufio.NewReader(conn)}
	h.mu.Lock()
	h.clients = append(h.clients, c)
	h.mu.Unlock()
	c.ok(agent.MethodSessionOpen, agent.OpenParams{AgentID: "a", Token: tokenA}, nil)
	c.ok(agent.MethodWorldList, struct{}{}, nil)
	c.close()
	h.close()
	// The audit log names every call and never the token.
	if !strings.Contains(audit.String(), `"method":"session.open"`) || !strings.Contains(audit.String(), `"method":"world.list"`) ||
		strings.Contains(audit.String(), tokenA) {
		t.Errorf("audit log:\n%s", audit.String())
	}
}

func TestSharedCaptureInterval(t *testing.T) {
	fr := &fakeRenderer{}
	h := newHarness(t, agentapi.Config{CaptureInterval: time.Minute}, rendererPlugin{r: fr})
	first, second := h.session("a", tokenA), h.session("b", tokenB)
	first.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: "edit:room1"}, nil)
	params := agent.ViewportParams{World: "edit:room1"}
	first.ok(agent.MethodViewportCapture, params, nil)
	var cached agent.CaptureResult
	first.ok(agent.MethodViewportCapture, params, &cached)
	if !cached.Cached {
		t.Fatal("cache miss")
	}
	second.ok(agent.MethodViewportDescribe, params, nil)
	err := second.fail(agent.MethodViewportCapture, params, core.CodeBusy)
	if err.Data.RetryAfterMS <= 0 || len(fr.frames) != 1 {
		t.Fatal(err, len(fr.frames))
	}
	params.Width = 32
	first.fail(agent.MethodViewportCapture, params, core.CodeBusy)
}

// A client waiting for the shared draw slot must be able to retry without
// rebuilding the scene or spending the pixels reserved for that retry.
func TestThrottledCaptureWork(t *testing.T) {
	var extractions int
	cfg := agentapi.Config{
		CaptureInterval: time.Minute,
		Limits:          agent.Limits{CapturePixels: agent.Rate{PerSecond: 1, Burst: 2 * 320 * 180}},
		Scene: func(_ *core.World, _ agentapi.Entities, dst *gfx.FramePacket) error {
			extractions++
			dst.Instances = make([]gfx.Instance, 1)
			return nil
		},
	}
	_, c := selectionRoom(t, cfg, idRendererPlugin{r: &idRenderer{id: id(3)}})
	params := agent.ViewportParams{World: selWorld}
	c.ok(agent.MethodViewportCapture, params, nil)
	c.fail(agent.MethodSelectionSet, agent.SelectionSetParams{World: selWorld, At: &[2]int{5, 7}}, core.CodeBusy)
	if extractions != 1 {
		t.Errorf("throttled selection extracted %d scenes in total", extractions)
	}
	c.fail(agent.MethodViewportCapture, agent.ViewportParams{World: selWorld, WithIDs: true}, core.CodeBusy)
	if extractions != 1 {
		t.Errorf("throttled capture extracted %d scenes in total", extractions)
	}
	var result agent.CaptureResult
	c.ok(agent.MethodViewportCapture, params, &result)
	if !result.Cached {
		t.Fatal("missed cached frame")
	}
	c.fail(agent.MethodViewportCapture, params, core.CodeQuota)
}
