package integration_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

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
)

// Shader hot reload end to end, as a dev build runs it (§6, the M2 exit
// gate "shader hot-reload < 200 ms"): a material's shader is a WGSL asset
// bound to its program (scenerender.Config.Shaders). Saving the file, or
// a file it #includes, re-bakes the shader, the registry reloads it, the
// scene renderer hands the new source to the renderer, which compiles the
// program's pipelines on its background builder and swaps them in at the
// start of a frame. The latency is measured from the save to the first
// frame whose pixels show the new shader, on the software backend.
const shaderReloadGate = 200 * time.Millisecond

const shaderProgram = "game.flat"

// shaderView is the side of the view in pixels. The software backend
// interprets every fragment shader, so the view is small to keep frames
// near the 60 Hz pace a GPU keeps; the quad fills its centre.
const shaderView = 8

// flatWGSL is the material shader: a colour from the included tint(),
// mixed toward blue by mix. The colour goes through a varying: the
// software backend draws a fragment shader that reads none as grey.
func flatWGSL(mix float32) string {
	return fmt.Sprintf(`#include "frame.wgsl"
#include "mesh.wgsl"
#include "lib/tint.wgsl"
const MIX: f32 = %.1f;
struct Flat { @builtin(position) @invariant pos: vec4<f32>, @location(0) color: vec4<f32> }
@vertex fn vs_main(in: VSIn) -> Flat {
    return Flat(clip_position(in), mix(tint(), vec4<f32>(0.0, 0.0, 1.0, 1.0), MIX));
}
@fragment fn fs_main(in: Flat) -> @location(0) vec4<f32> { return in.color; }
`, mix)
}

// tintWGSL is the include: tint() on line 2 returns the colour.
func tintWGSL(r, g, b float32) string {
	return fmt.Sprintf(`// The flat shader's colour.
fn tint() -> vec4<f32> {
    return vec4<f32>(%.1f, %.1f, %.1f, 1.0);
}
`, r, g, b)
}

// brokenTintWGSL does not compile: tint() returns a vec3.
const brokenTintWGSL = `// The flat shader's colour.
fn tint() -> vec4<f32> {
    return vec3<f32>(0.0, 1.0, 0.0);
}
`

// placeholderWGSL is what the program is registered with, before its
// asset loads: grey, from the renderer's own includes.
const placeholderWGSL = `#include "frame.wgsl"
#include "mesh.wgsl"
struct Flat { @builtin(position) @invariant pos: vec4<f32>, @location(0) color: vec4<f32> }
@vertex fn vs_main(in: VSIn) -> Flat { return Flat(clip_position(in), in.color * 0.5); }
@fragment fn fs_main(in: Flat) -> @location(0) vec4<f32> { return in.color; }
`

// overlaySource serves the baked assets of a dev bake, and in-memory
// assets (the mesh and material) besides.
type overlaySource struct {
	*bake.Baker
	mem *assetsplugin.MemSource
}

func (s overlaySource) Open(ctx context.Context, g assets.GUID) ([]byte, error) {
	if b, err := s.mem.Open(ctx, g); err == nil {
		return b, nil
	}
	return s.Baker.Open(ctx, g)
}

// quad is a 2 by 2 square facing +Z, in the standard layout.
func quad() *assets.Mesh {
	l := assets.StandardLayout
	m := &assets.Mesh{Name: "quad", Layout: l, VertexCount: 4, IndexFormat: assets.Index16}
	m.Vertices = make([]byte, 4*l.Stride())
	put := func(v int, a assets.VertexLayout, f ...float32) {
		off, _ := l.Offset(a)
		for i, x := range f {
			o := v*int(l.Stride()) + int(off) + 4*i
			m.Vertices[o], m.Vertices[o+1], m.Vertices[o+2], m.Vertices[o+3] = byte(math.Float32bits(x)), byte(math.Float32bits(x)>>8),
				byte(math.Float32bits(x)>>16), byte(math.Float32bits(x)>>24)
		}
	}
	for v, p := range [][2]float32{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}} {
		put(v, assets.AttrPosition, p[0], p[1], 0)
		put(v, assets.AttrNormal, 0, 0, 1)
		put(v, assets.AttrTangent, 1, 0, 0, 1)
	}
	m.Indices = []byte{0, 0, 1, 0, 2, 0, 0, 0, 2, 0, 3, 0}
	m.Submeshes = []assets.Submesh{{IndexCount: 6, Bounds: assets.AABB{Min: [3]float32{-1, -1, 0}, Max: [3]float32{1, 1, 0}}}}
	m.Materials = []assets.GUID{assets.NewGUID()}
	m.Bounds = m.Submeshes[0].Bounds
	return m
}

