//go:build agentapi

package agentapi

import (
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestVisibleMeshBounds(t *testing.T) {
	a, b, c := uuid.UUID{1}, uuid.UUID{2}, uuid.UUID{3}
	// The same entity may be drawn in disjoint batches and submeshes.
	ids := gfx.IDBuffer{Width: 5, Height: 3, Pixels: make([]byte, 60), Entities: make([]uuid.UUID, 65538)}
	ids.Entities[0], ids.Entities[1], ids.Entities[65537] = a, b, a
	ids.Pixels[4*4] = 1
	ids.Pixels[4*11] = 2
	ids.Pixels[4*11+2] = 1
	boxes := []agent.ScreenBox{{Entity: a}, {Entity: b}, {Entity: c}}
	groundBoxes(boxes, &ids)
	if r := boxes[0].Visible; r == nil || *r != (agent.Rect{X: 1, Y: 0, W: 4, H: 3}) {
		t.Fatal("disjoint bounds", r)
	}
	if r := boxes[1].Visible; r == nil || *r != (agent.Rect{}) {
		t.Fatal("fully occluded", r)
	}
	if boxes[2].Visible != nil {
		t.Fatal("non-mesh has pixel bounds")
	}
}
