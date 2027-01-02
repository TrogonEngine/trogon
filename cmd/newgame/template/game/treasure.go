package game

import (
	"cmp"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/content/mods/gameplay/actors"
	"github.com/trogonengine/trogon/content/mods/gameplay/encounters"
	"github.com/trogonengine/trogon/content/mods/gameplay/loot"
	"github.com/trogonengine/trogon/content/mods/gameplay/quests"
	"github.com/trogonengine/trogon/content/mods/records"
	"github.com/trogonengine/trogon/foundation/core"
)

// Every actor in this game has one life. Combat persists deaths. Only
// uncollected drops need additional state, frozen at the level on death.
type treasure struct {
	skill   string
	chests  []chestSite
	sources map[string]dropSource
	pending map[string]int
}

type chestSite struct {
	id     string
	at     mgl32.Vec3
	radius float32
}

type dropSource struct {
	table string
	home  mgl32.Vec3
	auto  bool
}

func validateTreasure(c *records.Catalog, terrain actors.World) error {
	if err := quests.ValidateContainers(c); err != nil {
		return err
	}
	walkable := func(id string) bool {
		p, _ := c.Get(id)
		x, y, z := p.Fields["x"].(float64), p.Fields["y"].(float64), p.Fields["z"].(float64)
		return terrain.Clear(x, y, z, x, y, z)
	}
	for _, e := range c.List("container") {
		if !walkable(e.Fields["location"].(string)) {
			return fmt.Errorf("%s needs a walkable chest location", e.ID)
		}
	}
	for _, e := range c.List("npc") {
		if e.Fields["loot"] != nil && e.Fields["faction"] == nil {
			return fmt.Errorf("%s needs a faction to drop loot", e.ID)
		}
		if e.Fields["auto_loot"] == true && e.Fields["loot"] == nil {
			return fmt.Errorf("%s needs a loot table for auto_loot", e.ID)
		}
		if e.Fields["loot"] != nil && !walkable(e.Fields["home"].(string)) {
			return fmt.Errorf("%s needs a walkable home for drops", e.ID)
		}
	}
	return nil
}

func (g *Game) initTreasure(c *records.Catalog) error {
	boxes, err := quests.NewContainers(g.rules.manager, g.Journal, g.LootSeed)
	if err != nil {
		return err
	}
	g.Containers = boxes
	t := &g.loot
	t.sources, t.pending = map[string]dropSource{}, map[string]int{}
	player, _ := c.Get(playerID)
	t.skill, _ = player.Fields["loot_skill"].(string)
	locations := map[string]quests.Location{}
	for _, p := range g.Journal.Locations() {
		locations[p.ID] = p
	}
	pos := func(p quests.Location) mgl32.Vec3 { return mgl32.Vec3{float32(p.X), float32(p.Y), float32(p.Z)} }
	for _, chest := range boxes.List() {
		p := locations[chest.Location]
		t.chests = append(t.chests, chestSite{chest.ID, pos(p), float32(p.Radius)})
	}
	for _, e := range c.List("npc") {
		if id, ok := e.Fields["loot"].(string); ok {
			home := locations[e.Fields["home"].(string)]
			t.sources[e.ID] = dropSource{id, pos(home), e.Fields["auto_loot"] == true}
		}
	}
	return nil
}

func (g *Game) dropLoot(id string) {
	source, ok := g.loot.sources[id]
	if !ok {
		return
	}
	g.loot.pending[id] = g.Skills.Level(g.loot.skill)
	if source.auto && g.alive(playerID) {
		if err := g.pickUp(id); err != nil {
			slog.Info("loot left on defeated NPC", "id", id, "err", err)
		}
	}
}

func (g *Game) pickUp(id string) error {
	level, ok := g.loot.pending[id]
	if !ok {
		return errors.New("no pending drop")
	}
	items, err := g.Containers.Tables().Roll(g.loot.sources[id].table, level, loot.Seed(g.LootSeed, "drop/"+id, 0))
	if err != nil {
		return err
	}
	if len(items) > 0 {
		if err := g.Journal.GiveStacks(items); err != nil {
			return err
		}
	}
	delete(g.loot.pending, id)
	g.reportLoot("dropped", id, level, items)
	return nil
}

// One press searches a fallen NPC within reach or a chest inside its
// location radius. Prefer the nearest source. Ties favor the NPC so a key
// can be recovered even if its owner died on top of the locked chest.
func (g *Game) search(at mgl32.Vec3) {
	type candidate struct {
		id       string
		distance float32
		npc      bool
	}
	var near []candidate
	add := func(id string, pos mgl32.Vec3, radius float32, npc bool) {
		if d := at.Sub(pos).Len(); d <= radius && g.clear(at, pos) {
			near = append(near, candidate{id, d, npc})
		}
	}
	for _, id := range slices.Sorted(maps.Keys(g.loot.pending)) {
		pos := g.loot.sources[id].home
		if a, ok := g.Patrols.Lookup(id); ok {
			pos = mgl32.Vec3{float32(a.X), float32(a.Y), float32(a.Z)}
		}
		add(id, pos, float32(g.rules.values["reach"]), true)
	}
	for _, box := range g.loot.chests {
		add(box.id, box.at, box.radius, false)
	}
	slices.SortFunc(near, func(a, b candidate) int {
		if d := cmp.Compare(a.distance, b.distance); d != 0 {
			return d
		}
		if a.npc != b.npc {
			if a.npc {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.id, b.id)
	})
	for _, target := range near {
		id := target.id
		if target.npc {
			if err := g.pickUp(id); err != nil {
				slog.Info("cannot take drop", "id", id, "err", err)
				continue
			}
			return
		}
		stacks, err := g.Containers.Open(id, g.Skills.Level(g.loot.skill))
		if err != nil {
			slog.Info("chest locked", "id", id, "err", err)
			continue
		}
		if len(stacks) == 0 {
			slog.Info("chest empty", "id", id)
			continue
		}
		box, _ := g.Containers.Get(id)
		items, err := g.Containers.TakeAll(id)
		if err != nil {
			slog.Info("cannot take contents", "id", id, "err", err)
			continue
		}
		g.reportLoot("looted", id, box.Level, items)
		return
	}
}

func (g *Game) reportLoot(event, id string, level int, items []loot.Stack) {
	if len(items) == 0 {
		return
	}
	var quantity float64
	for _, stack := range items {
		quantity += float64(stack.Count)
		slog.Info(event, "id", id, "item", stack.Item, "count", stack.Count)
	}
	g.rules.values["quantity"], g.rules.values["level"] = quantity, float64(level)
	g.rules.emitAt(event, id)
	delete(g.rules.values, "quantity")
	delete(g.rules.values, "level")
}

func (t *treasure) hash(h *core.StateHasher) {
	h.Int64(int64(len(t.pending)))
	for _, id := range slices.Sorted(maps.Keys(t.pending)) {
		h.String(id)
		h.Int64(int64(t.pending[id]))
	}
}

func (t *treasure) restoreDrops(saved map[string]*int, combat *encounters.Simulation, level int) (map[string]int, error) {
	if saved == nil || len(saved) > len(t.sources) {
		return nil, errors.New("invalid saved drops")
	}
	out := make(map[string]int, len(saved))
	for id, v := range saved {
		f, ok := combat.Lookup(id)
		if _, known := t.sources[id]; !known || !ok || f.HP != 0 || v == nil || *v < 0 || *v > level {
			return nil, fmt.Errorf("invalid pending drop for %q", id)
		}
		out[id] = *v
	}
	return out, nil
}