type shaderRig struct {
	t      *testing.T
	root   string
	app    *core.App
	r      *render.Renderer
	sr     *scenerender.Plugin
	pix    []byte
	frames int
	clock  time.Time
}

// sharedShaders are include files the renderer shares with its GI package,
// relative to the shader directory.
var sharedShaders = map[string]string{
	"wind.wgsl":    "../dynamicgi/windfield/wind.wgsl",
	"profile.wgsl": "../dynamicgi/photometry/profile.wgsl",
}

// newShaderRig writes the shader, its include and the renderer's include
// files into an asset root, starts an App drawing a quad with a material
// whose shader is bound to that file, on the software backend, and runs
// frames until the asset's shader is drawn (red).
func newShaderRig(t *testing.T) *shaderRig {
	t.Helper()
	root := t.TempDir()
	// The renderer's include files flat.wgsl names, and every file they
	// include in turn, so the bake can expand them.
	pending := []string{"frame.wgsl", "types.wgsl", "mesh.wgsl"}
	shaders := renderShaders(t)
	for copied := map[string]bool{}; len(pending) > 0; {
		f := pending[0]
		pending = pending[1:]
		if copied[f] {
			continue
		}
		copied[f] = true
		b, err := os.ReadFile(filepath.Join(shaders, f))
		if errors.Is(err, fs.ErrNotExist) && sharedShaders[f] != "" {
			b, err = os.ReadFile(filepath.Join(shaders, sharedShaders[f]))
		}
		if err != nil {
			t.Fatal(err)
		}
		writeSceneFile(t, root, "shaders/"+f, string(b))
		for _, line := range strings.Split(string(b), "\n") {
			if inc, ok := strings.CutPrefix(strings.TrimSpace(line), "#include "); ok {
				pending = append(pending, strings.Trim(inc, `"`))
			}
		}
	}
	writeSceneFile(t, root, "shaders/flat.wgsl", flatWGSL(0))
	writeSceneFile(t, root, "shaders/lib/tint.wgsl", tintWGSL(1, 0, 0))
	quiet := slog.New(slog.DiscardHandler)
	b, err := bake.Open(bake.Config{Root: root, Importers: bake.DefaultImporters(), Log: quiet})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Close() })
	shaderG, ok := b.GUIDOf("shaders/flat.wgsl")
	if !ok {
		t.Fatal("the shader has no GUID")
	}

	mem := assetsplugin.NewMemSource()
	meshG, matG := assets.NewGUID(), assets.NewGUID()
	mat := assets.DefaultMaterial()
	mat.Name, mat.Shader = "flat", shaderProgram
	for _, enc := range [][]byte{assets.EncodeMesh(meshG, quad()), assets.EncodeMaterial(matG, &mat)} {
		if err := mem.Put(enc); err != nil {
			t.Fatal(err)
		}
	}
	ap := assetsplugin.NewPlugin(assetsplugin.Config{Source: overlaySource{b, mem}, Watch: true, Log: quiet})
	sr := scenerender.NewPlugin(scenerender.Config{Width: shaderView, Height: shaderView, Log: quiet,
		Shaders: map[string]assets.GUID{shaderProgram: shaderG}})
	app := core.NewApp(wgpu.NewPlugin(wgpu.Config{Backend: gfx.BackendSoftware}),
		render.NewPlugin(render.Config{Logger: quiet}), store.NewPlugin(), ap, sr)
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
	r := app.MustResource[gfx.Renderer]().(*render.Renderer)
	// The composition root registers the program; the asset replaces its
	// source when it loads.
	if err := r.RegisterShader(r.MaterialProgram(shaderProgram, placeholderWGSL)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ap.Watcher().Ready():
	case <-time.After(5 * time.Second):
		t.Fatal("watcher not ready")
	}

	w, err := app.CreateWorld(core.WorldConfig{Name: "edit:shader", Mode: core.WorldEdit})
	if err != nil {
		t.Fatal(err)
	}
	s, _ := world.StoreOf(w)
	spawn := func(n int, z float32, c core.ComponentID) any {
		e, err := s.Spawn(id(n))
		if err != nil {
			t.Fatal(err)
		}
		p, err := s.Add(e, world.TransformComponentID)
		if err != nil {
			t.Fatal(err)
		}
		tr := world.IdentityTransform()
		tr.Position = mgl32.Vec3{0, 0, z}
		*p.(*world.Transform) = tr
		v, err := s.Add(e, c)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	spawn(1, 2, gfx.CameraComponentID)
	*spawn(2, 0, gfx.MeshInstanceComponentID).(*gfx.MeshInstance) = gfx.MeshInstance{
		Mesh: uuid.UUID(meshG), Material: uuid.UUID(matG), Color: mgl32.Vec4{1, 1, 1, 1}}

	rig := &shaderRig{t: t, root: root, app: app, r: r, sr: sr, pix: make([]byte, shaderView*shaderView*4)}
	rig.waitColor(time.Now(), 'r', 30*time.Second)
	if st, _ := sr.ShaderStatus(shaderProgram); st.Revision == 0 || st.Err != nil {
		t.Fatalf("the shader asset is not in use: %+v", st)
	}
	return rig
}

