package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/trogonengine/trogon/examples/lantern/rules"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/saves"
)

// controls: keys are USB HID usage IDs, and the buttons of a controller count
// by position. "act" covers the lantern in play and chooses in a menu.
const controls = `{
  "move_axes": [0, 1],
  "contexts": [{"name": "play", "enabled": true, "bindings": [
    {"action": "move.forward", "device": "keyboard", "code": 26},
    {"action": "move.left",    "device": "keyboard", "code": 4},
    {"action": "move.back",    "device": "keyboard", "code": 22},
    {"action": "move.right",   "device": "keyboard", "code": 7},
    {"action": "move.forward", "device": "keyboard", "code": 82},
    {"action": "move.left",    "device": "keyboard", "code": 80},
    {"action": "move.back",    "device": "keyboard", "code": 81},
    {"action": "move.right",   "device": "keyboard", "code": 79},
    {"action": "act",          "device": "keyboard", "code": 44},
    {"action": "act",          "device": "keyboard", "code": 225},
    {"action": "choose",       "device": "keyboard", "code": 40},
    {"action": "back",         "device": "keyboard", "code": 41},

    {"action": "move.forward", "device": "gamepad", "code": 12},
    {"action": "move.back",    "device": "gamepad", "code": 13},
    {"action": "move.left",    "device": "gamepad", "code": 14},
    {"action": "move.right",   "device": "gamepad", "code": 15},
    {"action": "act",          "device": "gamepad", "code": 0},
    {"action": "act",          "device": "gamepad", "code": 7},
    {"action": "back",         "device": "gamepad", "code": 1},
    {"action": "back",         "device": "gamepad", "code": 9}
  ]}]
}`

type screen uint8

const (
	title screen = iota
	levels
	howTo
	playing
	paused
	cleared
	finished
)

const slot = "progress"

// progress is what a save holds.
type progress struct {
	Open int   // levels that may be played
	Best []int // ticks for each level, 0 for one never won
}

func saveConfig(dir string) saves.Config {
	return saves.Config{App: "trogon-lantern", Dir: dir, Schema: 1}
}

// item is a line of a menu.
type item struct {
	label string
	run   func()
}

// game is the plugin that turns input into moves and menus. Its fields are
// read by the view and the sounds after each tick.
type game struct {
	core.BasePlugin
	controls *core.ActionMap
	saves    *saves.Plugin
	quit     func()

	screen  screen
	level   int
	play    *rules.Game
	before  scene // where things were a tick ago, to blend with
	menu    []item
	chosen  int
	leaned  bool // the stick is held up or down
	record  bool // the last level was won in the best time so far
	quiet   bool
	notice  string // a problem with the saves
	events  []rules.Event
	log     agent.PlayLog // the same for agents, see agents.go
	clicked bool          // the menu moved or was used in this tick
	done    progress
}

// scene is what moves.
type scene struct {
	keeper rules.Point
	shades []rules.Point
}

func (s *scene) take(g *rules.Game) {
	s.keeper, s.shades = g.Keeper, s.shades[:0]
	for _, v := range g.Shades {
		s.shades = append(s.shades, v.At)
	}
}

func newGame() (*game, error) {
	c, err := core.ParseActionMap([]byte(controls))
	if err != nil {
		return nil, err
	}
	g := &game{controls: c, quit: func() {}}
	g.done = progress{Open: 1, Best: make([]int, len(rules.Levels()))}
	g.show(title)
	return g, nil
}

func (*game) ID() string                  { return "example.lantern" }
func (*game) Requires() []core.Capability { return []core.Capability{saves.Capability} }

func (g *game) Build(app *core.App) error {
	g.offer(app)
	return app.AddSystem(core.FixedUpdate, core.System{
		Name: "lantern.play", ReadsRes: core.Types(core.T[*core.InputSnapshot]()),
		Run: func(ctx *core.SystemCtx) { g.step(ctx.MustResource[*core.InputSnapshot]()) },
	})
}

// Init loads the progress.
func (g *game) Init(app *core.App) error {
	g.saves = app.MustResource[*saves.Plugin]()
	s, err := g.saves.Store().Load(slot)
	if damaged, ok := errors.AsType[*saves.DamagedError](err); ok && damaged.Backup != nil {
		s, err = g.saves.Store().LoadBackup(slot)
	}
	if errors.Is(err, saves.ErrMissing) {
		return nil
	}
	var p progress
	if err == nil {
		err = json.Unmarshal(s.Payload, &p)
	}
	if err != nil {
		g.notice = "Your progress could not be read: " + err.Error()
		return nil
	}
	g.done.Open = min(max(p.Open, g.done.Open), len(g.done.Best))
	copy(g.done.Best, p.Best)
	if g.screen == title {
		g.show(title)
	}
	return nil
}

