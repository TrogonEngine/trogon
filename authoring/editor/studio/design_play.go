package studio

import (
	"errors"
	"fmt"
	"image"
	"path"
	"path/filepath"
	"strings"
	"testing/fstest"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/gameui"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/screen/game"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
	"github.com/trogonengine/trogon/presentation/ui/theme/material3"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Play in the UI Design view. The screen works as in a game made in Studio:
// its buttons open other screens, go back and start scenes, and the keys and
// a gamepad move between the controls.

// liveScreen is a running screen under another one.
type liveScreen struct {
	s    *surface
	name string
}

func (d *design) stopPlay() error {
	if d.live == nil {
		return nil
	}
	d.live.Close()
	for _, l := range d.below {
		l.s.Close()
	}
	p := d.game
	d.live, d.game, d.below, d.then, d.aim = nil, nil, nil, nil, focusAim{}
	d.held, d.button = 0, false
	d.editor.RequestRedraw()
	return p.close()
}

// playDesign shows the screen with working controls, or stops it.
func (e *studio) playDesign() error {
	d := &e.design
	if d.live != nil {
		e.status = "Stopped"
		return d.stopPlay()
	}
	if err := d.s.Err(); err != nil {
		return fmt.Errorf("fix the screen before Play: %w", err)
	}
	var play *ScreenPlay
	if d.start != nil {
		var err error
		play, err = d.start(filepath.ToSlash(d.s.Path()))
		if err != nil {
			return errors.Join(err, play.close())
		}
	}
	o := d.s.Options()
	status := "Playing with game data    /    Controls run game actions"
	if play != nil {
		data := play.Data
		data.Preview = false
		if data.Text == nil {
			data.Text = o.Data.Text
		}
		o.Data = data
	} else {
		data, typed, err := e.sampleData(filepath.ToSlash(d.s.Path()), d.s.File())
		if err != nil {
			return err
		}
		o.Data = data
		status = "Playing the screen    /    Its buttons work, without the program behind it"
		if typed {
			status = "Playing with sample data    /    Actions stay in this preview"
		}
	}
	if err := e.showLive(filepath.ToSlash(d.s.Path()), o); err != nil {
		return errors.Join(err, play.close())
	}
	d.game, e.status = play, status
	return nil
}

// draftFiles are those of the project, with the open screen as it is now.
func (e *studio) draftFiles(o screen.Options) playFiles {
	s := e.design.s
	return playFiles{o.Files, fstest.MapFS{s.Name(): {Data: []byte(s.Text())}}}
}

// showLive makes name the running screen.
func (e *studio) showLive(name string, o screen.Options) error {
	d := &e.design
	// A view of its own: what happens in it does not change the editor's.
	o.Files = e.draftFiles(d.s.Options())
	v := screen.Open(path.Base(name), o)
	if err := v.Err(); err != nil {
		return err
	}
	s := newSurface(v, host{e: e}, material3.NewDark(widget.Hex(0x6750A4)))
	s.App.Window().FocusManager().SetDirectionalNavigation(true)
	if d.live != nil {
		d.below = append(d.below, liveScreen{d.live, d.name})
	}
	d.live, d.name = s, name
	d.held, d.button, d.aim = 0, false, focusAim{fresh: true, on: d.aim.on}
	return nil
}

// sampleData gives a screen the values of its preview file and does what its
// buttons say.
func (e *studio) sampleData(name string, f *screen.File) (screen.Data, bool, error) {
	do := func(action string) { e.design.then = append(e.design.then, func() { e.screenAction(action) }) }
	data, typed, err := e.design.s.PlayDataOf(filepath.FromSlash(name), do)
	if err != nil {
		return data, typed, err
	}
	actions := map[string]func(){}
	for a, fn := range data.Actions {
		actions[a] = fn
	}
	if f != nil {
		f.Root.Walk(func(n *screen.Node) bool {
			for _, it := range n.Items {
				if it.Name == "action" && it.Value.Kind == screen.Name && actions[it.Value.Text] == nil {
					actions[it.Value.Text] = func() { do(it.Value.Text) }
				}
			}
			return true
		})
	}
	data.Actions = actions
	return data, typed, nil
}

// runLive does what the buttons of the running screen asked for. They must
// not close their own window while it handles the event.
func (e *studio) runLive() {
	for e.design.live != nil && len(e.design.then) > 0 {
		do := e.design.then[0]
		e.design.then = e.design.then[1:]
		do()
		e.redraw()
	}
}

func (e *studio) screenAction(action string) {
	d := &e.design
	leave := func(say string) {
		if err := d.stopPlay(); err != nil {
			e.fail(err)
			return
		}
		e.status = say
	}
	file, opens := strings.CutPrefix(action, gameui.OpenPrefix)
	switch {
	case action == gameui.ActionBack:
		if err := e.liveBack(); err != nil {
			e.fail(err)
		}
	case action == gameui.ActionResume:
		leave("Stopped    /    The screens close here and the game goes on")
	case action == gameui.ActionQuit:
		leave("Stopped    /    The game quits here")
	case opens:
		if err := e.openLive(path.Join(path.Dir(d.name), file+screen.Ext)); err != nil {
			e.fail(fmt.Errorf("%s does not open: %w", file, err))
		}
	case action == gameui.ActionPlay || strings.HasPrefix(action, gameui.ScenePrefix):
		scene, err := e.actionScene(action)
		if err != nil {
			e.fail(err)
			return
		}
		leave("")
		e.playScene(scene)
	default:
		e.status = "Your program gets    /    " + action
	}
}

// openLive runs another screen over the one that runs.
func (e *studio) openLive(name string) error {
	o := e.design.s.Options()
	data, err := e.draftFiles(o).read(path.Base(name))
	if err != nil {
		return err
	}
	f, err := screen.Parse(path.Base(name), string(data))
	if err != nil {
		return err
	}
	if o.Data, _, err = e.sampleData(name, f); err != nil {
		return err
	}
	if err := e.showLive(name, o); err != nil {
		return err
	}
	e.status = "Playing    /    " + gameui.ScreenName(name)
	return nil
}

// liveBack closes the running screen, and Play with the last one.
func (e *studio) liveBack() error {
	d := &e.design
	if len(d.below) == 0 {
		e.status = "Stopped"
		return d.stopPlay()
	}
	d.live.Close()
	last := d.below[len(d.below)-1]
	d.below = d.below[:len(d.below)-1]
	d.live, d.name = last.s, last.name
	d.held, d.button, d.aim = 0, false, focusAim{on: d.aim.on}
	d.live.RequestRedraw()
	e.status = "Playing    /    " + gameui.ScreenName(d.name)
	return nil
}

// actionScene is the scene that an action of a button starts.
func (e *studio) actionScene(action string) (string, error) {
	scenes, _, err := project.SceneFiles(e.root)
	if err != nil {
		return "", err
	}
	if action == gameui.ActionPlay {
		if e.shared != nil && len(e.shared.Values.Startup.Scenes) > 0 {
			return e.shared.Values.Startup.Scenes[0], nil
		}
		if len(scenes) == 0 {
			return "", errors.New("the project has no scene to start")
		}
		return scenes[0], nil
	}
	if name := gameui.SceneActions(scenes)[action]; name != "" {
		return name, nil
	}
	return "", fmt.Errorf("no scene goes with %s", action)
}

// playScene opens a scene and starts Play in it.
func (e *studio) playScene(name string) {
	if err := e.openScene(name); err != nil {
		e.fail(err)
		e.redraw()
		return
	}
	e.execute(keyPlay, false)
}

// Gamepads.

var padKeys = map[game.Button]platform.Key{
	game.Up: platform.KeyUp, game.Down: platform.KeyDown, game.Left: platform.KeyLeft, game.Right: platform.KeyRight,
	game.Accept: platform.KeyEnter, game.Next: platform.KeyTab, game.Previous: platform.KeyTab,
}

// padInput gives what a gamepad does to that which plays. Studio itself does
// not listen to gamepads.
func (e *studio) padInput(ev core.InputEvent) {
	d := &e.design
	switch {
	case e.game.host != nil:
		e.game.host.Input(ev)
	case e.playing.over != nil && e.play != nil:
		e.playing.over.ui.Input(ev)
	case d.live == nil:
	case ev.Kind == core.InputPress && (!d.on || e.panelOpen || e.closing != nil || e.sheet != nil):
		// Something of Studio lies over the screen.
	default:
		e.padEvent(ev)
	}
}

// plugPads tells a game that starts which gamepads are there.
func (e *studio) plugPads() {
	if e.win == nil || e.game.host == nil {
		return
	}
	for _, p := range e.win.Gamepads() {
		e.game.host.Input(core.InputEvent{Kind: core.InputConnect, Device: core.DeviceGamepad, Pad: uint8(p.Pad), X: float32(p.Family)})
	}
}

func (e *studio) padEvent(ev core.InputEvent) {
	d := &e.design
	b, ok := gameui.PadButton(ev.Code)
	if !ok || ev.Kind != core.InputPress && ev.Kind != core.InputRelease {
		return
	}
	down := ev.Kind == core.InputPress
	switch b {
	case game.Back, game.Menu:
		if down {
			if err := e.liveBack(); err != nil {
				e.fail(err)
			}
			e.redraw()
		}
		return
	}
	key, was := padKeys[b], d.mods
	if b == game.Previous {
		d.mods = event.ModShift
	}
	if down {
		d.press(event.KeyPress, key)
		if b != game.Accept {
			d.held, d.repeat = key, time.Now().Add(400*time.Millisecond)
		}
	} else {
		if d.held == key {
			d.held = 0
		}
		d.press(event.KeyRelease, key)
	}
	d.mods = was
	d.live.RequestRedraw()
	e.runLive()
}

// focusAim marks where the arrows go from the control that has the focus.
type focusAim struct {
	fresh bool // the first control still has to get the focus
	on    bool // the keys or a gamepad were used last
	at    widget.Focusable
	size  image.Rectangle
	to    [4]widget.Focusable // up, down, left, right
}

func (a *focusAim) hide(e *studio) {
	if a.on {
		a.on = false
		e.painted = image.Point{}
	}
}

// start gives the first control the focus, once the controls have a place.
func (a *focusAim) start(s *surface) {
	if a.fresh {
		a.fresh = false
		s.App.Window().FocusManager().Next()
		s.RequestRedraw()
	}
}

// follow looks again when the focus has moved.
func (a *focusAim) follow(e *studio) {
	s := e.design.live
	if s == nil || !a.on || a.fresh {
		return
	}
	m := s.App.Window().FocusManager()
	now := m.Focused()
	if now == a.at && s.at == a.size {
		return
	}
	a.at, a.size, a.to = now, s.at, [4]widget.Focusable{}
	e.painted = image.Point{}
	if now == nil {
		return
	}
	for i, move := range []func() bool{func() bool { return m.Move(1) }, func() bool { return m.Move(2) }, func() bool { return m.Move(3) }, func() bool { return m.Move(4) }} {
		if move() {
			if f := m.Focused(); f != now {
				a.to[i] = f
			}
			m.Focus(now)
		}
	}
	s.RequestRedraw()
}

func (a *focusAim) paint(p painter, s *surface) {
	if !a.on || a.at == nil {
		return
	}
	seen := map[widget.Focusable]int{}
	for i, f := range a.to {
		w, ok := f.(widget.Widget)
		if !ok {
			continue
		}
		r, ok := s.widgetBounds(w)
		if !ok || !r.Overlaps(s.at) {
			continue
		}
		// It stands on the edge where the focus comes in.
		at := [4]image.Point{{(r.Min.X + r.Max.X) / 2, r.Max.Y}, {(r.Min.X + r.Max.X) / 2, r.Min.Y}, {r.Max.X, (r.Min.Y + r.Max.Y) / 2}, {r.Min.X, (r.Min.Y + r.Max.Y) / 2}}[i]
		at.X += 22 * seen[f] // two arrows may lead to the same one
		seen[f]++
		box := image.Rect(at.X-9, at.Y-9, at.X+9, at.Y+9)
		p.box(box, 9, theme.Jade, theme.Coal)
		p.put(box, []string{"↑", "↓", "←", "→"}[i], theme.Small, theme.Coal, true, alignMid)
	}
}
