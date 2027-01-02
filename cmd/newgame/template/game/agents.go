package game

import (
	"bytes"
	"math"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// about is all that an agent knows of the game before it plays. Say what
// winning is and what the numbers in sight mean.
const about = `Walk to every beacon to light it. Lighting all of them wins.
Places are x and z in metres: move.right adds to x, move.back adds to z. The floor is y, 0 or 3 (use takes a door).
A beacon lights when the player is less than "reach" away.`

// Plays is the folder, seen from the project's, for the runs that an agent
// saves. TestPlays plays them again.
const Plays = "game/testdata/plays"

type spot struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
}

// sight is what a player can know at a glance.
type sight struct {
	Won    bool    `json:"won"`
	Reach  float64 `json:"reach"`
	Player struct {
		spot
		Alive bool     `json:"alive"`
		HP    *float64 `json:"hp,omitempty"` // only in a game with fights; 0 is told
	} `json:"player"`
	Beacons []beaconSight `json:"beacons"`
	People  []personSight `json:"people,omitempty"`
}

type beaconSight struct {
	spot
	Lit bool `json:"lit"`
}

type personSight struct {
	spot
	ID   string `json:"id"`
	Name string `json:"name"`
}

func at(x, y, z float64) spot {
	cm := func(v float64) float64 { return math.Round(v*100) / 100 }
	return spot{cm(x), cm(y), cm(z)}
}

// see is called between ticks.
func (g *Game) see() any {
	store, _ := world.StoreOf(g.World)
	place := func(e world.Entity) spot {
		p := store.Get(e, world.TransformComponentID).(*world.Transform).Position
		return at(float64(p[0]), float64(p[1]), float64(p[2]))
	}
	s := sight{Won: g.Won(), Reach: g.rules.values["reach"]}
	s.Player.spot, s.Player.Alive = place(g.Player), g.alive(playerID)
	if g.Combat != nil {
		if f, ok := g.Combat.Lookup(playerID); ok {
			s.Player.HP = &f.HP
		}
	}
	for i, e := range g.Beacons {
		s.Beacons = append(s.Beacons, beaconSight{place(e), g.Lit[i]})
	}
	for i, w := range g.Walkers {
		if a := g.Patrols.At(i); a.OnDuty {
			s.People = append(s.People, personSight{at(a.X, a.Y, a.Z), a.ID, w.NPC.Name})
		}
	}
	return s
}

// knob is a number that an agent may try other values of. To keep one, write
// it into the game's constants or into a mod.
func (g *Game) knob(name, about string, low, high float64) agent.PlayKnob {
	return agent.PlayKnob{Name: name, About: about, Min: low, Max: high,
		Get: func() float64 { return g.rules.values[name] }, Set: func(v float64) { g.rules.values[name] = v }}
}

// offer lets agents play the game, in a build with the tag agentapi.
func (g *Game) offer(app *core.App) {
	store, _ := world.StoreOf(g.World)
	g.checkpointPosition = store.Get(g.Player, world.TransformComponentID).(*world.Transform).Position // for a mark before the first tick
	p := &agent.Playable{About: about, Controls: g.Controls, See: g.see, Events: &g.rules.log, Knobs: []agent.PlayKnob{
		g.knob("speed", "how fast the player walks, in metres per second", .5, 15),
		g.knob("reach", "how near the player must come, in metres", .25, 5),
	}}
	if g.Journal != nil {
		p.Mark = func() (func() error, error) {
			data, err := g.encode()
			if err != nil {
				return nil, err
			}
			return func() error { return g.decode(bytes.Clone(data)) }, nil
		}
	}
	app.SetResource(p)
}
