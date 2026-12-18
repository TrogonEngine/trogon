package game

import (
	"errors"
	"log/slog"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/core/contracts/world"
	"github.com/trogonengine/mods/encounters"
	"github.com/trogonengine/mods/quests"
	"github.com/trogonengine/mods/records"
)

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
		if err := c.SetBonuses(playerID, stats.Damage, stats.Armor); err != nil {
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
	events, err := c.StepVisible(dt, positions, func(a, b string) bool {
		from, to := positions[a], positions[b]
		return g.terrain.Clear(from.X, from.Y, from.Z, to.X, to.Y, to.Z)
	})
	if err != nil {
		slog.Warn("combat", "err", err)
		return
	}
	for _, ev := range events {
		subject := ev.Actor
		if ev.Kind == encounters.Death || ev.Kind == encounters.Damage {
			subject = ev.Target
		}
		if ev.Kind == encounters.Death {
			slog.Info("defeated", "actor", ev.Actor, "target", ev.Target)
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
