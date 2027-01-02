package game

import (
	"errors"
	"fmt"
	"log/slog"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/content/mods/gameplay/actors"
	"github.com/trogonengine/trogon/content/mods/gameplay/encounters"
	"github.com/trogonengine/trogon/content/mods/gameplay/placements"
	"github.com/trogonengine/trogon/content/mods/gameplay/poses"
	"github.com/trogonengine/trogon/content/mods/gameplay/quests"
	"github.com/trogonengine/trogon/content/mods/gameplay/rigs"
	"github.com/trogonengine/trogon/content/mods/gameplay/skills"
	"github.com/trogonengine/trogon/content/mods/gameplay/timers"
	"github.com/trogonengine/trogon/content/mods/records"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	nav "github.com/trogonengine/trogon/simulation/navigation"
)

// Both floors use the same grid coordinates. Walking, door access, NPC
// paths and line of sight all use the effective barrier records.
func patrolMap(c *records.Catalog) (actors.World, error) {
	w, err := actors.BakeWorld(c, 128, 128, nav.Point{X: -64, Z: -64}, []float64{0, 3})
	if err != nil {
		return w, err
	}
	if !w.Clear(-4, 0, 0, -4, 0, 0) {
		return w, errors.New("a barrier overlaps the player spawn")
	}
	return w, nil
}

func (g *Game) clear(a, b mgl32.Vec3) bool {
	if !g.hasBarriers {
		return a[1] == b[1]
	}
	return g.terrain.Clear(float64(a[0]), float64(a[1]), float64(a[2]), float64(b[0]), float64(b[1]), float64(b[2]))
}

func validateContent(c *records.Catalog) error {
	if err := quests.Validate(c); err != nil {
		return err
	}
	for _, validate := range []func(*records.Catalog) error{skills.Validate, quests.ValidateMarket, rigs.Validate} {
		if err := validate(c); err != nil {
			return err
		}
	}
	if player, ok := c.Get(playerID); ok {
		look, _ := player.Fields["appearance"].(string)
		a, exists := c.Get(look)
		for _, field := range []string{"motion", "walk_motion", "cast_motion"} {
			id, ok := player.Fields[field].(string)
			if !ok {
				continue
			}
			m, _ := c.Get(id)
			if !exists || a.Fields["rig"] != m.Fields["rig"] {
				return fmt.Errorf("player %s must use the same rig as the appearance", field)
			}
		}
	}
	if err := encounters.Validate(c); err != nil {
		return err
	}
	if err := timers.Validate(c); err != nil {
		return err
	}
	if err := poses.Validate(c); err != nil {
		return err
	}
	p, err := patrolMap(c)
	if err != nil {
		return err
	}
	if err := validateTreasure(c, p); err != nil {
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
	plane, err := patrolMap(catalog)
	if err != nil {
		return err
	}
	s, err := plane.New(g.rules.manager)
	if err != nil {
		return err
	}
	g.terrain = plane
	for _, b := range catalog.List("barrier") {
		if b.Fields["disabled"] != true {
			g.hasBarriers = true
			break
		}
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

func (g *Game) walkNPCs(player mgl32.Vec3, dt float64, store world.Store, transforms world.View[world.Transform, *world.Transform]) {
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
		tr := transforms.Get(w.Entity)
		if tr.Position[1] != pos[1] && g.alive(a.ID) {
			_ = store.Teleport(w.Entity)
		}
		tr.Position = pos
		g.setStance(tr, a)
		near := a.OnDuty && player.Sub(pos).Len() <= float32(a.Radius)+.5 && g.clear(player, pos) && g.canSpeak(w.NPC.ID)
		if near && !w.inside {
			g.talk(w.NPC)
		}
		w.inside = near
	}
}

func (g *Game) setStance(tr *world.Transform, a actors.Status) {
	r := float32(a.Radius)
	if !g.alive(a.ID) {
		tr.Scale = mgl32.Vec3{1.7 * r, .25 * r, r}
		tr.Position[1] -= .3
	} else {
		tr.Scale = mgl32.Vec3{r, 1.7 * r, r}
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
	if !near || !g.canSpeak(npc) {
		return quests.Dialogue{}, fmt.Errorf("%q is out of range", npc)
	}
	next, err := g.Journal.Choose(npc, choice)
	if err == nil {
		g.rules.emitAt("choice", choice)
	}
	return next, err
}
