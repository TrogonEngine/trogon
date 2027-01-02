package game

import (
	"errors"
	"log/slog"
	"maps"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/content/mods/gameplay/actors"
	"github.com/trogonengine/trogon/content/mods/gameplay/encounters"
	"github.com/trogonengine/trogon/content/mods/gameplay/loot"
	"github.com/trogonengine/trogon/content/mods/gameplay/placements"
	"github.com/trogonengine/trogon/content/mods/gameplay/poses"
	"github.com/trogonengine/trogon/content/mods/gameplay/quests"
	"github.com/trogonengine/trogon/content/mods/gameplay/rigs"
	"github.com/trogonengine/trogon/content/mods/gameplay/skills"
	"github.com/trogonengine/trogon/content/mods/gameplay/timers"
	"github.com/trogonengine/trogon/content/mods/manager"
	"github.com/trogonengine/trogon/content/mods/records"
	modruntime "github.com/trogonengine/trogon/content/mods/runtime"
	"github.com/trogonengine/trogon/content/mods/scripting"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/saves"
)

// ModAPI is shared by the game and its command-line mod manager.
func ModAPI() scripting.API {
	fields := map[string]scripting.Field{
		"speed":  {Min: 0.5, Max: 15},
		"reach":  {Min: 0.25, Max: 5},
		"tick":   {ReadOnly: true},
		"lit":    {ReadOnly: true},
		"minute": {ReadOnly: true},
		"shift":  {ReadOnly: true},
	}
	arrival := maps.Clone(fields)
	arrival["stop"] = scripting.Field{ReadOnly: true}
	combat := maps.Clone(fields)
	combat["amount"] = scripting.Field{ReadOnly: true}
	reward := maps.Clone(fields)
	reward["quantity"] = scripting.Field{ReadOnly: true}
	reward["level"] = scripting.Field{ReadOnly: true}
	return scripting.API{
		"looted": reward, "dropped": reward,
		"focus": fields, "healing": combat, "casted": fields, "start": fields, "tick": fields, "beacon": fields, "visit": fields, "talk": fields,
		"quest": fields, "arrive": arrival, "choice": fields, "door": fields, "timer": fields,
		"alert": combat, "lost": combat, "chase": combat, "attack": combat, "damage": combat, "death": combat,
	}
}

func (*Game) OptionalAfter() []core.Capability {
	return []core.Capability{modruntime.CapMods, saves.Capability}
}

type modRules struct {
	manager *manager.Manager
	values  scripting.Values
	warned  bool
	journal *quests.Journal
	skills  *skills.Tree
	market  *quests.Market
	casts   []string
	patrols *actors.Simulation
	combat  *encounters.Simulation
	timers  *timers.Simulation
	poses   *poses.Simulation
	session *manager.Session
	log     agent.PlayLog // what agents hear of
	now     uint64
}

// ModOptions describes the same contract to the simulation, CLI and host UI.
func ModOptions(dir string) manager.Options {
	schema := quests.Schema()
	maps.Copy(schema, quests.MarketSchema())
	maps.Copy(schema, loot.Schema())
	maps.Copy(schema, quests.ContainerSchema())
	maps.Copy(schema, skills.Schema())
	maps.Copy(schema, rigs.Schema())
	maps.Copy(schema, placements.Schema())
	maps.Copy(schema, actors.Schema())
	maps.Copy(schema, actors.ObstacleSchema())
	maps.Copy(schema, encounters.Schema())
	maps.Copy(schema, timers.Schema())
	maps.Copy(schema, poses.Schema())
	maps.Copy(schema["npc"], actors.Fields())
	maps.Copy(schema["npc"], encounters.Fields())
	schema["npc"]["model"] = records.Field{Type: records.Ref, Target: "model", Optional: true}
	schema["npc"]["loot"] = records.Field{Type: records.Ref, Target: "loot_table", Optional: true}
	schema["npc"]["auto_loot"] = records.Field{Type: records.Flag, Optional: true}
	schema["location"]["marker"] = records.Field{Type: records.Flag, Optional: true}
	schema["player"] = records.Kind{"speed": {Type: records.Number, Min: 0.5, Max: 15}, "reach": {Type: records.Number, Min: 0.25, Max: 5}}
	maps.Copy(schema["player"], encounters.Fields())
	schema["player"]["loot_skill"] = records.Field{Type: records.Ref, Target: "skill", Optional: true}
	schema["player"]["appearance"] = records.Field{Type: records.Ref, Target: "appearance", Optional: true}
	for _, field := range []string{"motion", "walk_motion", "cast_motion"} {
		schema["player"][field] = records.Field{Type: records.Ref, Target: "motion", Optional: true}
	}
	return manager.Options{Dir: dir, BuildID: "trogon-starter-harbor", API: ModAPI(), ValidateContent: validateContent, ValidateAssets: validatePlayerSkin, Content: &records.Definition{
		Schema: schema,
		Base: []records.Record{
			{ID: "@game:player", Kind: "player", Fields: map[string]any{"speed": speed, "reach": reach}},
			// Mesh IDs from the embedded basic shapes.
			{ID: "@game:cube", Kind: "model", Fields: map[string]any{"mesh": "0193a000-0000-7000-8000-000000000001"}},
			{ID: "@game:sphere", Kind: "model", Fields: map[string]any{"mesh": "0193a000-0000-7000-8000-000000000002"}},
		},
	}, Actions: scripting.Actions{
		"gain":        {Target: "skill", Min: 1, Max: 1000000, Whole: true},
		"learn":       {Target: "perk", Min: 1, Max: 1, Whole: true},
		"buy":         {Target: "offer", Min: 1, Max: 100, Whole: true},
		"sell":        {Target: "offer", Min: 1, Max: 100, Whole: true},
		"cast":        {Target: "spell", Min: 1, Max: 1, Whole: true},
		"give":        {Target: "item", Min: 1, Max: 100, Whole: true},
		"craft":       {Target: "recipe", Min: 1, Max: 100, Whole: true},
		"equip":       {Target: "item", Min: 1, Max: 1, Whole: true},
		"consume":     {Target: "item", Min: 1, Max: 1, Whole: true},
		"reset_timer": {Target: "timer", Min: 1, Max: 1, Whole: true},
		"stop_timer":  {Target: "timer", Min: 1, Max: 1, Whole: true},
		"play":        {Target: "clip", Min: 1, Max: 1, Whole: true},
		"stop":        {Target: "clip", Min: 1, Max: 1, Whole: true},
		"fail":        {Target: "quest", Min: 1, Max: 1, Whole: true},
		"hold":        {Target: "npc", Max: 1, Whole: true},
		"walk_speed":  {Target: "npc", Min: actors.MinSpeed, Max: actors.MaxSpeed},
	}}
}

