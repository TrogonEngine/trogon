package headless

import (
	"flag"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/gfx"
	"github.com/trogonengine/render"
)

func TestAntiAliasing(t *testing.T) {
	for _, tt := range []struct {
		mode string
		want render.AntiAliasing
	}{
		{"", render.AAOff},
		{"auto", render.AAFXAA},
		{"off", render.AAOff},
		{"fxaa", render.AAFXAA},
		{"msaa4x", render.AAMSAA4x},
	} {
		t.Run(tt.mode, func(t *testing.T) {
			var got render.AntiAliasing
			probe := func(app *core.App, r *render.Renderer, w, h uint32) (*gfx.FramePacket, error) {
				got = r.AntiAliasing()
				return CubesScene(app, r, w, h)
			}
			cmd := Command{Scenes: map[string]Scene{"probe": probe}}
			args := []string{"-backend=null", "-scene=probe", "-width=64", "-height=36", "-out", filepath.Join(t.TempDir(), "test.png")}
			if tt.mode != "" {
				args = append(args, "-aa="+tt.mode)
			}
			if err := cmd.Run(args); err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Fatalf("active mode %q, want %q", got, tt.want)
			}
		})
	}
	if err := Run([]string{"-aa=invalid"}); err == nil || !strings.Contains(err.Error(), "unknown anti-aliasing") {
		t.Fatalf("invalid mode returned %v", err)
	}
}

func TestProjectAntiAliasingFlag(t *testing.T) {
	cmd := Command{AddFlags: func(fs *flag.FlagSet) func(*Options) (bool, error) {
		policy := fs.String("aa", "", "project quality policy")
		return func(o *Options) (bool, error) {
			if *policy != "project" || o.AntiAliasing != "" {
				t.Fatal("host overrode the project's sampling policy")
			}
			return true, nil
		}
	}}
	if err := cmd.Run([]string{"-aa=project"}); err != nil {
		t.Fatal(err)
	}
}