func (g *game) save() {
	if g.saves == nil {
		return
	}
	data, err := json.Marshal(progress{g.done.Open, slices.Clone(g.done.Best)})
	if err == nil {
		won := 0
		for _, v := range g.done.Best {
			won += min(v, 1)
		}
		meta := saves.Meta{Name: fmt.Sprintf("%d of %d levels", won, len(g.done.Best))}
		err = g.saves.Do(func(s *saves.Store) error { _, err := s.Save(slot, meta, data); return err }, g.saved)
	}
	if err != nil {
		g.saved(err)
	}
}

func (g *game) saved(err error) {
	if g.notice = ""; err != nil {
		g.notice = "Your progress could not be saved: " + err.Error()
	}
}

// begin starts a level.
func (g *game) begin(level int) error {
	p, err := rules.New(rules.Levels()[level])
	if err != nil {
		return err
	}
	g.level, g.play = level, p
	g.before.take(p)
	g.show(playing)
	return nil
}

func (g *game) start(level int) func() {
	return func() {
		if err := g.begin(level); err != nil {
			g.notice = err.Error()
		}
	}
}

func (g *game) to(s screen) func() { return func() { g.show(s) } }

func (g *game) show(s screen) {
	g.screen, g.chosen, g.menu = s, 0, nil
	sound := item{"Sound: on", nil}
	if g.quiet {
		sound.label = "Sound: off"
	}
	sound.run = func() {
		g.quiet = !g.quiet
		at := g.chosen
		g.show(s)
		g.chosen = at
	}
	switch s {
	case title:
		first := item{"Play", g.start(g.done.Open - 1)}
		if g.done.Open > 1 {
			first.label = "Continue"
		}
		g.play = nil
		g.menu = []item{first, {"Levels", g.to(levels)}, {"How to play", g.to(howTo)}, sound, {"Quit", func() { g.quit() }}}
	case levels:
		for i, l := range rules.Levels() {
			if i >= g.done.Open {
				g.menu = append(g.menu, item{label: fmt.Sprintf("%d  ?", i+1)})
				continue
			}
			label := fmt.Sprintf("%d  %s", i+1, l.Name)
			if best := g.done.Best[i]; best > 0 {
				label += "   " + clock(best)
			}
			g.menu = append(g.menu, item{label, g.start(i)})
		}
		g.menu = append(g.menu, item{"Back", g.to(title)})
	case howTo:
		g.menu = []item{{"Back", g.to(title)}}
	case paused:
		g.menu = []item{{"Go on", g.to(playing)}, {"Start again", g.start(g.level)}, sound, {"Leave", g.to(title)}}
	case cleared:
		g.menu = []item{{"Next level", g.start(g.level + 1)}, {"Play again", g.start(g.level)}, {"Leave", g.to(title)}}
	case finished:
		g.menu = []item{{"To the title", g.to(title)}}
	}
}

// step plays one tick.
func (g *game) step(in *core.InputSnapshot) {
	a := g.controls.Step(in, core.InputCapture{})
	pressed := func(name string) bool { return a.Pressed&g.controls.Action(name) != 0 }
	g.events, g.clicked = g.events[:0], false
	if g.play != nil {
		g.before.take(g.play)
	}
	// Who still walks when a menu opens must let go before it moves the choice.
	leaned := g.leaned
	g.leaned = a.MoveY > .5 || a.MoveY < -.5
	if g.screen != playing {
		g.steer(a.MoveY, g.leaned && !leaned, pressed("act") || pressed("choose"), pressed("back"))
		return
	}
	if pressed("back") || !in.Focused() {
		g.show(paused)
		return
	}
	g.play.Step(rules.Input{X: a.MoveX, Y: -a.MoveY, Hood: a.Down&g.controls.Action("act") != 0})
	g.events = append(g.events, g.play.Events...)
	g.tell(in.Tick())
	if g.play.Won {
		g.win()
	}
}

func (g *game) win() {
	best := &g.done.Best[g.level]
	g.record = *best == 0 || g.play.Ticks < *best
	if g.record {
		*best = g.play.Ticks
	}
	last := g.level == len(g.done.Best)-1
	if !last {
		g.done.Open = max(g.done.Open, g.level+2)
	}
	g.save()
	if last {
		g.show(finished)
	} else {
		g.show(cleared)
	}
}

// steer moves through a menu, by a line if the stick was just pushed.
func (g *game) steer(up float32, pushed, choose, back bool) {
	if pushed {
		by := 1
		if up > 0 {
			by = len(g.menu) - 1
		}
		g.chosen = (g.chosen + by) % len(g.menu)
		g.clicked = true
	}
	switch {
	case choose:
		if run := g.menu[g.chosen].run; run != nil {
			g.clicked = true
			run()
		}
	case back && g.screen == paused:
		g.show(playing)
	case back && g.screen != title:
		g.show(title)
	}
}

func clock(ticks int) string {
	s := ticks / rules.TickRate
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// seconds is how long the game has shown its present picture, for what
// flickers and floats.
func seconds(t core.FrameTime) float64 {
	return (time.Duration(t.Tick) * time.Second / rules.TickRate).Seconds() + float64(t.Alpha)/rules.TickRate
}
