package studio

import (
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
)

func TestGPUReport(t *testing.T) {
	e, click := projectPanel(t)
	dev := null.New(null.Config{})
	defer dev.Close()
	r, err := render.New(dev, render.Config{ShadowSize: 64, ProbeSize: 16})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	e.graphics = r
	click("view/menu")
	click("menu/GPU passes")
	if !e.frameReport.waiting {
		t.Fatal("not armed")
	}
	p := &gfx.FramePacket{Views: []gfx.View{{Width: 64, Height: 64, Proj: gfx.PerspectiveReverseZ(1, 1, .1), View: mgl32.Ident4()}}}
	if err := r.Render(p); err != nil {
		t.Fatal(err)
	}
	v := &e.frameReport
	if !v.open || v.waiting || v.err != nil || len(v.rows) == 0 {
		t.Fatal("missing capture", v.err)
	}
	for len(v.rows) < 24 {
		v.rows = append(v.rows, v.rows...)
	}
	click("gpu/next")
	if v.page != 1 {
		t.Fatal("paging")
	}
	click("gpu/previous")
	click("gpu/again")
	if !v.waiting {
		t.Fatal("capture again")
	}
	e.execute(platform.KeyEscape, false)
	if v.open || r.BeginStreamingProfile("test") != nil {
		t.Fatal("capture not cancelled")
	}
	click("view/menu")
	click("menu/GPU passes")
	if err := e.bindGraphics(nil); err != nil || v.open || r.BeginStreamingProfile("test") != nil {
		t.Fatal("stale capture after recovery", err)
	}
	c := passCells(render.PassSample{Name: "Opaque", View: 1, UploadBytes: 128, LiveBytes: 2 << 20, Wait: 250 * time.Microsecond, PipelineHits: 3, Residency: render.Residency{Resident: 12, Pending: 2, Denied: 3, Evicted: 4}})
	if c[0] != "2 · Opaque" || c[1] != "—" || c[5] != "128" || c[6] != "2.0" || c[7] != "3" || c[8] != "0.25" || c[9] != "12/5/4" {
		t.Fatal(c)
	}
}