// step runs one frame at a 60 Hz pace from rig.clock, and reads the
// centre pixel of the view.
func (g *shaderRig) step() [3]byte {
	g.t.Helper()
	if err := (core.ManualDriver{}).Step(g.app); err != nil {
		g.t.Fatal(err)
	}
	if err := g.r.ReadView(0, g.pix); err != nil {
		g.t.Fatal(err)
	}
	g.frames++
	if d := time.Until(g.clock.Add(time.Duration(g.frames) * time.Second / 60)); d > 0 {
		time.Sleep(d)
	}
	o := (shaderView/2*shaderView + shaderView/2) * 4
	return [3]byte{g.pix[o], g.pix[o+1], g.pix[o+2]}
}

// dominant reports whether channel c ('r', 'g' or 'b') of px clearly
// outweighs the other two.
func dominant(px [3]byte, c byte) bool {
	i := map[byte]int{'r': 0, 'g': 1, 'b': 2}[c]
	return int(px[i]) > 64 && int(px[i]) > 2*int(px[(i+1)%3]) && int(px[i]) > 2*int(px[(i+2)%3])
}

// waitColor runs frames until the centre pixel is mostly colour c, and
// returns the time since start.
func (g *shaderRig) waitColor(start time.Time, c byte, limit time.Duration) time.Duration {
	g.t.Helper()
	g.clock, g.frames = start, 0
	for {
		px := g.step()
		if dominant(px, c) {
			return time.Since(start)
		}
		if time.Since(start) > limit {
			st, _ := g.sr.ShaderStatus(shaderProgram)
			g.t.Fatalf("the centre pixel is %v after %v, not %c: shader %+v, renderer %+v", px, limit, c, st, g.r.Stats().Shaders)
		}
	}
}

// save saves a file under the root and runs frames until the centre pixel
// turns colour c; it returns the time from the save.
func (g *shaderRig) save(p, data string, c byte) time.Duration {
	g.t.Helper()
	start := time.Now()
	writeSceneFile(g.t, g.root, p, data)
	return g.waitColor(start, c, 10*time.Second)
}

// TestShaderReloadLatency is the M2 gate "shader hot-reload < 200 ms",
// from the file save to the first frame drawn with the new pipeline,
// editing the shader and the file it includes in turn.
func TestShaderReloadLatency(t *testing.T) {
	if testing.Short() {
		t.Skip("timing test")
	}
	g := newShaderRig(t)
	inFrame := g.r.Stats().Pipelines.InFrame
	edits := []struct {
		file, data string
		want       byte
	}{
		{"shaders/lib/tint.wgsl", tintWGSL(0, 1, 0), 'g'},
		{"shaders/flat.wgsl", flatWGSL(1), 'b'},
		{"shaders/flat.wgsl", flatWGSL(0), 'g'},
		{"shaders/lib/tint.wgsl", tintWGSL(1, 0, 0), 'r'},
		{"shaders/lib/tint.wgsl", tintWGSL(0, 1, 0), 'g'},
		{"shaders/flat.wgsl", flatWGSL(1), 'b'},
		{"shaders/flat.wgsl", flatWGSL(0), 'g'},
	}
	var lat []time.Duration
	for _, e := range edits {
		lat = append(lat, g.save(e.file, e.data, e.want))
	}
	s := g.r.Stats()
	t.Logf("save-to-new-pipeline latency on the software backend: %v (median %v); shaders %+v", lat, medianDur(lat), s.Shaders)
	if s.Pipelines.InFrame != inFrame {
		t.Errorf("%d pipelines compiled inside a frame", s.Pipelines.InFrame-inFrame)
	}
	if s.Shaders.BackgroundReloads < uint64(len(edits)) {
		t.Errorf("%d background reloads for %d edits", s.Shaders.BackgroundReloads, len(edits))
	}
	if m := medianDur(lat); m > shaderReloadGate {
		if raceDetector {
			t.Logf("median %v over the %v gate under -race (the gate holds without it)", m, shaderReloadGate)
		} else {
			t.Errorf("shader hot reload median %v, over the %v gate", m, shaderReloadGate)
		}
	}
}

