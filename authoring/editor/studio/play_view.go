package studio

import (
	"errors"
	"image"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// playView is how Play looks and how fast it goes. It lasts until Studio
// closes, so that each Play is like the one before.
type playView struct {
	over  *overScreens // the screens on top, with Play over the scene
	icons bool         // the editor's icons and grid stay in Play
	full  bool         // the panels make room for the game
	slow  int          // one of playSpeeds
	debt  int          // ticks that slow motion has not used yet
	again bool         // the Go game starts again once the old one is gone
	still string
	watch []watched
}

// playSpeeds are the parts of full speed, by how many ticks make one.
var playSpeeds = []struct {
	part        int
	short, name string
}{{1, "1×", "full speed"}, {2, "½×", "half speed"}, {4, "¼×", "quarter speed"}}

func (e *studio) running() bool { return e.play != nil || e.game.host != nil }

// bare reports whether the view shows only what the game would.
func (e *studio) bare() bool {
	return e.play != nil && !e.playing.icons && !e.char.on
}

func (e *studio) togglePlayIcons() {
	v := &e.playing
	v.icons = !v.icons
	e.status = "Play hides the icons and the grid"
	if v.icons {
		e.status = "Play shows the icons and the grid"
	}
	e.redraw()
}

// clean takes the grid and the boxes that stand for objects without a mesh
// out of the picture. The next sync outside Play brings them back.
func (v *viewport) clean(s *session, st world.Store) {
	v.cleanGrid(s, st)
	if s.play == nil || !v.hidePlayIcons {
		return
	}
	for i, n := range s.nodes {
		if n.mesh.Mesh == (uuid.UUID{}) && n.tint == 0 {
			st.Get(v.cubes[i], gfx.MeshInstanceComponentID).(*gfx.MeshInstance).Mesh = uuid.UUID{}
		}
	}
}

func (v *viewport) cleanGrid(s *session, st world.Store) {
	if s.play == nil || !v.hidePlayIcons {
		return
	}
	for _, g := range v.grid {
		st.Get(g, gfx.MeshInstanceComponentID).(*gfx.MeshInstance).Mesh = uuid.UUID{}
	}
}

// fullPlay reports whether the game has the whole window, but for the bar
// with Stop and the status line.
func (e *studio) fullPlay() bool {
	return e.playing.full && e.running() && !e.char.on && !e.design.on && e.recording == nil && !e.logicCanvas()
}

func (e *studio) canPlayFull() error {
	if e.char.on || e.design.on {
		return errors.New("only for scenes")
	}
	return nil
}

func (e *studio) togglePlayFull() {
	v := &e.playing
	v.full = !v.full
	if e.game.host == nil { // the game's own line stays
		e.status = "Play leaves the panels open"
		if v.full {
			e.status = "Play takes the whole window"
		}
	}
	e.leaveControls()
	e.redraw()
}

func (e *studio) canSlow() error {
	if e.char.on || e.design.on {
		return errors.New("only for scenes")
	}
	if e.recording != nil {
		return errors.New("a recording runs at full speed")
	}
	return nil
}

// nextSpeed goes to the next of playSpeeds.
func (e *studio) nextSpeed() {
	if err := e.canSlow(); err != nil {
		e.fail(err)
		return
	}
	v := &e.playing
	v.slow, v.debt = (v.slow+1)%len(playSpeeds), 0
	if h := e.game.host; h != nil {
		h.Slow(playSpeeds[v.slow].part)
	} else {
		e.status = "Play runs at " + playSpeeds[v.slow].name
	}
	e.painted = image.Point{}
}

// slowed is how many of the frame's ticks the running copy gets. What is left
// over waits for the next frame, so half speed is exactly half.
func (e *studio) slowed(ticks int) int {
	v := &e.playing
	if e.play == nil || e.recording != nil || e.char.on || e.held {
		return ticks
	}
	v.debt += ticks
	part := playSpeeds[v.slow].part
	ticks = v.debt / part
	v.debt %= part
	return ticks
}

func (e *studio) canRestart() error {
	switch {
	case !e.running() || e.char.on || e.design.on:
		return errors.New("press Play first")
	case e.recording != nil:
		return errors.New("finish the recording first")
	}
	return nil
}

// restartPlay stops and starts again from the beginning.
func (e *studio) restartPlay() {
	if err := e.canRestart(); err != nil {
		e.fail(err)
		return
	}
	if e.game.host != nil {
		e.stopGame()
		e.playing.again = true // pollGame goes on when the old game is gone
		e.status = "Starting again…"
		return
	}
	over := e.playing.over != nil
	e.execute(keyPlay, false)
	if e.play != nil {
		return // it did not stop, and said why
	}
	if over {
		e.playOver() // Stop closed the screens
	} else {
		e.execute(keyPlay, false)
	}
	if e.play != nil && e.playing.still == "" {
		e.status = "Started again    /    Changes are temporary"
	}
}

// playAgain starts the Go game that restartPlay stopped.
func (e *studio) playAgain() {
	if !e.playing.again || e.game.stopping != nil {
		return
	}
	e.playing.again = false
	if e.game.host == nil && e.play == nil {
		e.execute(keyPlay, false)
	}
}

// restartKey takes the key of Restart while the Go game has the keyboard.
func (e *studio) restartKey(key platform.Key) bool {
	c := findCommand(e.commandList(), "play.restart")
	if c == nil || c.key != (chord{key: key, ctrl: e.game.heldCtrl, shift: e.game.heldShift}) {
		return false
	}
	e.restartPlay()
	return true
}

// playBegan prepares what belongs to one Play.
func (e *studio) playBegan() {
	v := &e.playing
	v.debt, v.still = 0, ""
	if e.play == nil {
		return
	}
	if v.still = e.whyStill(); v.still != "" {
		e.status = "Playing a copy    /    Nothing moves in this scene"
	}
}

// whyStill says why nothing will move in the running copy, or nothing if
// something can.
func (e *studio) whyStill() string {
	if e.playing.over != nil || e.script != nil || e.route != nil || e.walk != nil || e.program != nil || e.char.on || e.design.on || e.play.Scripts != nil {
		return ""
	}
	st, body := e.play.Store(), false
	for i := range st.Len() {
		obj := st.At(i)
		if g, ok := st.Get(obj, gameplay.GraphComponentID).(*gameplay.Graph); ok && g.Nodes.Len() > 0 {
			return ""
		}
		body = body || st.Has(obj, physics.RigidBodyComponentID) || st.Has(obj, physics.CharacterBodyComponentID)
	}
	switch {
	case body && !e.flat:
		return "" // Play simulates the physics of a 3D scene
	case body:
		return "In the 2D view, players and bodies move only in your game program. Choose the program in Project settings."
	case e.flat:
		return "Add a player with Ctrl+P, or give an object a gameplay graph."
	}
	return "Add a player, a body or a gameplay graph. Your game program can move things too: choose it in Project settings."
}

// paintPlayCards draws what Play has to say in the corner of the view.
func (e *studio) paintPlayCards(p painter) {
	if e.play == nil || e.logicCanvas() || e.char.on || e.design.on {
		return
	}
	bottom := e.viewRect(p.size).Max.Y - 12
	if why := e.playing.still; why != "" {
		c := card{title: "Nothing moves here", text: why, field: "play/still", close: func() { e.playing.still = "" }}
		if e.canChooseProgram() {
			c.label, c.do = "Choose a program", func() {
				e.execute(keyPlay, false)
				if e.play == nil {
					e.showStartup()
				}
			}
		}
		bottom = e.paintCard(p, bottom, c) - 8
	}
	e.paintWatch(p, bottom)
}

// canChooseProgram reports whether the project settings can name a program.
func (e *studio) canChooseProgram() bool { return e.shared != nil && e.game.dir == "" }

const cardW = 320

// card is a small notice in the lower right corner of the view.
type card struct {
	title, text  string
	field, label string
	do, close    func()
}

// paintCard draws c with its lower edge at bottom, and returns where it
// begins. Without room it draws nothing.
func (e *studio) paintCard(p painter, bottom int, c card) int {
	view := e.viewRect(p.size)
	w := min(cardW, view.Dx()-24)
	if w < 180 {
		return bottom
	}
	const step, margin = 17, 14
	lines := p.wrap(c.text, w-2*margin)
	h := 8 + 24 + step*len(lines) + margin
	if c.label != "" {
		h += ctlH + 8
	}
	if bottom-h < view.Min.Y+12 {
		return bottom
	}
	r := image.Rect(view.Max.X-12-w, bottom-h, view.Max.X-12, bottom)
	e.cardBox(p, r)
	x0, x1, y := r.Min.X+margin, r.Max.X-margin, r.Min.Y+8
	p.text(image.Rect(x0, y, x1-24, y+24), c.title, theme.Body, theme.Bright, true)
	if c.close != nil {
		p.iconButton(image.Rect(x1-20, y-1, x1+6, y+25), "close", 13, button{name: "Close: " + c.title, field: c.field + "/close", do: func() { c.close(); e.painted = image.Point{} }})
	}
	y += 25
	for _, l := range lines {
		p.text(image.Rect(x0, y, x1, y+step), l, theme.Small, theme.Soft, false)
		y += step
	}
	if c.label != "" {
		bw := p.width(c.label, theme.Body, true) + 26
		p.button(image.Rect(x1-bw, y+8, x1, y+8+ctlH), action{label: c.label, primary: true}, button{field: c.field + "/do", do: c.do})
	}
	// The card keeps presses from the scene behind it.
	p.register(r, button{name: c.title + ". " + c.text, role: "listitem", field: c.field + "/card", disabled: true})
	return r.Min.Y
}

func (e *studio) cardBox(p painter, r image.Rectangle) {
	if e.gpu != nil {
		e.gpu.top = len(e.gpu.ops) // over the letters of the handles
	}
	p.box(r.Inset(-1), 8, theme.Edge, theme.Edge)
	p.box(r, 7, theme.Rail, theme.Bevel)
}

const runtimeButtonWidth = 62

// paintPlayMode draws the controls left of Pause and returns the free edge.
func (e *studio) paintPlayMode(p painter, stop image.Rectangle, x int) int {
	v := &e.playing
	draw := func(w int, on bool, b button) image.Rectangle {
		r := image.Rect(x-w, stop.Min.Y, x, stop.Max.Y)
		if on || p.over(r) {
			p.box(r, 5, theme.Raised, theme.Bevel)
		}
		b.selected = on
		p.register(r, b)
		x = r.Min.X - 2
		return r
	}
	s := playSpeeds[v.slow]
	r := draw(playControlW, v.slow != 0, button{name: "Speed: " + s.name, field: "play/speed", tip: "Slow motion\nFull, half or quarter speed.", do: e.nextSpeed})
	p.put(r, s.short, theme.Small, theme.Bright, true, alignMid)
	name := "Use the whole window"
	if v.full {
		name = "Show the panels again"
	}
	r = draw(playControlW, v.full, button{name: name, field: "play/full", do: e.togglePlayFull})
	p.icon("selection", (r.Min.X+r.Max.X)/2, (r.Min.Y+r.Max.Y)/2, 16, theme.Bright)
	if e.canShareRuntime() {
		on := e.runtimeMCP != nil
		label, color := "MCP", uint32(theme.Bright)
		if on {
			label, color = "MCP ON", theme.Orange
			if e.agentDriving() {
				label = "AGENT"
			}
		}
		r = draw(runtimeButtonWidth, on, button{name: "Live runtime", field: "play/mcp", do: e.openRuntimeMCP})
		p.put(r, label, theme.Small, color, true, alignMid)
	}
	return x
}

func playViewCommands() []command {
	return []command{
		{id: "play.agent", label: "Agent playtest", group: "Play", where: inScene, run: (*studio).openAgentPlaytest, off: (*studio).canAgentPlaytest},
		{id: "play.restart", label: "Restart Play", group: "Play", key: chord{key: platform.KeyR, ctrl: true, shift: true}, where: inScene, run: (*studio).restartPlay, off: (*studio).canRestart},
		{id: "play.speed", label: "Slow motion: full, half or quarter speed", group: "Play", where: inScene, run: (*studio).nextSpeed, off: (*studio).canSlow},
		{id: "play.full", label: "Play in the whole window", group: "Play", where: inScene, run: (*studio).togglePlayFull, off: (*studio).canPlayFull},
		{id: "play.watch", label: "Watch values in Play", group: "Play", where: inScene, run: (*studio).watchSheet, off: (*studio).canWatch},
		{id: "view.playicons", label: "Show or hide icons and grid in Play", group: "View", where: inScene, run: (*studio).togglePlayIcons},
	}
}

// valueText is a value as the watch list shows it.
func valueText(f core.FieldSchema, v core.Value) string {
	if names := strings.Split(f.Enum, "|"); f.Enum != "" && v.Kind() == core.KindUint && v.Uint() < uint64(len(names)) {
		return choiceLabel(names[v.Uint()])
	}
	return shortValue(f, v)
}

// playMode fits the name in the gap left by the actual controls.
func (p painter) playMode(mode string, width int) string {
	for _, s := range []string{mode, strings.Fields(mode)[0]} {
		if p.width(s, theme.Small, true) <= width {
			return s
		}
	}
	return ""
}

// stopButton is as short as a narrow window needs it, so that the buttons
// beside it stay clear of the view tabs.
func (e *studio) stopButton(w, edge, mid int) (image.Rectangle, action) {
	a, width := action{icon: "stop", label: "Stop", key: functionKey(e.options().PlayKey), primary: true}, 108
	if w < 1180 {
		a.icon, a.key, width = "", "", 62
	}
	return image.Rect(edge-width, mid-17, edge, mid+17), a
}
