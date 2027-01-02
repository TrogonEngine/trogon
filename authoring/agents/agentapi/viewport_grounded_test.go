//go:build agentapi

package agentapi

import (
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestGroundBoxes(t *testing.T) {
	a, b, c, root := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	// 4×2 ID buffer: a draws (0,0) and (1,0); b draws (3,1); c nothing.
	ids := &gfx.IDBuffer{Width: 4, Height: 2, Pixels: make([]byte, 4*2*4), Entities: []uuid.UUID{a, b, c}}
	set := func(x, y, n int) { ids.Pixels[(y*4+x)*4] = byte(n) }
	set(0, 0, 1)
	set(1, 0, 1)
	set(3, 1, 2)
	boxes := []agent.ScreenBox{{Entity: a}, {Entity: b}, {Entity: c}}
	p := &Plugin{cfg: Config{PrefabRoot: func(_ *core.World, id uuid.UUID) (uuid.UUID, bool) { return root, id == b }}}
	groundBoxes(boxes, ids)
	p.rootBoxes(nil, boxes)

	if g := boxes[0]; g.VisiblePixels != 2 || *g.VisibleCentroid != [2]float32{1, .5} || g.PrefabRoot != nil ||
		*g.Visible != (agent.Rect{X: 0, Y: 0, W: 2, H: 1}) {
		t.Errorf("a %+v %v %v", g, *g.VisibleCentroid, g.Visible)
	}
	if g := boxes[1]; g.VisiblePixels != 1 || *g.VisibleCentroid != [2]float32{3.5, 1.5} || g.PrefabRoot == nil || *g.PrefabRoot != root {
		t.Errorf("b %+v", g)
	}
	if g := boxes[2]; g.VisiblePixels != 0 || g.VisibleCentroid != nil || g.PrefabRoot != nil {
		t.Errorf("c %+v", g)
	}
	// Without a host hook, no prefab roots.
	boxes = []agent.ScreenBox{{Entity: b}}
	groundBoxes(boxes, ids)
	(&Plugin{}).rootBoxes(nil, boxes)
	if boxes[0].PrefabRoot != nil || boxes[0].VisiblePixels != 1 {
		t.Errorf("no hook %+v", boxes[0])
	}
}

func BenchmarkGroundBoxes(b *testing.B) {
	ids := &gfx.IDBuffer{Width: 1920, Height: 1080, Pixels: make([]byte, 1920*1080*4), Entities: make([]uuid.UUID, 200)}
	boxes := make([]agent.ScreenBox, len(ids.Entities))
	for i := range boxes {
		ids.Entities[i] = uuid.New()
		boxes[i].Entity = ids.Entities[i]
	}
	for i := range 1920 * 1080 {
		ids.Pixels[i*4] = byte(i / 40 % 201)
	}
	for b.Loop() {
		groundBoxes(boxes, ids)
	}
}
