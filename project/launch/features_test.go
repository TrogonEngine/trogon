package launch_test

import (
	"encoding/json"
	"testing"

	"github.com/trogonengine/editor/project"
	"github.com/trogonengine/editor/project/launch"
	"github.com/trogonengine/editor/project/module"
)

func TestGraphicsFeatureLayers(t *testing.T) {
	s := project.DefaultSettings()
	check := func(platform string, overrides module.Values, want [3]bool) {
		t.Helper()
		_, cfg, err := launch.ConfigFor(s, platform, overrides)
		got := [3]bool{cfg.HardwareRayQueries, cfg.GeometryStreaming, cfg.VirtualTextures}
		if err != nil || got != want || (cfg.Preset == "Default") != want[0] {
			t.Fatal(platform, got, want, err)
		}
	}
	check("linux", nil, [3]bool{})
	s.Modules = module.Values{"render.features": json.RawMessage(`{"hardware_ray_queries":true,"geometry_streaming":true}`)}
	s.Platforms = map[string]module.Values{"linux": {"render.features": json.RawMessage(`{"geometry_streaming":false,"virtual_textures":true}`)}}
	check("windows", nil, [3]bool{true, true, false})
	check("linux", nil, [3]bool{true, false, true})
	check("linux", module.Values{"render.features": json.RawMessage(`{"hardware_ray_queries":false}`)}, [3]bool{false, false, true})
}
