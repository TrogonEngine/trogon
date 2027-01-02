package assets_test

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	passets "github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// The M2 exit gates ask for shader and scene hot reload in under 200 ms.
// These tests measure the asset side of that path end to end, as a dev
// build runs it: a file is saved, the watcher sees it, the bake library
// re-bakes, the registry reloads on a loader task, and the reload event
// reaches a subscriber in a 60 Hz frame loop. The render and world
// plugins subscribe to that event to rebuild a pipeline or a scene.
const reloadGate = 200 * time.Millisecond

type reloadRig struct {
	t      *testing.T
	root   string
	app    *core.App
	reg    assets.Registry
	plugin *passets.Plugin
	baker  *bake.Baker
	events chan assets.Event
}

func newReloadRig(t *testing.T, mode passets.WatchMode, files map[string]string) *reloadRig {
	t.Helper()
	return configuredReloadRig(t, passets.WatchConfig{Mode: mode}, files)
}

func configuredReloadRig(t *testing.T, cfg passets.WatchConfig, files map[string]string) *reloadRig {
	t.Helper()
	mode := cfg.Mode
	root := t.TempDir()
	for p, data := range files {
		writeAtomic(t, root, p, data)
	}
	quiet := slog.New(slog.DiscardHandler)
	b, err := bake.Open(bake.Config{
		Root:      root,
		Importers: append(bake.DefaultImporters(), bake.RawImporter{Exts: []string{".scene"}}),
		Log:       quiet,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Close() })
	p := passets.NewPlugin(passets.Config{
		Source:      b,
		Watch:       true,
		WatchConfig: cfg,
		Log:         quiet,
	})
	app := core.NewApp(p)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	})
	r := &reloadRig{t: t, root: root, app: app, reg: app.MustResource[assets.Registry](), plugin: p, baker: b, events: make(chan assets.Event, 64)}
	cancel := r.reg.Subscribe(func(e assets.Event) { r.events <- e })
	t.Cleanup(cancel)
	select {
	case <-p.Watcher().Ready():
	case <-time.After(5 * time.Second):
		t.Fatal("watcher not ready")
	}
	if got := p.Watcher().Polling(); got != (mode == passets.WatchPoll) {
		t.Fatalf("polling = %v in mode %d", got, mode)
	}
	return r
}

// writeAtomic saves a file the way editors do: write a temporary file,
// then rename it over the old one.
func writeAtomic(t *testing.T, root, p, data string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(p))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	tmp := full + ".tmp"
	if err := os.WriteFile(tmp, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, full); err != nil {
		t.Fatal(err)
	}
}

func (r *reloadRig) guid(p string) assets.GUID {
	g, ok := r.baker.GUIDOf(p)
	if !ok {
		r.t.Fatalf("no GUID for %s", p)
	}
	return g
}

// step runs one frame and waits for the next 60 Hz frame boundary.
func (r *reloadRig) step(start time.Time, frame *int) {
	if err := (core.ManualDriver{}).Step(r.app); err != nil {
		r.t.Fatal(err)
	}
	*frame++
	if d := time.Until(start.Add(time.Duration(*frame) * time.Second / 60)); d > 0 {
		time.Sleep(d)
	}
}

// load requests g and runs frames until it is ready.
func (r *reloadRig) load(s assets.ScopeID, g assets.GUID, k assets.Kind) assets.Handle {
	h, err := r.reg.Request(s, g, k)
	if err != nil {
		r.t.Fatal(err)
	}
	start, frame := time.Now(), 0
	for r.reg.Status(h).State != assets.StateReady {
		if time.Since(start) > 5*time.Second {
			r.t.Fatalf("%s not loaded: %+v", g, r.reg.Status(h))
		}
		r.step(start, &frame)
	}
	r.drain()
	return h
}

func (r *reloadRig) drain() {
	for {
		select {
		case <-r.events:
		default:
			return
		}
	}
}

// change saves a file and runs frames until an event for g arrives. It
// returns the event and the time from the save to the event.
func (r *reloadRig) change(p, data string, g assets.GUID) (assets.Event, time.Duration) {
	r.t.Helper()
	r.drain()
	start, frame := time.Now(), 0
	writeAtomic(r.t, r.root, p, data)
	for time.Since(start) < 5*time.Second {
		r.step(start, &frame)
		for {
			select {
			case e := <-r.events:
				if e.GUID == g {
					return e, time.Since(start)
				}
				continue
			default:
			}
			break
		}
	}
	r.t.Fatalf("no event for %s after saving %s", g, p)
	return assets.Event{}, 0
}

func median(d []time.Duration) time.Duration {
	s := slices.Clone(d)
	slices.Sort(s)
	return s[len(s)/2]
}