// TestShaderReloadKeepsLastGood: an include edit reloads the shader; a
// shader that does not compile keeps the last good pipeline drawing and
// reports the error at the included file's line; fixing it recovers.
func TestShaderReloadKeepsLastGood(t *testing.T) {
	if testing.Short() {
		t.Skip("software rendering")
	}
	g := newShaderRig(t)
	g.save("shaders/lib/tint.wgsl", tintWGSL(0, 1, 0), 'g') // an include edit
	failures := g.r.Stats().Shaders.ReloadFailures

	// The broken include: the error comes back, named at its file and
	// line, and frames keep drawing the last good (green) shader.
	start := time.Now()
	writeSceneFile(t, g.root, "shaders/lib/tint.wgsl", brokenTintWGSL)
	g.clock, g.frames = start, 0
	var st scenerender.ShaderStatus
	for {
		px := g.step()
		if !dominant(px, 'g') {
			t.Fatalf("a broken shader changed the picture: centre pixel %v", px)
		}
		st, _ = g.sr.ShaderStatus(shaderProgram)
		if st.Err != nil && !st.Pending {
			break
		}
		if time.Since(start) > 10*time.Second {
			t.Fatalf("the broken shader reported no error: %+v", st)
		}
	}
	// The compiler reports the tint function (line 2) or its return (3).
	if msg := st.Err.Error(); !strings.HasPrefix(msg, "shaders/lib/tint.wgsl:2:") && !strings.HasPrefix(msg, "shaders/lib/tint.wgsl:3:") {
		t.Errorf("the error does not start with the include's file and line: %v", st.Err)
	}
	var se *gfx.ShaderError
	if !errors.As(st.Err, &se) {
		t.Errorf("the error carries no shader line: %v", st.Err)
	}
	if n := g.r.Stats().Shaders.ReloadFailures; n != failures+1 {
		t.Errorf("%d reload failures, want %d", n, failures+1)
	}
	for range 5 {
		if px := g.step(); !dominant(px, 'g') {
			t.Fatalf("the last good shader stopped drawing: %v", px)
		}
	}
	t.Logf("broken shader reported in %v: %v", time.Since(start).Round(time.Millisecond), st.Err)

	// The fix recovers, and clears the error.
	g.save("shaders/lib/tint.wgsl", tintWGSL(1, 0, 0), 'r')
	if st, _ := g.sr.ShaderStatus(shaderProgram); st.Err != nil || st.Pending {
		t.Fatalf("after the fix: %+v", st)
	}

	// An include that does not bake (it includes a missing file) keeps the
	// shader too, and says why.
	writeSceneFile(t, g.root, "shaders/lib/tint.wgsl", "#include \"missing.wgsl\"\n"+tintWGSL(0, 1, 0))
	start = time.Now()
	g.clock, g.frames = start, 0
	for {
		px := g.step()
		if !dominant(px, 'r') {
			t.Fatalf("a shader that failed to bake changed the picture: %v", px)
		}
		if st, _ = g.sr.ShaderStatus(shaderProgram); st.Err != nil {
			break
		}
		if time.Since(start) > 10*time.Second {
			t.Fatal("a failed bake reported no error")
		}
	}
	if !strings.Contains(st.Err.Error(), "missing.wgsl") {
		t.Errorf("the bake error does not name the missing file: %v", st.Err)
	}
	g.save("shaders/lib/tint.wgsl", tintWGSL(0, 1, 0), 'g')
}

func medianDur(d []time.Duration) time.Duration {
	s := slices.Clone(d)
	slices.Sort(s)
	return s[len(s)/2]
}

// renderShaders returns the renderer's shader directory.
func renderShaders(t *testing.T) string {
	t.Helper()
	out, err := exec.Command("go", "list", "-f", "{{.Dir}}", "github.com/trogonengine/trogon/graphics/render").Output()
	dir := strings.TrimSpace(string(out))
	if err != nil || dir == "" {
		t.Fatalf("locating the renderer: %v %s", err, out)
	}
	return filepath.Join(dir, "shaders")
}
