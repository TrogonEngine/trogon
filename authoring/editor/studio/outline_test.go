package studio

import (
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"github.com/trogonengine/trogon/graphics/render/testscene"
)

func outlined(e *studio) (out [][]uuid.UUID) {
	for _, o := range e.view.outlines {
		out = append(out, o.Entities)
	}
	return out
}

// proxyOf is the viewport entity that stands for scene entity id.
func proxyOf(t *testing.T, e *studio, id int) uuid.UUID {
	t.Helper()
	return pickProxy(e, entityNode(t, e, id))
}

func entityNode(t *testing.T, e *studio, id int) int {
	t.Helper()
	i := slices.IndexFunc(e.nodes, func(n node) bool { return n.id == worldtest.ID(id) })
	if i < 0 {
		t.Fatalf("missing entity %d", id)
	}
	return i
}

func TestSelectionOutlines(t *testing.T) {
	e := hierarchyStudio(t)
	sync := func() {
		t.Helper()
		if err := e.view.sync(&e.session); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want ...[]int) {
		t.Helper()
		sync()
		got := outlined(e)
		if len(got) != len(want) {
			t.Fatalf("%d outlines, want %d", len(got), len(want))
		}
		for i, w := range want {
			var ids []uuid.UUID
			for _, j := range w {
				ids = append(ids, proxyOf(t, e, j))
			}
			same := len(got[i]) == len(ids)
			for _, id := range ids {
				same = same && slices.Contains(got[i], id)
			}
			if !same {
				t.Fatalf("outline %d names the wrong proxies", i)
			}
		}
	}
	selectObjects(t, e, 2)
	check([]int{2})
	if e.view.outlines[0].Color != selectedLine.Color {
		t.Fatal("wrong line for the current object")
	}
	// The current object comes last, so it wins a part shared with a group.
	selectObjects(t, e, 1, 3)
	check([]int{1}, []int{3})
	// A model without a mesh of its own brings in the parts below it.
	selectObjects(t, e, 1)
	e.nodes[entityNode(t, e, 1)].holds = true
	check([]int{1, 2, 3})
	e.view.hideHighlight = true
	check()
	e.view.hideHighlight = false
	e.nodes = e.nodes[:0]
	check()
}

func TestSelectionKeepsColour(t *testing.T) {
	dev, err := wgpu.Open(wgpu.Config{Backend: gfx.BackendSoftware, NoFallback: true})
	if err != nil {
		t.Fatal(err)
	}
	defer dev.Close()
	r, err := render.New(dev, render.Config{ShadowSize: 64, ProbeSize: 16, NoBackgroundPrewarm: true})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.PrewarmBuiltins(); err != nil {
		t.Fatal(err)
	}
	mesh, err := r.CreateMesh(shapes.CubeMesh())
	if err != nil {
		t.Fatal(err)
	}
	e := hierarchyStudio(t)
	selectObjects(t, e, 2)
	if err := e.view.sync(&e.session); err != nil {
		t.Fatal(err)
	}
	v := testscene.View(96, 64)
	v.View = mgl32.Ident4()
	p := &gfx.FramePacket{Views: []gfx.View{v}, Sun: testscene.Sun(), Instances: []gfx.Instance{
		{Mesh: mesh, Entity: proxyOf(t, e, 2), Transform: mgl32.Translate3D(0, 0, -6), Color: mgl32.Vec4{.8, .2, .2, 1}},
	}}
	// draw counts line pixels and returns the colour at the centre.
	draw := func(preview bool) (n int, mid [4]byte) {
		t.Helper()
		e.drawOutlines(r, preview)
		start := time.Now()
		for {
			p.Frame++
			p.Revision++
			if err := r.Render(p); err != nil {
				t.Fatal(err)
			}
			if !r.Settled(p.Revision).Incomplete {
				break
			}
			if time.Since(start) > time.Minute {
				t.Fatal("the outline never appears")
			}
			time.Sleep(time.Millisecond) // its shaders build in the background
		}
		pix := make([]byte, 96*64*4)
		if err := r.ReadView(0, pix); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < len(pix); i += 4 {
			if pix[i] < 80 && pix[i+1] > 230 && pix[i+2] > 170 {
				n++
			}
		}
		return n, [4]byte(pix[(32*96+48)*4:])
	}
	none, plain := draw(true)
	lines, inside := draw(false)
	if none != 0 || lines < 60 {
		t.Fatalf("%d line pixels in a preview, %d around the selection", none, lines)
	}
	if plain != inside {
		t.Fatalf("selecting changed the object from %v to %v", plain, inside)
	}
	if after, _ := draw(true); after != 0 || e.outlineErr != nil {
		t.Fatal("an asset preview keeps the outline", after, e.outlineErr)
	}
}