// Place links a world entity to a stable location ID. The host chooses its
// representation. Reordering mods never changes an entity's UUID.
type Place struct {
	Entity   world.Entity
	Location quests.Location
	Actors   []quests.NPC
	Hidden   bool
	position mgl32.Vec3
	inside   bool
}

func (g *Game) initMods(app *core.App, store world.Store) error {
	r := &g.rules
	r.manager, _ = app.Resource[*manager.Manager]()
	r.values = scripting.Values{"speed": speed, "reach": reach, "tick": 0, "lit": 0, "shift": 0, "minute": 0}
	if r.manager == nil {
		return nil
	}
	r.session = r.manager.Session()
	if catalog := r.manager.Records(); catalog != nil {
		j, err := quests.New(r.manager)
		if err != nil {
			return err
		}
		g.Journal = j
		g.Skills, err = skills.New(r.manager)
		if err != nil {
			return err
		}
		g.Market, err = quests.NewMarket(r.manager, j)
		if err != nil {
			return err
		}
		if err = g.initTreasure(catalog); err != nil {
			return err
		}
		g.Rigs, err = rigs.New(r.manager)
		if err != nil {
			return err
		}
		r.skills, r.market = g.Skills, g.Market
		r.journal = j
		r.session = j.Session()
		g.Combat, err = encounters.New(r.manager)
		if err != nil {
			return err
		}
		r.combat = g.Combat
		g.Timers, err = timers.New(r.manager)
		if err != nil {
			return err
		}
		g.Poses, err = poses.New(r.manager)
		if err != nil {
			return err
		}
		r.timers, r.poses = g.Timers, g.Poses
		g.fighters = make(map[string]encounters.Position, g.Combat.Len())
		g.doors = loadDoors(catalog, j.Locations())
		if player, ok := catalog.Get("@game:player"); ok {
			g.Appearance, _ = player.Fields["appearance"].(string)
			g.Motion, _ = player.Fields["motion"].(string)
			g.WalkMotion, _ = player.Fields["walk_motion"].(string)
			g.CastMotion, _ = player.Fields["cast_motion"].(string)
			r.values["speed"] = player.Fields["speed"].(float64)
			r.values["reach"] = player.Fields["reach"].(float64)
		}
		cells, err := placements.Compile(catalog)
		if err != nil {
			return err
		}
		for _, cell := range cells {
			objects, err := cell.Spawn(store)
			if err != nil {
				return err
			}
			g.Objects = append(g.Objects, objects...)
		}
		if err := g.spawnWalkers(store, catalog); err != nil {
			return err
		}
		residents := map[string][]quests.NPC{}
		for _, npc := range j.NPCs() {
			if _, moving := g.Patrols.Lookup(npc.ID); moving {
				continue
			}
			residents[npc.Home] = append(residents[npc.Home], npc)
		}
		for _, location := range j.Locations() {
			e, err := store.Spawn(placements.EntityID(location.ID))
			if err != nil {
				return err
			}
			t, err := store.Add(e, world.TransformComponentID)
			if err != nil {
				return err
			}
			pos := mgl32.Vec3{float32(location.X), float32(location.Y), float32(location.Z)}
			*t.(*world.Transform) = world.Transform{Position: pos, Rotation: mgl32.QuatIdent(), Scale: mgl32.Vec3{1, 1, 1}}
			entry, _ := catalog.Get(location.ID)
			g.Places = append(g.Places, Place{Entity: e, Location: location, Actors: residents[location.ID], position: pos, Hidden: entry.Fields["marker"] == false})
		}
	}
	r.emit("start")
	if g.Poses != nil {
		for _, obj := range g.Objects {
			if pose, ok := g.Poses.Sample(obj); ok {
				*store.Get(obj.Entity, world.TransformComponentID).(*world.Transform) = pose
				g.animated = append(g.animated, obj)
			}
		}
	}
	return nil
}

