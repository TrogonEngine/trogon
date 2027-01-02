package game

import (
	"errors"
	"log/slog"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/content/mods/gameplay/encounters"
	"github.com/trogonengine/trogon/content/mods/gameplay/quests"
	"github.com/trogonengine/trogon/content/mods/records"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

const maxCasts = 16
const playerID = "@game:player"

type passage struct {
	id       string
	from, to mgl32.Vec3
	radius   float32
}

// Build both directions once. On overlapping entrances, stable record order
// determines which door receives a single interaction.
func loadDoors(c *records.Catalog, locations []quests.Location) []passage {
	byID := map[string]quests.Location{}
	for _, p := range locations {
		byID[p.ID] = p
	}
	var doors []passage
	pos := func(p quests.Location) mgl32.Vec3 { return mgl32.Vec3{float32(p.X), float32(p.Y), float32(p.Z)} }
	for _, e := range c.List("door") {
		if e.Fields["disabled"] == true {
			continue
		}
		a, b := byID[e.Fields["from"].(string)], byID[e.Fields["to"].(string)]
		doors = append(doors, passage{e.ID, pos(a), pos(b), float32(a.Radius)})
		if e.Fields["one_way"] != true {
			doors = append(doors, passage{e.ID, pos(b), pos(a), float32(b.Radius)})
		}
	}
	return doors
}

func (g *Game) travel(player *world.Transform) bool {
	for _, d := range g.doors {
		if player.Position.Sub(d.from).Len() <= d.radius && g.clear(player.Position, d.from) {
			player.Position = d.to
			g.rules.emitAt("door", d.id)
			return true
		}
	}
	return false
}

func (g *Game) alive(id string) bool {
	if g.Combat == nil {
		return true
	}
	f, ok := g.Combat.Lookup(id)
	return !ok || f.HP > 0
}

func (g *Game) canSpeak(id string) bool {
	if !g.alive(playerID) || !g.alive(id) {
		return false
	}
	player, _ := g.Combat.Lookup(playerID)
	npc, _ := g.Combat.Lookup(id)
	return g.Combat.Relation(player.Faction, npc.Faction) != encounters.Enemy
}

// Only consume a healing item when the player can use its effect.
func (r *modRules) consume(id string) error {
	f, ok := r.combat.Lookup(playerID)
	if !ok || f.HP <= 0 || f.HP >= f.MaxHP {
		return errors.New("player cannot be healed")
	}
	amount, err := r.journal.Use(id)
	if err != nil {
		return err
	}
	return r.combat.Heal(playerID, float64(amount))
}

// The host supplies positions. Combat chooses targets from one snapshot.
// Steering updates affect movement after all attacks have been resolved.
func (g *Game) engage(player mgl32.Vec3, dt float64) {
	c := g.Combat
	if c == nil || c.Len() == 0 {
		g.rules.casts = nil
		return
	}
	positions := g.fighters
	clear(positions)
	put := func(id string, p mgl32.Vec3) {
		if _, active := c.Lookup(id); active {
			positions[id] = encounters.Position{X: float64(p[0]), Y: float64(p[1]), Z: float64(p[2])}
		}
	}
	if _, ok := c.Lookup(playerID); ok {
		stats := g.Journal.Stats()
		d, a := g.Skills.Bonuses()
		if err := c.SetBonuses(playerID, min(encounters.MaxBonus, stats.Damage+d), min(encounters.MaxBonus, stats.Armor+a)); err != nil {
			slog.Warn("equipment", "err", err)
		}
		put(playerID, player)
	}
	for _, p := range g.Places {
		for _, npc := range p.Actors {
			put(npc.ID, p.position)
		}
	}
	for i := range g.Walkers {
		a := g.Patrols.At(i)
		if a.OnDuty {
			positions[a.ID] = encounters.Position{X: a.X, Y: a.Y, Z: a.Z}
		}
	}
	visible := func(a, b string) bool {
		from, to := positions[a], positions[b]
		return g.terrain.Clear(from.X, from.Y, from.Z, to.X, to.Y, to.Z)
	}
	events, err := c.StepVisible(dt, positions, visible)
	if err != nil {
		slog.Warn("combat", "err", err)
		return
	}
	// Flush once. Requests triggered by spell results run next tick.
	casts := g.rules.casts
	g.rules.casts = nil
	for _, id := range casts {
		sp, _, ok := c.Spell(playerID, id)
		if !ok {
			slog.Info("unknown spell", "id", id)
			continue
		}
		actor, _ := c.Lookup(playerID)
		target := actor.Target
		if sp.Target == encounters.Self {
			target = playerID
		}
		if sp.Target == encounters.Ally {
			target = ""
			for i := range c.Len() {
				a := c.At(i)
				if a.ID != playerID && a.HP > 0 && a.HP < a.MaxHP && c.Relation(a.Faction, actor.Faction) == encounters.Ally {
					if _, present := positions[a.ID]; present && visible(playerID, a.ID) {
						from, to := positions[playerID], positions[a.ID]
						x, y, z := from.X-to.X, from.Y-to.Y, from.Z-to.Z
						if float64(x*x)+float64(y*y)+float64(z*z) <= sp.Range*sp.Range {
							target = a.ID
							break
						}
					}
				}
			}
		}
		more, castErr := c.Cast(playerID, target, id, positions, visible)
		if castErr != nil {
			slog.Info("spell unavailable", "id", id, "err", castErr)
			continue
		}
		slog.Info("cast spell", "id", id, "target", target)
		g.rules.emitAt("casted", id)
		events = append(events, more...)
	}
	for _, ev := range events {
		subject := ev.Actor
		if ev.Kind == encounters.Death || ev.Kind == encounters.Damage || ev.Kind == encounters.Healing {
			subject = ev.Target
		}
		if ev.Kind == encounters.Death {
			slog.Info("defeated", "actor", ev.Actor, "target", ev.Target)
			g.dropLoot(ev.Target)
		}
		g.rules.values["amount"] = ev.Amount
		g.rules.emitAt(ev.Kind, subject)
	}
	delete(g.rules.values, "amount")
	for i := range g.Walkers {
		a := g.Patrols.At(i)
		f, ok := c.Lookup(a.ID)
		if !ok {
			continue
		}
		err = nil
		switch f.Mode {
		case encounters.Dead:
			err = g.Patrols.Hold(a.ID, true)
		case encounters.Chase, encounters.Attack:
			p := positions[f.Target]
			if f.Mode == encounters.Attack {
				p = positions[f.ID]
			}
			err = g.Patrols.Pursue(a.ID, p.X, p.Y, p.Z)
		default:
			if a.Pursuing {
				err = g.Patrols.ResumePatrol(a.ID)
			}
		}
		if err != nil && !g.rules.warned {
			slog.Warn("patrol pursuit", "actor", a.ID, "err", err)
			g.rules.warned = true
		}
	}
}
