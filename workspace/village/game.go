// Command village runs an optional world-life example on Trogon's native renderer.
package main

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/trogonengine/procedural"
	"github.com/trogonengine/worlds"
	"github.com/trogonengine/worlds/life"
)

type cell = procedural.Cell

const (
	stepsPerSecond = 60
	stepTicks      = 12
)

var cast = [...]life.Resident{
	{ID: "NIA", Home: "hub", Shifts: []life.Shift{
		{Second: 0, Activity: "post", Place: "hub"},
		{Second: 10 * 3600, Activity: "lunch", Place: "landmark/0"},
		{Second: 14 * 3600, Activity: "break"},
		{Second: 16 * 3600, Activity: "rest", Place: "hub"},
	}},
	{ID: "TOM", Home: "landmark/0", Shifts: []life.Shift{
		{Second: 0, Activity: "mill", Place: "landmark/1"},
		{Second: 12 * 3600, Activity: "break"},
		{Second: 17 * 3600, Activity: "rest", Place: "landmark/0"},
	}},
	{ID: "SOL", Home: "landmark/2"},
	{ID: "INA", Home: "landmark/3"},
}

var tools = [...]string{"LANTERN", "HAMMER"}

type game struct {
	net       *worlds.Network
	town      *life.Town
	options   life.Options
	residents []life.Resident
	// The host owns the player's position and rewards. The town is the
	// only source of truth for item custody, NPCs and active deliveries.
	player   cell
	rewards  uint64
	pending  *life.Errand
	journal  []entry
	selected int
	previous cell
	walking  int
	message  string
	ttl      int
	blocked  map[cell]bool
	houses   []cell
}

func newGame(seed uint64, opts life.Options) (*game, error) {
	return newCampaign(seed, opts, cast[:])
}

func newCampaign(seed uint64, opts life.Options, residents []life.Resident) (*game, error) {
	tr, err := worlds.New(worlds.DefaultConfig())
	if err != nil {
		return nil, err
	}
	cfg := worlds.DefaultRoadConfig()
	cfg.Region = procedural.Region{MinX: -24, MinZ: -24, MaxX: 24, MaxZ: 24}
	cfg.PatchSize = 16
	cfg.Spacing = 7
	cfg.Landmarks = 4
	roads, err := tr.Roads(cfg)
	if err != nil {
		return nil, err
	}
	net, err := roads.Generate(context.Background(), seed, 1)
	if err != nil {
		return nil, err
	}
	var people []life.Resident
	if opts.Routines || opts.Roaming || opts.Errands {
		people = residents
		if opts.Routines {
			for _, r := range people {
				for _, s := range r.Shifts {
					if _, ok := net.Landmark(s.Place); s.Place != "" && !ok {
						return nil, fmt.Errorf("%s at %02d:%02d: unknown destination %q", r.ID, s.Second/3600, s.Second/60%60, s.Place)
					}
				}
			}
		}
	}
	t, err := life.NewAt(net, opts, people, 8*3600)
	if err != nil {
		return nil, err
	}
	g := &game{net: net, residents: people, town: t, options: opts, player: net.Landmarks[0].Cell, blocked: make(map[cell]bool)}
	g.previous = g.player
	g.placeHouses()
	for _, tree := range net.Props {
		g.blocked[cell{X: tree.X, Z: tree.Z}] = true
	}
	if opts.PersistentDrops {
		for _, id := range tools {
			if err := g.town.AddItem(life.Item{ID: id, Kind: id, Count: 1, Owner: life.Player, Holder: life.Player, Condition: 100}); err != nil {
				return nil, err
			}
		}
	}
	return g, nil
}

func (g *game) placeHouses() {
	for _, l := range g.net.Landmarks {
		// Search outward, preferring the far side from the camera.
		for _, d := range []cell{{X: 0, Z: -3}, {X: 3, Z: -2}, {X: -3, Z: -2}, {X: 3}, {X: -3}, {Z: 3}} {
			c := cell{X: l.Cell.X + d.X, Z: l.Cell.Z + d.Z}
			var footprint []cell
			for z := c.Z - 1; z <= c.Z+1; z++ {
				for x := c.X - 1; x <= c.X+1; x++ {
					at := cell{X: x, Z: z}
					_, b, ok := g.net.Ground(at)
					if ok && !g.blocked[at] && !g.net.Road(at) && b != worlds.Water {
						footprint = append(footprint, at)
					}
				}
			}
			if len(footprint) != 9 {
				continue
			}
			g.houses = append(g.houses, c)
			for _, a := range footprint {
				g.blocked[a] = true
			}
			break
		}
	}
}

