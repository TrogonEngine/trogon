//go:build agentapi

package agentapi

import (
	"sync"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"uuid"
)

// groundBoxes fills the boxes' visible bounds, pixel counts and centroids
// from a capture's ID buffer (blueprint §15.9: ID boxes for occluded,
// transparent and prefab-child entities). It leaves the projected boxes and
// the occlusion estimates of viewport.describe alone.
func groundBoxes(boxes []agent.ScreenBox, ids *gfx.IDBuffer) {
	byID := make(map[uuid.UUID]int, len(boxes))
	for i := range boxes {
		byID[boxes[i].Entity] = i
	}
	type area struct{ n, x, y, left, top, right, bottom int }
	areas := make([]area, len(boxes))
	// A pixel holds the number of an entity: look each entity up once, not
	// for every pixel.
	drawn := make([]*area, len(ids.Entities)+1)
	for n, id := range ids.Entities {
		if i, ok := byID[id]; ok && id != (uuid.UUID{}) {
			drawn[n+1] = &areas[i]
			boxes[i].Visible = &agent.Rect{}
		}
	}
	for y := range ids.Height {
		row := ids.Pixels[y*ids.Width*4:][:ids.Width*4]
		for x := range ids.Width {
			p := row[x*4:][:4]
			n := int(p[0]) | int(p[1])<<8 | int(p[2])<<16
			if n >= len(drawn) || drawn[n] == nil {
				continue
			}
			a := drawn[n]
			if a.n == 0 {
				a.left, a.top, a.right = x, y, x
			}
			a.n++
			a.x += x
			a.y += y
			a.left, a.right, a.bottom = min(a.left, x), max(a.right, x), y
		}
	}
	for i, a := range areas {
		if a.n > 0 {
			b, n := &boxes[i], float64(a.n)
			*b.Visible = agent.Rect{X: a.left, Y: a.top, W: a.right + 1 - a.left, H: a.bottom + 1 - a.top}
			b.VisiblePixels = a.n
			b.VisibleCentroid = &[2]float32{float32(float64(a.x)/n + .5), float32(float64(a.y)/n + .5)}
		}
	}
}

// rootBoxes fills the boxes' prefab roots.
func (p *Plugin) rootBoxes(w *core.World, boxes []agent.ScreenBox) {
	for i := range boxes {
		if root, ok := p.prefabRoot(w, boxes[i].Entity); ok {
			boxes[i].PrefabRoot = &root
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
