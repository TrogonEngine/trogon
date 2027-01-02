package headless

import (
	"flag"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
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
		{"spatial", render.AASpatial},
		{"quality", render.AAQuality},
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
		samples := fs.Int("supersample", 0, "project sample count")
		return func(o *Options) (bool, error) {
			if *policy != "project" || o.AntiAliasing != "" || *samples != 3 || o.ResolutionScale != 0 || o.TargetBucket != 0 {
				t.Fatal("host overrode the project's sampling policy")
			}
			return true, nil
		}
	}}
	if err := cmd.Run([]string{"-aa=project", "-supersample=3"}); err != nil {
		t.Fatal(err)
	}
}

func TestSupersampledCapture(t *testing.T) {
	const w, h = 97, 63
	cmd := Command{AddFlags: func(*flag.FlagSet) func(*Options) (bool, error) {
		return func(o *Options) (bool, error) {
			if o.ResolutionScale != 2 || o.TargetBucket != 1 || o.AntiAliasing != render.AAQuality {
				t.Fatalf("capture settings: scale %v, bucket %v, AA %q", o.ResolutionScale, o.TargetBucket, o.AntiAliasing)
			}
			res, err := RenderScene(*o)
			if err != nil {
				return true, err
			}
			if res.Shutdown != nil {
				return true, res.Shutdown
			}
			if res.Stats.InternalWidth != 2*w || res.Stats.InternalHeight != 2*h ||
				res.Stats.SceneSamples != 4 || res.Image.Bounds().Dx() != w || res.Image.Bounds().Dy() != h {
				t.Fatalf("internal %dx%d with %d samples, output %v", res.Stats.InternalWidth, res.Stats.InternalHeight, res.Stats.SceneSamples, res.Image.Bounds())
			}
			return true, nil
		}
	}}
	if err := cmd.Run([]string{"-backend=null", "-width=97", "-height=63", "-supersample", "-aa=quality"}); err != nil {
		t.Fatal(err)
	}
}

// -vram-mib and -no-occlusion come from renderflags and reach Options.
func TestMemoryFlags(t *testing.T) {
	var got Options
	cmd := Command{AddFlags: func(*flag.FlagSet) func(*Options) (bool, error) {
		return func(o *Options) (bool, error) {
			got = *o
			return true, nil
		}
	}}
	if err := cmd.Run([]string{"-vram-mib=256", "-no-occlusion"}); err != nil {
		t.Fatal(err)
	}
	if got.VRAMBudget != 256<<20 || !got.NoOcclusion {
		t.Fatalf("budget %d, no occlusion %v", got.VRAMBudget, got.NoOcclusion)
	}
	if err := Run([]string{"-vram-mib=1048577"}); err == nil || !strings.Contains(err.Error(), "invalid VRAM budget") {
		t.Fatalf("budget over the limit returned %v", err)
	}
}
