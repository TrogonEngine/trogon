package main

import (
	"math"
	"slices"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/agent"
	"github.com/trogonengine/trogon/examples/lantern/rules"
)

// playsDir is where an agent saves its runs, seen from the engine's folder.
// TestPlays plays them again.
const playsDir = "examples/lantern/testdata/plays"

// about is all that an agent knows of the game before it plays.
const about = `Catch every firefly to open the gate, then walk through it. Six levels, each one harder.
Places are in cells of the map: x grows with move.right, y with move.back, and the middle of the first cell is at 0.5, 0.5. You walk 4 cells a second, and need a gap of one cell.
In the map # is a wall, . the floor and D the gate, which is shut until all fireflies are caught. It shows only what is on the screen, and x and y tell which cell its first letter is.
Shades hunt you when they see you: from 7 cells while your lantern shines, from 2 while you hold act to cover it, never through a wall. Then you walk half as fast as before, and they hunt a little slower than you walk with light. A shade that touches you starts the level again. You see only the shades in your line of sight.
Oil burns only while the lantern shines. In a menu move.forward and move.back choose a line, choose takes it and back leaves.`

type spot struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

type shadeSight struct {
	spot
	Hunting bool `json:"hunting"`
}

// sight is what the screen shows.
type sight struct {
	Screen string   `json:"screen"`
	Menu   []string `json:"menu,omitempty"`
	Chosen int      `json:"chosen,omitempty"`
	Notice string   `json:"notice,omitempty"`
	Room   *room    `json:"room,omitempty"`
}

type room struct {
	Level     string       `json:"level"`
	Number    int          `json:"number"`
	X         int          `json:"x"`
	Y         int          `json:"y"`
	Map       []string     `json:"map"`
	Keeper    spot         `json:"keeper"`
	Fallen    bool         `json:"fallen,omitempty"` // caught; it stands up at the start
	Covered   bool         `json:"covered"`
	Oil       float64      `json:"oil"` // seconds
	Left      int          `json:"left"`
	Fireflies []spot       `json:"fireflies"`
	Flasks    []spot       `json:"flasks"`
	Shades    []shadeSight `json:"shades"`
	Seconds   float64      `json:"seconds"`
	Falls     int          `json:"falls"`
}

func place(p rules.Point) spot {
	cell := func(v int) float64 { return math.Round(float64(v)*100/rules.Unit) / 100 }
	return spot{cell(p.X), cell(p.Y)}
}

func (s screen) String() string {
	return [...]string{"title", "levels", "how to play", "playing", "paused", "cleared", "finished"}[s]
}

func (g *game) see() any {
	s := sight{Screen: g.screen.String(), Chosen: g.chosen, Notice: g.notice}
	for _, m := range g.menu {
		s.Menu = append(s.Menu, m.label)
	}
	p := g.play
	if p == nil {
		return s
	}
	// The camera follows the keeper and stops at the edges of the level.
	const wide, high = rowsShown * 16 / 9, rowsShown
	x := min(max(p.Keeper.X/rules.Unit-wide/2, 0), max(p.Width-wide, 0))
	y := min(max(p.Keeper.Y/rules.Unit-high/2, 0), max(p.Height-high, 0))
	r := &room{Level: p.Level.Name, Number: g.level + 1, X: x, Y: y, Keeper: place(p.Keeper), Fallen: p.Down > 0, Covered: p.Hooded,
		Oil: math.Round(float64(p.Oil)*10/rules.TickRate) / 10, Left: len(p.Flies), Seconds: math.Round(float64(p.Ticks)*10/rules.TickRate) / 10, Falls: p.Falls,
		Fireflies: []spot{}, Flasks: []spot{}, Shades: []shadeSight{}}
	shown := func(at rules.Point) bool {
		cx, cy := at.X/rules.Unit, at.Y/rules.Unit
		return cx >= x && cx < x+wide && cy >= y && cy < y+high
	}
	for cy := y; cy < min(y+high, p.Height); cy++ {
		var row []byte
		for cx := x; cx < min(x+wide, p.Width); cx++ {
			switch {
			case p.Gate.X/rules.Unit == cx && p.Gate.Y/rules.Unit == cy:
				row = append(row, 'D')
			case p.Wall(cx, cy):
				row = append(row, '#')
			default:
				row = append(row, '.')
			}
		}
		r.Map = append(r.Map, string(row))
	}
	for _, f := range p.Flies {
		if shown(f) {
			r.Fireflies = append(r.Fireflies, place(f))
		}
	}
	for _, f := range p.Flasks {
		if shown(f) {
			r.Flasks = append(r.Flasks, place(f))
		}
	}
	for _, v := range p.Shades {
		if shown(v.At) && p.Clear(v.At, p.Keeper) {
			r.Shades = append(r.Shades, shadeSight{place(v.At), v.Mood == rules.Hunting})
		}
	}
	s.Room = r
	return s
}

// tell writes down what happened, for agents that wait for it.
func (g *game) tell(tick uint64) {
	for _, e := range g.events {
		g.log.Add(tick, [...]string{rules.Caught: "caught", rules.Firefly: "firefly", rules.Oil: "oil", rules.Open: "open",
			rules.Seen: "seen", rules.Dark: "dark", rules.Won: "won"}[e], "")
	}
}

// mark keeps the game as it is. The progress on the disk stays the later one.
func (g *game) mark() (func() error, error) {
	was, done := *g, progress{g.done.Open, slices.Clone(g.done.Best)}
	if g.play != nil {
		was.play = g.play.Clone()
	}
	return func() error {
		g.done = progress{done.Open, slices.Clone(done.Best)}
		g.level, g.record, g.quiet, g.leaned = was.level, was.record, was.quiet, was.leaned
		g.show(was.screen) // makes the menu
		g.chosen, g.notice, g.play = was.chosen, was.notice, nil
		if was.play != nil {
			g.play = was.play.Clone()
			g.before.take(g.play)
		}
		return nil
	}, nil
}

// offer lets agents play, in a build with the tag agentapi.
func (g *game) offer(app *core.App) {
	app.SetResource(&agent.Playable{About: about, Controls: g.controls, See: g.see, Events: &g.log, Mark: g.mark})
}
