package launch_test

import (
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project/launch"
	"github.com/trogonengine/trogon/graphics/render"
	"testing"
)

func TestProjectPlayerConfig(t *testing.T) {
	s := project.DefaultSettings()
	s.Name, s.AppID = "Sample", "org.example.sample"
	s.Window = project.Window{Width: 1920, Height: 1080, MaxFPS: 120}
	s.Rendering = project.Rendering{AntiAliasing: "fxaa", Scale: 75, ShadowSize: 2048, Cascades: 3, BudgetMB: 8192}
	w, r, err := launch.Config(s)
	if err != nil {
		t.Fatal(err)
	}
	if w.Title != s.Name || w.AppID != s.AppID || !w.Fixed || !w.NoVSync || w.Width != 1920 || w.Height != 1080 || w.MaxFPS != 120 {
		t.Fatalf("window %#v", w)
	}
	if r.ResolutionScale != .75 || r.AntiAliasing != render.AAFXAA || r.ShadowSize != 2048 || r.Cascades != 3 || r.VRAMBudget != 8<<30 {
		t.Fatalf("rendering %#v", r)
	}
	s.Rendering.Scale = 135
	if _, _, err := launch.Config(s); err == nil {
		t.Fatal("accepted invalid scale")
	}
}
