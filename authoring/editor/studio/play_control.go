package studio

import (
	"errors"
	"image"
	"math"
	"slices"
	"strconv"
	"strings"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

const playMoreW = 22 // the arrow beside Play

func (e *studio) canPause() error {
	switch {
	case e.game.host != nil:
		return nil
	case e.play == nil || e.char.on:
		return errors.New("press Play first")
	case e.recording != nil:
		return errors.New("a recording cannot pause")
	}
	return nil
}

func (e *studio) canStep() error {
	if err := e.canPause(); err != nil {
		return err
	}
	if e.agentDriving() {
		return errors.New("stop sharing before stepping manually")
	}
	if !e.held {
		return errors.New("pause first")
	}
	return nil
}

func (e *studio) togglePause() {
	if err := e.canPause(); err != nil {
		e.fail(err)
		return
	}
	if e.agentDriving() {
		// A local pause always wins, even during an outstanding play.do.
		err := e.stopRuntimeMCP()
		e.hold(true)
		if err != nil {
			e.fail(err)
		}
		return
	}
	e.hold(!e.held)
}

// hold pauses what plays, or lets it go on.
func (e *studio) hold(on bool) {
	e.held = on
	if h := e.game.host; h != nil {
		h.Pause(on)
	} else {
		e.status = "Playing a copy    /    Changes are temporary"
		if on {
			e.status = "Paused    /    Step moves one frame"
		}
	}
	e.painted = image.Point{}
}

// stepPlay lets the paused game go on for one frame.
func (e *studio) stepPlay() {
	if err := e.canStep(); err != nil {
		e.fail(err)
		return
	}
	if h := e.game.host; h != nil {
		h.Step()
		return
	}
	e.held = false
	e.advance(1)
	e.held = e.play != nil
	if e.held {
		e.status = "Paused    /    Frame " + strconv.FormatUint(uint64(e.play.Tick), 10)
	}
	e.painted = image.Point{}
}

const (
	playControlW = 34
	playPauseW   = 108 // same width for Pause and Go on, in both languages
)

func (e *studio) playControlsWidth() int {
	if e.canPause() != nil {
		return 0
	}
	w := playPauseW + 2 + 3*(playControlW+2)
	if e.canRestart() == nil {
		w += playControlW + 2
	}
	if e.canShareRuntime() {
		w += runtimeButtonWidth + 2
	}
	return w
}

// Keep the playback controls in place when pausing, stepping or resuming.
func (e *studio) paintPlayButtons(p painter, stop image.Rectangle) int {
	w := e.playControlsWidth()
	if w == 0 {
		return stop.Min.X
	}
	x := stop.Min.X - 8
	rail := image.Rect(x-w+2, stop.Min.Y, x, stop.Max.Y)
	p.box(rail.Inset(-3), 8, theme.Coal, theme.Bevel)
	draw := func(icon, label string, width int, b button) {
		r := image.Rect(x-width, stop.Min.Y, x, stop.Max.Y)
		tint := uint32(theme.Bright)
		switch {
		case b.disabled:
			tint = theme.Quiet
		case b.selected:
			p.box(r, 5, theme.Selected, theme.Selected)
			tint = theme.Jade
		case p.over(r):
			p.box(r, 5, theme.Raised, theme.Bevel)
		case label != "":
			p.box(r, 5, theme.Steel, theme.Bevel)
		}
		if label != "" {
			p.content(r, action{label: label, icon: icon}, tint, true)
		} else {
			p.icon(icon, (r.Min.X+r.Max.X)/2, (r.Min.Y+r.Max.Y)/2, 16, tint)
		}
		p.register(r, b)
		x = r.Min.X - 2
	}
	key := func(s string) string {
		if e.game.host != nil {
			return ""
		} // The running game has the keyboard.
		return s
	}
	blocked := e.canStep()
	draw("step", "", playControlW, button{name: "Step one frame", shortcut: key("."), field: "play/step", disabled: blocked != nil, unavailable: blocked, do: e.stepPlay})
	name, icon := "Pause", "pause"
	if e.agentDriving() {
		name = "Pause and stop sharing"
	} else if e.held {
		name, icon = "Go on", "play"
	}
	label := name
	if e.agentDriving() {
		label = "Pause"
	}
	draw(icon, label, playPauseW, button{name: name, shortcut: key("Space"), field: "play/pause", selected: e.held, do: e.togglePause})
	if e.canRestart() == nil {
		restart := findCommand(commandTable, "play.restart")
		draw("refresh", "", playControlW, button{name: restart.label, shortcut: restart.key.String(), field: "play/restart", do: e.restartPlay})
	}
	return e.paintPlayMode(p, stop, x)
}

// paintPlayMore draws the arrow at the end of the Play button, and returns
// what is left for Play itself.
func (e *studio) paintPlayMore(p painter, r image.Rectangle) image.Rectangle {
	if e.viewIndex() >= 2 || e.program != nil {
		return r
	}
	b := image.Rect(r.Max.X-playMoreW, r.Min.Y, r.Max.X, r.Max.Y)
	p.button(b, action{primary: true}, button{name: "Ways to play", field: "play/more", do: func() {
		e.playMenu(image.Pt(b.Max.X-240, b.Max.Y+4))
	}})
	p.icon("chevron-down", (b.Min.X+b.Max.X)/2, (b.Min.Y+b.Max.Y)/2, 12, theme.OnOrange)
	r.Max.X = b.Min.X - 1
	return r
}

func (e *studio) playMenu(at image.Point) {
	list := e.commandList()
	var items []popupItem
	for _, it := range [][2]string{{"play.toggle", "play"}, {"play.view", "camera"}, {"play.keep", "check"}, {"play.watch", "eye"}, {"play.agent", "play"}, {"play.full", "selection"}, {"game.build", "screen"}} {
		c := findCommand(list, it[0])
		label := c.label
		if c.id == "play.toggle" {
			label = "Play from the start"
		}
		items = append(items, popupItem{action{icon: it[1], label: label, off: e.whyOff(c) != nil}, func() { e.runCommand(c) }})
	}
	e.showMenu("Play", at, items)
}

// playState belongs to Play and what is left of it.
type playState struct {
	from *starter    // where Play starts, while it starts from the view
	kept *playResult // what the last Play changed

	playing playView
}

// playToggled follows a Play that started or stopped.
func (e *studio) playToggled(changes *playResult) {
	e.playBegan()
	if e.play == nil {
		e.closeOver()
		e.dropKept()
		e.kept = changes
		return
	}
	e.dropKept()
	e.out.events = slices.DeleteFunc(e.out.events, func(p problem) bool { return p.key == "play" })
	// Play may have loaded a repaired file before the next disk check.
	if len(e.out.controllers) > 0 {
		e.out.live = slices.DeleteFunc(e.out.live, func(p problem) bool {
			return strings.HasSuffix(p.key, "/script") || strings.HasSuffix(p.key, "/script/transform")
		})
		e.out.pending = true
	}
}

// starter is what Play from here puts where the view stands.
type starter struct {
	id     uuid.UUID
	camera bool
}

func (e *studio) starter() (starter, error) {
	switch {
	case e.play != nil || e.game.host != nil:
		return starter{}, errors.New("stop Play first")
	case e.program != nil:
		return starter{}, errors.New("this scene comes from code")
	case e.layout != nil:
		return starter{}, errors.New("a room layout starts at its own player")
	case e.flat:
		for _, n := range e.nodes {
			if n.role == map2d.Player {
				return starter{id: n.id}, nil
			}
		}
		return starter{}, errors.New("add a player first")
	}
	st, camera := e.store(), starter{}
	for _, n := range e.nodes {
		obj, ok := st.Lookup(n.id)
		if !ok {
			continue
		}
		if st.Has(obj, physics.CharacterBodyComponentID) {
			return starter{id: n.id}, nil
		}
		if camera.id == (uuid.UUID{}) && st.Has(obj, gfx.CameraComponentID) {
			camera = starter{n.id, true}
		}
	}
	if camera.id == (uuid.UUID{}) {
		return starter{}, errors.New("add a player or a camera first")
	}
	return camera, nil
}

func (e *studio) canPlayHere() error {
	_, err := e.starter()
	return err
}

// playHere starts Play with the player where the view stands. Only the
// running copy knows about it.
func (e *studio) playHere() {
	s, err := e.starter()
	if err != nil {
		e.fail(err)
		return
	}
	e.from = &s
	e.execute(keyPlay, false)
	e.from = nil
}

// arrive puts the player of a fresh copy where the view stands.
func (e *studio) arrive(st world.Store) error {
	s := e.from
	if s == nil {
		return nil
	}
	obj, ok := st.Lookup(s.id)
	if !ok {
		return errors.New("the player is not in the scene")
	}
	tr, ok := st.Get(obj, world.TransformComponentID).(*world.Transform)
	if !ok {
		return errors.New("the player has no place")
	}
	pose, _ := world.WorldTransform(st, obj)
	switch {
	case e.flat:
		pose.Position[0], pose.Position[1] = e.view.focus[0], e.view.focus[1]
	case s.camera:
		pose.Position, pose.Rotation = e.view.stand(), e.view.rotation()
	default:
		// The view is where the eyes are, and the origin is at the feet.
		pose.Position = e.view.stand()
		if b, ok := st.Get(obj, physics.CharacterBodyComponentID).(*physics.CharacterBody); ok {
			pose.Position[1] -= (b.Height + 2*b.Radius) * .9
		}
		pose.Rotation = mgl32.QuatRotate(e.view.yaw, vec{0, 1, 0})
	}
	local := world.Transform{Position: pose.Position, Rotation: pose.Rotation, Scale: tr.Scale}
	if p, ok := st.Get(obj, world.ParentComponentID).(*world.Parent); ok {
		if up, ok := st.Lookup(p.Entity); ok {
			parent, _ := world.WorldTransform(st, up)
			var err error
			if local, _, err = world.KeepWorld(parent, pose); err != nil {
				return err
			}
			local.Scale = tr.Scale
		}
	}
	for _, v := range local.Position {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return errors.New("the player cannot stand there")
		}
	}
	*tr = local
	st.Touch()
	st.Propagate()
	return nil
}

// arrived finishes the start of Play in Studio.
func (e *studio) arrived() error {
	if e.play == nil || e.from == nil {
		return nil
	}
	err := e.arrive(e.play.Store())
	if err != nil {
		err = errors.Join(err, e.toggle())
	}
	return err
}

// gameWorld is the world that the Go preview starts with: the scene itself,
// or for Play from here a copy with the player moved. Call done after use.
func (e *studio) gameWorld() (w *core.World, done func(), err error) {
	if e.from == nil {
		return e.scene.Document.World(), func() {}, nil
	}
	w, err = e.scene.Play()
	if err != nil {
		return nil, nil, err
	}
	done = func() { _ = w.App().DestroyWorld(w) }
	st, _ := world.StoreOf(w)
	if err := e.arrive(st); err != nil {
		done()
		return nil, nil, err
	}
	return w, done, nil
}
