package game

import (
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/content/mods/gameplay/encounters"
	"github.com/trogonengine/trogon/content/mods/gameplay/poses"
	"github.com/trogonengine/trogon/content/mods/gameplay/quests"
	"github.com/trogonengine/trogon/content/mods/gameplay/skills"
	"github.com/trogonengine/trogon/content/mods/gameplay/timers"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

const maxModSave = 48 << 20

type modSave struct {
	Skills     json.RawMessage `json:"skills"`
	Market     json.RawMessage `json:"market"`
	Containers json.RawMessage `json:"containers"`
	Drops      map[string]*int `json:"drops"`
	Casts      []string        `json:"casts"`
	Ticks      *uint64         `json:"ticks"`
	Rate       int             `json:"rate"`
	Journal    json.RawMessage `json:"journal"`
	Patrols    json.RawMessage `json:"patrols"`
	Combat     json.RawMessage `json:"combat"`
	Timers     json.RawMessage `json:"timers"`
	Poses      json.RawMessage `json:"poses"`
	Speed      float64         `json:"speed"`
	Reach      float64         `json:"reach"`
}

// SaveMods is the mod-specific chunk of a save. The game owns the level,
// player, beacon state and input. This chunk includes the mod clock. Call between ticks.
func (g *Game) SaveMods() ([]byte, error) {
	if g.Journal == nil {
		return nil, errors.New("mod gameplay is inactive")
	}
	journal, err := g.Journal.Save()
	if err != nil {
		return nil, err
	}
	patrols, err := g.Patrols.Save()
	if err != nil {
		return nil, err
	}
	combat, err := g.Combat.Save()
	if err != nil {
		return nil, err
	}
	clock, err := g.Timers.Save()
	if err != nil {
		return nil, err
	}
	clips, err := g.Poses.Save()
	if err != nil {
		return nil, err
	}
	progress, err := g.Skills.Save()
	if err != nil {
		return nil, err
	}
	shops, err := g.Market.Save()
	if err != nil {
		return nil, err
	}
	containers, err := g.Containers.Save()
	if err != nil {
		return nil, err
	}
	drops := make(map[string]*int, len(g.loot.pending))
	for id, level := range g.loot.pending {
		drops[id] = &level
	}
	return json.Marshal(modSave{
		Containers: containers, Drops: drops,
		Skills: progress, Market: shops, Casts: append([]string{}, g.rules.casts...), Ticks: &g.ticks, Rate: g.rate,
		Journal: journal, Patrols: patrols, Combat: combat, Timers: clock, Poses: clips,
		Speed: g.rules.values["speed"], Reach: g.rules.values["reach"],
	})
}

// RestoreMods checks the entire chunk before committing. Call after loading
// player position and beacon state, so standing in a place or next to an NPC
// doesn't cause a spurious arrival when play resumes.
func (g *Game) RestoreMods(data []byte) error {
	if g.Journal == nil {
		return errors.New("mod gameplay is inactive")
	}
	if len(data) > maxModSave {
		return fmt.Errorf("mod save exceeds %d MiB", maxModSave>>20)
	}
	var chunk modSave
	if err := jsonv2.Unmarshal(data, &chunk, jsonv2.RejectUnknownMembers(true)); err != nil {
		return err
	}
	if chunk.Ticks == nil || *chunk.Ticks >= 1<<53 || chunk.Rate != g.rate || chunk.Casts == nil || len(chunk.Casts) > maxCasts {
		return errors.New("invalid saved mod clock or spell queue")
	}
	for _, id := range chunk.Casts {
		entry, ok := g.rules.manager.Records().Get(id)
		if !ok || entry.Kind != "spell" {
			return errors.New("invalid queued spell")
		}
	}
	fields := ModAPI()["tick"]
	for name, v := range map[string]float64{"speed": chunk.Speed, "reach": chunk.Reach} {
		if v < fields[name].Min || v > fields[name].Max {
			return errors.New("invalid saved player settings")
		}
	}
	store, ok := world.StoreOf(g.World)
	if !ok {
		return errors.New("missing game world")
	}
	player, ok := store.Get(g.Player, world.TransformComponentID).(*world.Transform)
	if !ok {
		return errors.New("missing player transform")
	}
	transforms := make([]*world.Transform, len(g.Walkers))
	for i, w := range g.Walkers {
		tr, ok := store.Get(w.Entity, world.TransformComponentID).(*world.Transform)
		if !ok {
			return errors.New("missing walker transform")
		}
		transforms[i] = tr
	}

	patrols, err := g.terrain.New(g.rules.manager)
	if err != nil {
		return err
	}
	if err = patrols.Restore(chunk.Patrols); err != nil {
		return err
	}
	combat, err := encounters.New(g.rules.manager)
	if err != nil {
		return err
	}
	if err = combat.Restore(chunk.Combat); err != nil {
		return err
	}
	clock, err := timers.New(g.rules.manager)
	if err != nil {
		return err
	}
	if err = clock.Restore(chunk.Timers); err != nil {
		return err
	}
	clips, err := poses.New(g.rules.manager)
	if err != nil {
		return err
	}
	if err = clips.Restore(chunk.Poses); err != nil {
		return err
	}
	for _, obj := range g.animated {
		if !store.Has(obj.Entity, world.TransformComponentID) {
			return errors.New("missing animation target")
		}
	}
	progress, err := skills.New(g.rules.manager)
	if err != nil {
		return err
	}
	if err = progress.Restore(chunk.Skills); err != nil {
		return err
	}
	shops, err := quests.NewMarket(g.rules.manager, g.Journal)
	if err != nil {
		return err
	}
	if err = shops.Restore(chunk.Market); err != nil {
		return err
	}
	boxes, err := quests.NewContainers(g.rules.manager, g.Journal, g.LootSeed)
	if err != nil {
		return err
	}
	if err = boxes.Restore(chunk.Containers); err != nil {
		return err
	}
	drops, err := g.loot.restoreDrops(chunk.Drops, combat, progress.Level(g.loot.skill))
	if err != nil {
		return err
	}
	// Journal.Restore is atomic and is the last operation that can fail.
	if err = g.Journal.Restore(chunk.Journal); err != nil {
		return err
	}
	g.Skills, g.rules.skills = progress, progress
	g.Market, g.rules.market = shops, shops
	g.Containers, g.loot.pending = boxes, drops
	g.ticks, g.rules.casts = *chunk.Ticks, chunk.Casts
	g.rules.values["tick"] = float64(g.ticks)
	g.Patrols, g.rules.patrols = patrols, patrols
	g.Combat, g.rules.combat = combat, combat
	g.Poses, g.rules.poses = clips, clips
	g.Timers, g.rules.timers = clock, clock
	for _, obj := range g.animated {
		if pose, ok := g.Poses.Sample(obj); ok {
			*store.Get(obj.Entity, world.TransformComponentID).(*world.Transform) = pose
			_ = store.Teleport(obj.Entity)
		}
	}
	g.rules.values["minute"] = float64(patrols.Minute())
	g.rules.values["speed"], g.rules.values["reach"] = chunk.Speed, chunk.Reach
	g.rules.values["lit"] = 0
	for _, lit := range g.Lit {
		if lit {
			g.rules.values["lit"]++
		}
	}
	for i := range g.Places {
		p := &g.Places[i]
		p.inside = player.Position.Sub(p.position).Len() <= float32(p.Location.Radius) && (!g.hasBarriers || g.clear(player.Position, p.position))
	}
	for i, tr := range transforms {
		a := g.Patrols.At(i)
		tr.Position = mgl32.Vec3{float32(a.X), float32(a.Y), float32(a.Z)}
		g.Walkers[i].inside = a.OnDuty && g.canSpeak(a.ID) && g.clear(player.Position, tr.Position) && player.Position.Sub(tr.Position).Len() <= float32(a.Radius)+.5
		g.setStance(tr, a)
		_ = store.Teleport(g.Walkers[i].Entity)
	}
	return nil
}
