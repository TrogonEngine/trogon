package starter

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds"
	"github.com/trogonengine/trogon/environment/worlds/terrain"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func TestStarterTerrain(t *testing.T) {
	root := t.TempDir()
	if err := project.CreateFrom(root, "Ground", "lift"); err != nil {
		t.Fatal(err)
	}
	const src = `{"schema_version":1,"entities":[{"id":"0193a000-0000-7000-8000-000000000001","components":{
		"worlds.terrain":{"roads":false,"landscape":["{\"mode\":\"road\",\"radius\":3}","-8 0 300","8 0 300"]}
	}}]}`
	if err := os.WriteFile(filepath.Join(root, project.FirstScene), []byte(src), 0600); err != nil {
		t.Fatal(err)
	}

	play := func(rules ...core.Plugin) *terrain.Map {
		t.Helper()
		a := core.NewApp(withTerrain(append([]core.Plugin{store.NewPlugin()}, rules...))...)
		if err := a.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { a.Shutdown() })
		saved, err := project.ReadSaved(a, root, project.FirstScene)
		if err != nil {
			t.Fatal(err)
		}
		w, err := saved.Play(a)
		if err != nil {
			t.Fatal(err)
		}
		m, ok := terrain.Of(w)
		if !ok {
			t.Fatal("no terrain map")
		}
		if h, ok := m.Height(0, 0); !ok || h != 3 {
			t.Fatalf("scene road height %v, found %v", h, ok)
		}
		return m
	}
	play()
	cfg := terrain.DefaultConfig()
	cfg.Landscape = []worlds.Stroke{{Mode: worlds.RoadSpline, Points: []procedural.Point{{X: 40, Y: 600}}, Radius: 3}}
	m := play(terrain.NewPlugin(cfg))
	if h, ok := m.Height(40, 0); !ok || h != 6 {
		t.Fatal("lost game terrain")
	}
}
