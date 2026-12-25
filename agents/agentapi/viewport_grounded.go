//go:build agentapi

package agentapi

import (
	"sync"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/agent"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"uuid"
)

// groundBoxes fills the boxes' visible bounds, pixel counts, centroids
// and prefab roots from a capture's ID buffer (blueprint §15.9: ID boxes
// for occluded, transparent and prefab-child entities).
func (p *Plugin) groundBoxes(w *core.World, boxes []agent.ScreenBox, ids *gfx.IDBuffer) {
	visibleBounds(boxes, ids)
	byID := make(map[uuid.UUID]int, len(boxes))
	for i := range boxes {
		byID[boxes[i].Entity] = i
	}
	type sum struct {
		n    int
		x, y float64
	}
	sums := make([]sum, len(boxes))
	for y := range ids.Height {
		for x := range ids.Width {
			i, ok := byID[ids.At(x, y)]
			if !ok {
				continue
			}
			s := &sums[i]
			s.n++
			s.x += float64(x) + .5
			s.y += float64(y) + .5
		}
	}
	for i, s := range sums {
		b := &boxes[i]
		if s.n > 0 {
			b.VisiblePixels = s.n
			b.VisibleCentroid = &[2]float32{float32(s.x / float64(s.n)), float32(s.y / float64(s.n))}
		}
		if root, ok := p.prefabRoot(w, b.Entity); ok {
			b.PrefabRoot = &root
		}
	}
}

// prefabRoot returns the root of the prefab instance id belongs to: the
// host's answer (Config.PrefabRoot, for worlds loaded from scene files)
// first, then the instances this plugin expanded from cmd.batch.
func (p *Plugin) prefabRoot(w *core.World, id uuid.UUID) (uuid.UUID, bool) {
	if p.cfg.PrefabRoot != nil {
		if root, ok := p.cfg.PrefabRoot(w, id); ok {
			return root, true
		}
	}
	return p.roots.lookup(id)
}

// prefabRoots remembers, for each entity an instance op spawned, the
// instance's public root UUID. The world keeps no instance marker once a
// prefab is expanded. Entries outlive a refused or undone batch; they are
// only read for entities a capture actually shows.
type prefabRoots struct {
	mu sync.Mutex
	m  map[uuid.UUID]uuid.UUID
}

func (r *prefabRoots) note(spawns []agent.BatchCommand, root uuid.UUID) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.m == nil {
		r.m = map[uuid.UUID]uuid.UUID{}
	}
	for _, c := range spawns {
		r.m[c.Entity] = root
	}
}

func (r *prefabRoots) lookup(id uuid.UUID) (uuid.UUID, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	root, ok := r.m[id]
	return root, ok
}
