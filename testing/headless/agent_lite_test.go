//go:build agentapi

package headless

import (
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/testscene"
)

func TestAgentLite(t *testing.T) {
	var schema uint64
	for _, cfg := range []agentHostConfig{{}, {Lite: true}, {Lite: true, FPS: 1}} {
		h, err := startAgentHost(Options{Backend: gfx.BackendNull, Width: 320, Height: 180}, cfg)
		if err != nil {
			t.Fatal(err)
		}
		func() {
			defer func() {
				if err := h.app.Shutdown(); err != nil {
					t.Error(err)
				}
				h.closeAll()
			}()
			want := !cfg.Lite || cfg.FPS > 0
			if h.app.HasResource[gfx.Device]() != want || h.app.HasResource[gfx.Renderer]() != want || h.app.HasResource[gfx.SceneExtractor]() != want {
				t.Fatal("graphics resources", cfg)
			}
			if !cfg.Lite {
				schema = h.app.Schemas().Hash()
			} else {
				if schema != h.app.Schemas().Hash() {
					t.Fatal("different component schema")
				}
				limits := h.api.Limits()
				if limits.MaxSnapshots != 2 || limits.MaxJobs != 1 || h.idle != 100*time.Millisecond {
					t.Fatal(limits)
				}
				if cfg.FPS > 0 && (limits.MaxCaptureWidth != 320 || limits.MaxCaptureHeight != 180) {
					t.Fatal(limits)
				}
			}
			w, err := h.app.CreateWorld(core.WorldConfig{Name: "edit:demo", Mode: core.WorldEdit})
			if err != nil {
				t.Fatal(err)
			}
			store, _ := world.StoreOf(w)
			if err := testscene.Spawn(store); err != nil {
				t.Fatal(err)
			}
			if err := h.app.Frame(time.Second / 60); err != nil {
				t.Fatal(err)
			}
		}()
	}
}

func TestAgentLiteFlags(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"-agent-lite"}, "-agent-socket"},
		{[]string{"-agent-socket", "unused", "-agent-fps", "6"}, "between 0 and 5"},
		{[]string{"-agent-socket", "unused", "-agent-fps", "-1"}, "between 0 and 5"},
		{[]string{"-agent-socket", "unused", "-agent-lite"}, "-token-file"},
		{[]string{"-agent-socket", "unused", "-agent-fps", "1", "-backend", "null"}, "rendering backend"},
	} {
		if err := Run(tc.args); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v: %v", tc.args, err)
		}
	}
}

// Agent mode passes the renderer options RenderScene passes; lite mode keeps
// its own small budgets unless -vram-mib is given.
func TestAgentRenderOptions(t *testing.T) {
	o := Options{VRAMBudget: 256 << 20, NoOcclusion: true, ShadowSize: 512}
	for _, tc := range []struct {
		cfg    agentHostConfig
		budget uint64
		shadow uint32
		noOcc  bool
	}{
		{agentHostConfig{}, 256 << 20, 512, true},
		{agentHostConfig{Lite: true, FPS: 1}, 256 << 20, 128, true},
	} {
		var rc *render.Config
		for _, p := range agentPlugins(o, tc.cfg, nil) {
			if r, ok := p.(*render.Plugin); ok {
				rc = &r.Config
			}
		}
		if rc == nil {
			t.Fatalf("%+v: no renderer", tc.cfg)
		}
		if rc.VRAMBudget != tc.budget || rc.ShadowSize != tc.shadow || rc.NoOcclusionCulling != tc.noOcc {
			t.Errorf("%+v: budget %d, shadows %d, no occlusion %v", tc.cfg, rc.VRAMBudget, rc.ShadowSize, rc.NoOcclusionCulling)
		}
	}
}
