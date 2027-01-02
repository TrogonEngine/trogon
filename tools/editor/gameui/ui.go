package gameui

import (
	"errors"
	"io/fs"
	"path"
	"strings"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/screen/game"
)

// Config says what screens belong to and what their buttons do.
type Config struct {
	Files  fs.FS        // the project
	Folder string       // of the screens
	Look   *screen.Look // nil is that of the project
	Data   screen.Data  // of the game, which wins over the actions below
	Scenes []string
	// StartScene starts a scene, and the game's first one for "".
	StartScene func(name string)
	Quit       func()
	Fade       time.Duration
}

// UI shows screens over a game and takes input as events of the engine.
type UI struct {
	*game.UI
	shift bool
	menus []menuState
	held  map[platform.Key]game.Button // what each key was when it went down
}

// New makes the UI of a game. Names that nobody gives a value show as
// placeholders, and their buttons do nothing, as in Studio.
func New(c Config) (*UI, error) {
	if c.Files == nil {
		return nil, errors.New("gameui: no files")
	}
	look := c.Look
	if look == nil {
		var err error
		if look, err = Look(c.Files); err != nil {
			return nil, err
		}
	}
	files, err := fs.Sub(c.Files, path.Clean(c.Folder))
	if err != nil {
		return nil, err
	}
	u := &UI{held: map[platform.Key]game.Button{}}
	actions := map[string]func(){ActionResume: func() { u.CloseAll() }}
	if c.Quit != nil {
		actions[ActionQuit] = c.Quit
	}
	if c.StartScene != nil {
		actions[ActionPlay] = func() { u.CloseAll(); c.StartScene("") }
		for a, name := range SceneActions(c.Scenes) {
			actions[a] = func() { u.CloseAll(); c.StartScene(name) }
		}
	}
	for name, do := range c.Data.Actions {
		actions[name] = do
	}
	data := c.Data
	data.Actions, data.Preview = actions, true
	menu := ""
	if _, err := fs.Stat(files, "pause"+screen.Ext); err == nil {
		menu = "pause"
	}
	u.UI = game.New(game.Options{Options: screen.Options{Files: files, Look: look, Data: data}, Menu: menu, Fade: c.Fade})
	return u, nil
}

// ScreenName is what game.UI calls a file.
func ScreenName(file string) string { return strings.TrimSuffix(path.Base(file), screen.Ext) }

// The buttons of a gamepad as the W3C numbers them, by place, and the left
// stick pushed far as the engine's window reports it.
var pad = map[uint16]game.Button{
	0: game.Accept, 1: game.Back, 4: game.Previous, 5: game.Next, 9: game.Menu,
	12: game.Up, 13: game.Down, 14: game.Left, 15: game.Right,
	20: game.Up, 21: game.Down, 22: game.Left, 23: game.Right,
}

// PadButton is what a button of a gamepad means in a menu.
func PadButton(code uint16) (game.Button, bool) { b, ok := pad[code]; return b, ok }

var keyboard = map[platform.Key]game.Button{
	platform.KeyUp: game.Up, platform.KeyDown: game.Down, platform.KeyLeft: game.Left, platform.KeyRight: game.Right,
	platform.KeyEnter: game.Accept, platform.KeyNumpadEnter: game.Accept, platform.KeySpace: game.Accept, platform.KeyEscape: game.Back,
	platform.KeyTab: game.Next, platform.KeyBackspace: game.Erase, platform.KeyDelete: game.Delete, platform.KeyHome: game.Home, platform.KeyEnd: game.End,
}

// Input gives an event to the screens and reports whether they took it; the
// game should act on the others. Escape and Start open pause.screen, if the
// folder has one.
func (u *UI) Input(ev core.InputEvent) bool {
	u.rememberMenu()
	defer u.rememberMenu()
	down := ev.Kind == core.InputPress
	switch {
	case ev.Kind == core.InputReset || ev.Kind == core.InputFocus && ev.X == 0:
		u.releaseAll()
		return false // the game has to know too
	case ev.Kind == core.InputPointer:
		return u.Pointer(ev.X, ev.Y)
	case ev.Kind == core.InputScroll:
		return u.Scroll(ev.X, ev.Y)
	case ev.Kind == core.InputText:
		return u.Type(rune(ev.X))
	case ev.Kind != core.InputPress && ev.Kind != core.InputRelease:
		return false
	case ev.Device == core.DeviceMouse && ev.Code == platform.MouseLeft:
		return u.Click(down)
	case ev.Device == core.DeviceGamepad:
		if b, ok := pad[ev.Code]; ok {
			return u.Button(b, down)
		}
	case ev.Device == core.DeviceKeyboard:
		return u.key(ev.Code, down)
	}
	return u.Top() != ""
}

// releaseAll lets go of everything that is held. The window sends no releases
// after it has lost the focus.
func (u *UI) releaseAll() {
	u.shift = false
	clear(u.held)
	for b := range game.SelectAll + 1 {
		u.Button(b, false)
	}
	u.Click(false)
}

func (u *UI) key(code platform.Key, down bool) bool {
	open := u.Top() != ""
	switch code {
	case platform.KeyLeftShift, platform.KeyRightShift:
		u.shift = down
		return open
	}
	if was, ok := u.held[code]; ok && !down {
		delete(u.held, code)
		return u.Button(was, false)
	}
	b, ok := keyboard[code]
	_, typing := u.TextInput()
	switch {
	case !ok:
		return open
	case code == platform.KeySpace && typing:
		return true // it comes as a character
	case b == game.Next && u.shift:
		b = game.Previous
	case b == game.Back && !open:
		b = game.Menu
	case !open:
		return false // the arrows walk while no screen is open
	}
	if !down {
		return open // the game had it when it went down
	}
	u.held[code] = b
	return u.Button(b, true)
}