func testHotReloadLatency(t *testing.T, mode passets.WatchMode) {
	if testing.Short() {
		t.Skip("timing test")
	}
	r := newReloadRig(t, mode, map[string]string{
		"shaders/lit.wgsl":    "#include \"common.wgsl\"\nfn lit() -> f32 { return common(); }\n",
		"shaders/common.wgsl": "fn common() -> f32 { return 0.0; }\n",
		"levels/room.scene":   "{\"entities\": 0}\n",
	})
	s, _ := r.reg.NewScope("level")
	shader := r.guid("shaders/lit.wgsl")
	scene := r.guid("levels/room.scene")
	hs := r.load(s, shader, assets.KindShader)
	hb := r.load(s, scene, assets.KindBlob)

	var shaderLat, sceneLat []time.Duration
	for i := range 5 {
		// A shader reloads when a file it includes changes.
		src := "fn common() -> f32 { return " + string(rune('1'+i)) + ".0; }\n"
		e, d := r.change("shaders/common.wgsl", src, shader)
		if e.Type != assets.EventReloaded {
			t.Fatalf("shader event %+v", e)
		}
		if sh, _ := r.reg.Shader(hs); sh == nil || !strings.Contains(sh.Source, string(rune('1'+i))+".0") {
			t.Fatalf("shader not reloaded: %+v", sh)
		}
		shaderLat = append(shaderLat, d)

		// A scene file reloads. The world plugin's scene importer will
		// replace the raw one; the path to the event is the same.
		e, d = r.change("levels/room.scene", "{\"entities\": "+string(rune('1'+i))+"}\n", scene)
		if e.Type != assets.EventReloaded {
			t.Fatalf("scene event %+v", e)
		}
		sceneLat = append(sceneLat, d)
	}
	t.Logf("save-to-reload-event latency: shader %v (median %v), scene %v (median %v)", shaderLat, median(shaderLat), sceneLat, median(sceneLat))
	if m := median(shaderLat); m > reloadGate {
		t.Errorf("shader hot reload median %v, over the %v gate", m, reloadGate)
	}
	if m := median(sceneLat); m > reloadGate {
		t.Errorf("scene hot reload median %v, over the %v gate", m, reloadGate)
	}

	// A broken include fails the reload and keeps the last good shader.
	good, _ := r.reg.Shader(hs)
	e, _ := r.change("shaders/lit.wgsl", "#include \"missing.wgsl\"\n", shader)
	if e.Type != assets.EventReloadFailed || e.Err == nil {
		t.Fatalf("broken include gave %+v", e)
	}
	if sh, _ := r.reg.Shader(hs); sh != good || r.reg.Status(hs).State != assets.StateReady {
		t.Error("a failed reload replaced the last good shader")
	}
	// Fixing it reloads again.
	if e, _ := r.change("shaders/lit.wgsl", "fn lit() -> f32 { return 2.0; }\n", shader); e.Type != assets.EventReloaded {
		t.Errorf("fixed shader gave %+v", e)
	}
	if b, _ := r.reg.Get(hb); b == nil {
		t.Error("scene unloaded")
	}
}

func TestHotReloadLatencyEvents(t *testing.T) { testHotReloadLatency(t, passets.WatchAuto) }

func TestHotReloadLatencyPolling(t *testing.T) { testHotReloadLatency(t, passets.WatchPoll) }

// Real rename events, bake cache, registry and application frame scheduling.
// Both reads and callbacks must agree on every frame, including a bad save
// and a repair that rewrites just one member of the rejected pair.
func TestHotReloadPair(t *testing.T) {
	for _, mode := range []passets.WatchMode{passets.WatchAuto, passets.WatchPoll} {
		t.Run(map[passets.WatchMode]string{passets.WatchAuto: "events", passets.WatchPoll: "poll"}[mode], func(t *testing.T) {
			g := assets.NewGUID()
			texture := func(size int) string {
				im := image.NewNRGBA(image.Rect(0, 0, size, size))
				im.SetNRGBA(0, 0, color.NRGBA{R: 4, G: 8, A: 255})
				var buf bytes.Buffer
				if err := png.Encode(&buf, im); err != nil {
					t.Fatal(err)
				}
				return buf.String()
			}
			material := func(size int) string {
				return fmt.Sprintf(`{"schema_version":1,"name":"width-%d","textures":{"base_color":{"texture":"%s"}}}`, size, g)
			}
			cfg := passets.WatchConfig{Mode: mode, Quiet: 45 * time.Millisecond, PollInterval: 5 * time.Millisecond}
			r := configuredReloadRig(t, cfg, map[string]string{
				"wood.material": material(4), "oak.png": texture(4),
				"oak.png.meta": fmt.Sprintf(`{"schema_version":1,"guid":"%s","importer":"texture"}`, g),
			})
			scope, _ := r.reg.NewScope("level")
			m := r.load(scope, r.guid("wood.material"), assets.KindMaterial)
			tx := r.load(scope, g, assets.KindTexture)
			read := func() {
				t.Helper()
				mat, mok := r.reg.Material(m)
				tex, tok := r.reg.Texture(tx)
				if !mok || !tok || mat.Name != fmt.Sprintf("width-%d", tex.Width) || r.reg.Status(m).Revision != r.reg.Status(tx).Revision {
					t.Fatalf("mixed material %s and texture width %d, states %+v %+v", mat.Name, tex.Width, r.reg.Status(m), r.reg.Status(tx))
				}
			}
			read()
			cancel := r.reg.Subscribe(func(assets.Event) { read() })
			defer cancel()
			await := func(revision uint32, failed bool) {
				t.Helper()
				start, frame := time.Now(), 0
				for time.Since(start) < 5*time.Second {
					r.step(start, &frame)
					read()
					a, b := r.reg.Status(m), r.reg.Status(tx)
					if a.Revision == revision && (a.Err != nil) == failed && (b.Err != nil) == failed {
						t.Logf("revision %d failed=%v after %d frames", revision, failed, frame)
						return
					}
				}
				t.Fatal("update timed out", r.reg.Status(m), r.reg.Status(tx))
			}
			first := texture(16)
			writeAtomic(t, r.root, "wood.material", material(16))
			writeAtomic(t, r.root, "oak.png", first)
			await(2, false)
			writeAtomic(t, r.root, "wood.material", material(32))
			writeAtomic(t, r.root, "oak.png", "not a PNG")
			await(2, true)
			writeAtomic(t, r.root, "oak.png", texture(32))
			await(3, false)
		})
	}
}
