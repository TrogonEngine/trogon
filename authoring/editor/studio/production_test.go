package studio

import (
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
)

func TestViewportLooksPreserveAuthoredShadowSettings(t *testing.T) {
	sun := gfx.DirectionalLight{ShadowDistance: 91, Shadows: true}
	env := gfx.Environment{Exposure: 2}
	applyLighting(project.PreviewSettings{}, &sun, &env)
	if env.Exposure != 2 || sun.Color != (vec{}) {
		t.Fatal("manual lighting changed")
	}
	applyLighting(project.PreviewSettings{Outdoor: 3, Weather: 2}, &sun, &env)
	if sun.ShadowDistance != 91 || !sun.Shadows || sun.Direction[1] >= 0 || env.Exposure != stageLooks[2].Environment.Exposure || env.Climate.Rain != 1 || env.Climate.Snow != 0 {
		t.Fatal(sun, env)
	}
	applyLighting(project.PreviewSettings{Weather: 3}, &sun, &env)
	if env.Climate.Snow != 1 || env.Climate.Rain != 0 {
		t.Fatal("climates leaked")
	}
}

func TestReportIntervals(t *testing.T) {
	v := frameReport{rows: []render.PassSample{{Name: "upload", Encode: time.Millisecond}}}
	if s, w := v.summary(); w || !strings.Contains(s, "unavailable") {
		t.Fatal(s)
	}
	v.shadows.Reused = 4
	v.gi, v.probes = true, 9
	v.rows = append(v.rows, render.PassSample{Name: "ocean", GPU: 17 * time.Millisecond, GPUIntervals: 1})
	s, w := v.summary()
	if !w || !strings.Contains(s, "ocean 17.00") || !strings.Contains(s, "4 reused") || !strings.Contains(s, "9 pending") || !strings.Contains(s, "1/2 timed") {
		t.Fatal(s)
	}
}
