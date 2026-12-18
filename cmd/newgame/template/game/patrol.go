package game

import (
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/core/contracts/world"
	"github.com/trogonengine/mods/actors"
	"github.com/trogonengine/mods/placements"
	"github.com/trogonengine/mods/quests"
	"github.com/trogonengine/mods/records"
	nav "github.com/trogonengine/navigation"
)

// The sample level has a flat walkable plane. Replace this immutable map
// with the game's baked collision map when it has walls.
var patrolMap = sync.OnceValues(func() (actors.Plane, error) {
	grid, err := nav.Bake(128, 128, 0, nil)
	return actors.Plane{Grid: grid, Origin: nav.Point{X: -64, Z: -64}}, err
})

func validateContent(c *records.Catalog) error {
	if err := quests.Validate(c); err != nil {
		return err
	}
	p, err := patrolMap()
	if err != nil {
		return err
	}
	return p.Validate(c)
}

// Walker links a moving NPC to its own world entity. NPCs without patrols
// still live at their home marker.
type Walker struct {
	Entity world.Entity
	NPC    quests.NPC
	inside bool
}

func (g *Game) spawnWalkers(store world.Store, catalog *records.Catalog) error {
	plane, err := patrolMap()
	if err != nil {
		return err
	}
	s, err := plane.New(g.rules.manager)
	if err != nil {
		return err
	}
	g.Patrols, g.rules.patrols = s, s
	if s.Len() == 0 {
		return nil
	}
	byID := map[string]quests.NPC{}
	for _, npc := range g.Journal.NPCs() {
		byID[npc.ID] = npc
	}
	var cell placements.Cell
	for i := range s.Len() {
		a := s.At(i)
		entry, _ := catalog.Get(a.ID)
		model, ok := entry.Fields["model"].(string)
		if !ok {
			model = "@game:sphere"
		}
		item, err := placements.NewInstance(catalog, a.ID, model)
		if err != nil {
			return err
		}
		item.Transform.Position = mgl32.Vec3{float32(a.X), float32(a.Y), float32(a.Z)}
		r := float32(a.Radius)
		item.Transform.Scale = mgl32.Vec3{r, r * 1.7, r}
		cell.Instances = append(cell.Instances, item)
	}
	objects, err := cell.Spawn(store)
	if err != nil {
		return err
	}
	for _, obj := range objects {
		g.Walkers = append(g.Walkers, Walker{Entity: obj.Entity, NPC: byID[obj.ID]})
	}
	g.Objects = append(g.Objects, objects...)
	return nil
}

func (g *Game) walkNPCs(player mgl32.Vec3, dt float64, transforms world.View[world.Transform, *world.Transform]) {
	if len(g.Walkers) == 0 {
		return
	}
	arrivals, err := g.Patrols.Step(dt)
	if err != nil {
		slog.Warn("NPC movement", "err", err)
		return
	}
	for _, ev := range arrivals {
		g.rules.values["stop"] = float64(ev.Stop)
		g.rules.emitAt("arrive", ev.NPC)
	}
	delete(g.rules.values, "stop")
	for i := range g.Walkers {
		w := &g.Walkers[i]
		a := g.Patrols.At(i)
		pos := mgl32.Vec3{float32(a.X), float32(a.Y), float32(a.Z)}
		transforms.Get(w.Entity).Position = pos
		near := player.Sub(pos).Len() <= float32(a.Radius)+.5
		if near && !w.inside {
			g.talk(w.NPC)
		}
		w.inside = near
	}
}

// Choose is called on the simulation thread with a reply from the game's
// own conversation UI. Recheck proximity and choice availability on input.
func (g *Game) Choose(npc, choice string) (quests.Dialogue, error) {
	if g.Journal == nil {
		return quests.Dialogue{}, errors.New("no dialogue loaded")
	}
	near := false
	for _, w := range g.Walkers {
		if w.NPC.ID == npc {
			near = w.inside
			break
		}
	}
	for _, p := range g.Places {
		if !p.inside {
			continue
		}
		for _, resident := range p.Actors {
			if resident.ID == npc {
				near = true
				break
			}
		}
	}
	if !near {
		return quests.Dialogue{}, fmt.Errorf("%q is out of range", npc)
	}
	next, err := g.Journal.Choose(npc, choice)
	if err == nil {
		g.rules.emitAt("choice", choice)
	}
	return next, err
}
