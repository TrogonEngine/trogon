package game

import (
	"errors"
	"log/slog"
	"maps"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/world"
	"github.com/trogonengine/mods/actors"
	"github.com/trogonengine/mods/manager"
	"github.com/trogonengine/mods/placements"
	"github.com/trogonengine/mods/quests"
	"github.com/trogonengine/mods/records"
	modruntime "github.com/trogonengine/mods/runtime"
	"github.com/trogonengine/mods/scripting"
)

// ModAPI is shared by the game and its command-line mod manager.
func ModAPI() scripting.API {
	fields := map[string]scripting.Field{
		"speed": {Min: 0.5, Max: 15},
		"reach": {Min: 0.25, Max: 5},
		"tick":  {ReadOnly: true},
		"lit":   {ReadOnly: true},
		"shift": {ReadOnly: true},
	}
	arrival := maps.Clone(fields)
	arrival["stop"] = scripting.Field{ReadOnly: true}
	return scripting.API{"start": fields, "tick": fields, "beacon": fields, "visit": fields, "talk": fields, "quest": fields, "arrive": arrival, "choice": fields}
}

func (*Game) OptionalAfter() []core.Capability { return []core.Capability{modruntime.CapMods} }

type modRules struct {
	manager *manager.Manager
	values  scripting.Values
	warned  bool
	journal *quests.Journal
	patrols *actors.Simulation
	session *manager.Session
}

// ModOptions describes the same contract to the simulation, CLI and host UI.
func ModOptions(dir string) manager.Options {
	schema := quests.Schema()
	maps.Copy(schema, placements.Schema())
	maps.Copy(schema["npc"], actors.Fields())
	schema["npc"]["model"] = records.Field{Type: records.Ref, Target: "model", Optional: true}
	schema["location"]["marker"] = records.Field{Type: records.Flag, Optional: true}
	schema["player"] = records.Kind{"speed": {Type: records.Number, Min: 0.5, Max: 15}, "reach": {Type: records.Number, Min: 0.25, Max: 5}}
	return manager.Options{Dir: dir, API: ModAPI(), ValidateContent: validateContent, Content: &records.Definition{
		Schema: schema,
		Base: []records.Record{
			{ID: "@game:player", Kind: "player", Fields: map[string]any{"speed": speed, "reach": reach}},
			// Mesh IDs from the embedded testscene assets.
			{ID: "@game:cube", Kind: "model", Fields: map[string]any{"mesh": "0193a000-0000-7000-8000-000000000001"}},
			{ID: "@game:sphere", Kind: "model", Fields: map[string]any{"mesh": "0193a000-0000-7000-8000-000000000002"}},
		},
	}, Actions: scripting.Actions{
		"give":       {Target: "item", Min: 1, Max: 100, Whole: true},
		"hold":       {Target: "npc", Max: 1, Whole: true},
		"walk_speed": {Target: "npc", Min: actors.MinSpeed, Max: actors.MaxSpeed},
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
	r.values = scripting.Values{"speed": speed, "reach": reach, "tick": 0, "lit": 0, "shift": 0}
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
		r.journal = j
		r.session = j.Session()
		if player, ok := catalog.Get("@game:player"); ok {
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
	return nil
}

// Entering a place triggers it once until the player leaves and returns.
func (g *Game) visit(at mgl32.Vec3) {
	for i := range g.Places {
		p := &g.Places[i]
		inside := at.Sub(p.position).Len() <= float32(p.Location.Radius)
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
	if r.manager == nil {
		return
	}
	requests, err := r.session.DispatchAt(event, id, r.values)
	for _, req := range requests {
		switch req.Name {
		case "give":
			err = errors.Join(err, r.journal.Give(req.Target, int(req.Value)))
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