func (g *game) say(s string) { g.message = s; g.ttl = 3 * stepsPerSecond }

func (g *game) tick(dx, dz int32) {
	if g.ttl > 0 {
		g.ttl--
	}
	if g.walking > 0 {
		g.walking--
	}
	if g.walking == 0 && (dx != 0 || dz != 0) {
		to := cell{X: g.player.X + dx, Z: g.player.Z + dz}
		h, _, _ := g.net.Ground(g.player)
		y, b, ok := g.net.Ground(to)
		if ok && !g.blocked[to] && (len(g.residents) == 0 || !g.town.RoadBlocked(to)) && (b != worlds.Water || y >= -40) && y-h <= 40 && h-y <= 40 {
			g.previous = g.player
			g.player = to
			g.walking = stepTicks
		}
	}
	g.town.Step(stepsPerSecond)
}

func (g *game) wait() {
	if !g.options.Routines && !g.options.Roaming && !g.options.Errands {
		return
	}
	g.town.Advance(4 * 3600)
	g.say("Four hours passed")
}

// The bell reaches the entire valley. A warning shout only reaches
// residents within four cells along each axis.
func (g *game) warnNearby() {
	if !g.options.Routines {
		return
	}
	x, z := g.player.X, g.player.Z
	n, err := g.town.Alert(procedural.Region{MinX: x - 4, MinZ: z - 4, MaxX: x + 5, MaxZ: z + 5}, "shelter", "", 90)
	if err != nil {
		g.say(err.Error())
		return
	}
	g.say(fmt.Sprintf("Warning heard by %d", n))
}

func (g *game) alarm() {
	if !g.options.Routines {
		return
	}
	if _, err := g.town.Alert(g.net.Region, "shelter", "", 90); err != nil {
		g.say(err.Error())
		return
	}
	g.say("Bell rung  /  residents heading home")
}

func (g *game) drop() {
	if !g.options.PersistentDrops {
		return
	}
	id := tools[g.selected]
	spot := life.Placement{Cell: g.player, OffsetCM: [3]int32{18 + 64*int32(g.selected), 122, 76}, Rotation: [3]int32{0, 26000, 0}}
	if err := g.town.Throw(life.Player, id, spot, [3]int32{}); err != nil {
		g.say("Already on the ground")
		return
	}
	g.say("Dropped " + id)
}

func (g *game) pickup() {
	if !g.options.PersistentDrops {
		return
	}
	for i := range tools {
		index := (i + g.selected) % len(tools)
		id := tools[index]
		if g.town.PickUp(life.Player, id, g.player) == nil {
			g.selected = index
			g.say("Recovered " + id)
			return
		}
	}
	g.say("Stand on an item to pick it up")
}

func (g *game) active() (life.Errand, bool) {
	for _, j := range g.town.Errands() {
		if !j.Done {
			return j, true
		}
	}
	return life.Errand{}, false
}

func nearby(a, b cell) bool { dx, dz := a.X-b.X, a.Z-b.Z; return dx*dx+dz*dz <= 2 }

func (g *game) talk() {
	if !g.options.Errands {
		return
	}
	if j, ok := g.active(); ok {
		a, _ := g.town.Lookup(j.To)
		if !nearby(g.player, a.Position) {
			g.say("Take the letter to " + j.To)
			return
		}
		if err := g.town.DeliverNear(j, g.player); err != nil {
			g.say(err.Error())
			return
		}
		g.record("delivered", j)
		g.rewards++
		g.say("Letter delivered  /  +1 coin")
		return
	}
	if g.pending == nil {
		if err := g.offer(); err != nil {
			g.say(err.Error())
			return
		}
	}
	if err := g.decide(true); err != nil {
		g.say(err.Error())
	}
}

func (g *game) visibleRegion() procedural.Region {
	return procedural.Region{MinX: g.player.X - 18, MinZ: g.player.Z - 18, MaxX: g.player.X + 19, MaxZ: g.player.Z + 19}
}

func (g *game) checkInventory() error {
	if !g.options.PersistentDrops {
		return nil
	}
	ground := g.town.GroundItems(g.net.Region)
	for _, id := range tools {
		it, ok := g.town.FindItem(id)
		if !ok || it.Kind != id || it.Owner != life.Player || it.Count != 1 || (it.Holder != "" && it.Holder != life.Player) {
			return errors.New("invalid item record")
		}
	}
	for _, it := range ground {
		if !slices.Contains(tools[:], it.ID) {
			return errors.New("unexpected item")
		}
	}
	return nil
}
