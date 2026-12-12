//go:build agentapi

package agentapi_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"image/png"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/contracts/agent"
	"github.com/trogonengine/trogon/contracts/gfx"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/plugins/agentapi"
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