// Entering a place triggers it once until the player leaves and returns.
func (g *Game) visit(at mgl32.Vec3) {
	for i := range g.Places {
		p := &g.Places[i]
		inside := at.Sub(p.position).Len() <= float32(p.Location.Radius) && (!g.hasBarriers || g.clear(at, p.position))
		entered := inside && !p.inside
		p.inside = inside
		if !entered {
			continue
		}
		g.Journal.Visit(p.Location.ID)
		g.rules.emitAt("visit", p.Location.ID)
		for _, npc := range p.Actors {
			g.talk(npc)
		}
	}
}

func (g *Game) talk(npc quests.NPC) {
	if !g.canSpeak(npc.ID) {
		return
	}
	line, done, err := g.Journal.Talk(npc.ID)
	if err != nil {
		slog.Warn("quest", "err", err)
	}
	slog.Info("dialogue", "npc", npc.Name, "line", line)
	g.rules.emitAt("talk", npc.ID)
	for _, id := range done {
		slog.Info("quest complete", "id", id)
		g.rules.emitAt("quest", id)
	}
}

func (r *modRules) tick(tick uint64, shift bool) {
	r.values["tick"] = float64(tick)
	r.values["shift"] = 0
	if shift {
		r.values["shift"] = 1
	}
	r.emit("tick")
}

func (r *modRules) emit(event string) { r.emitAt(event, "") }

func (r *modRules) emitAt(event, id string) {
	if event != "tick" {
		r.log.Add(r.now, event, id)
	}
	if r.manager == nil {
		return
	}
	requests, err := r.session.DispatchAt(event, id, r.values)
	for _, req := range requests {
		switch req.Name {
		case "gain":
			err = errors.Join(err, r.skills.Gain(req.Target, int(req.Value)))
		case "learn":
			if e := r.skills.Learn(req.Target); e != nil {
				err = errors.Join(err, e)
			} else {
				slog.Info("learned perk", "id", req.Target, "rank", r.skills.Rank(req.Target))
			}
		case "buy":
			if e := r.market.BuyOffer(req.Target, int(req.Value)); e != nil {
				err = errors.Join(err, e)
			} else {
				slog.Info("purchase", "offer", req.Target, "count", int(req.Value))
			}
		case "sell":
			err = errors.Join(err, r.market.SellOffer(req.Target, int(req.Value)))
		case "cast":
			if len(r.casts) >= maxCasts {
				err = errors.Join(err, errors.New("too many spell requests"))
			} else {
				r.casts = append(r.casts, req.Target)
			}
		case "give":
			err = errors.Join(err, r.journal.Give(req.Target, int(req.Value)))
		case "craft":
			err = errors.Join(err, r.journal.Craft(req.Target, int(req.Value)))
		case "equip":
			err = errors.Join(err, r.journal.Equip(req.Target))
		case "consume":
			err = errors.Join(err, r.consume(req.Target))
		case "reset_timer":
			err = errors.Join(err, r.timers.Reset(req.Target))
		case "stop_timer":
			err = errors.Join(err, r.timers.Stop(req.Target))
		case "play":
			err = errors.Join(err, r.poses.Start(req.Target))
		case "stop":
			err = errors.Join(err, r.poses.Stop(req.Target))
		case "fail":
			err = errors.Join(err, r.journal.Fail(req.Target))
		case "hold":
			err = errors.Join(err, r.patrols.Hold(req.Target, req.Value != 0))
		case "walk_speed":
			err = errors.Join(err, r.patrols.SetSpeed(req.Target, req.Value))
		}
	}
	if err != nil && !r.warned {
		slog.Warn("skipped a gameplay handler", "err", err)
		r.warned = true
	}
}

// The selected player body must work in the resulting load order, even
// when a later mod changes only a pack or just a joint's bind transform.
func validatePlayerSkin(c *records.Catalog, read manager.AssetReader) error {
	player, ok := c.Get(playerID)
	if !ok {
		return nil
	}
	id, _ := player.Fields["appearance"].(string)
	if id == "" {
		return nil
	}
	return rigs.CheckSkin(c, id, read)
}
