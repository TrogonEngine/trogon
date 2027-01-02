package studio

import (
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/design/uiscreen/desk"
	"github.com/trogonengine/trogon/authoring/editor/gameui"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

const menuScreen = `Stack {
    Column {
        id: menu
        anchor: center
        width: 280
        gap: 12
        Text { id: title; text: "My game"; style: title }
        Button { id: start; text: "Start"; action: game.play; width: fill }
        Button { id: options; text: "Options"; action: open.options; width: fill }
        Button { id: shop; text: "Shop"; action: shop.open; width: fill }
        Image { id: logo; source: "logo.png"; width: 40; height: 40 }
    }
}
`

func write(t *testing.T, root, name, text string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func plainPicture(t *testing.T, root, name string, c color.RGBA, size image.Point) {
	t.Helper()
	write(t, root, name, "")
	img := image.NewRGBA(image.Rectangle{Max: size})
	for i := range size.X * size.Y {
		img.SetRGBA(i%size.X, i/size.X, c)
	}
	f, err := os.Create(filepath.Join(root, filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func menuStudio(t *testing.T) layoutAuthor {
	t.Helper()
	root := t.TempDir()
	write(t, root, "ui/settings.screen", menuScreen)
	write(t, root, "ui/options.screen", `Stack { Column { anchor: center; width: 200; Button { id: back; text: "Back"; action: back }; Slider { id: music; value: 0.5 } } }`+"\n")
	plainPicture(t, root, "ui/logo.png", color.RGBA{255, 0, 0, 255}, image.Pt(40, 40))
	plainPicture(t, root, "art/ship.png", color.RGBA{0, 255, 0, 255}, image.Pt(400, 100))
	a, _, err := designStudio(t, root, false)
	if err != nil {
		t.Fatal(err)
	}
	a.s.paint(a.size)
	a.key(keyCanvas)
	a.step(0)
	return a
}

func (a layoutAuthor) text(text string) {
	for _, r := range text {
		a.send(image.Pt(640, 400), core.InputEvent{Kind: core.InputText, X: float32(r)})
	}
}

func (a layoutAuthor) press(name string) {
	a.t.Helper()
	a.s.paint(a.size)
	for _, b := range a.s.buttons {
		if b.name == name {
			a.click(center(b.bounds))
			return
		}
	}
	a.t.Fatalf("no button %q", name)
}

func TestPickAction(t *testing.T) {
	a := menuStudio(t)
	got := "?"
	ask := func(now string) {
		a.s.choosePick(desk.Pick{Kind: desk.PickAction, Prop: "action", Value: now, Set: func(v string) error { got = v; return nil }}, image.Pt(900, 200))
		a.s.paint(a.size)
	}
	ask("game.play")
	want := map[string]bool{"Nothing": true, "Go back": true, "Open options": true, "Start marker": true, "shop.open": true, "Quit the game": true}
	for _, it := range a.s.menu.body.(*listBox).items {
		delete(want, it.label)
		if it.on != (it.label == "Start the game") {
			t.Error(it.label, it.on)
		}
	}
	if len(want) > 0 {
		t.Fatal("missing", want)
	}
	// The keys go to the list and not to the canvas.
	before := a.s.design.s.Text()
	a.text("option")
	a.key(platform.KeyEnter)
	if got != "open.options" || a.s.menu != nil || a.s.design.s.Text() != before {
		t.Fatal(got, a.s.menu != nil)
	}
	ask("")
	a.text("bank.rob")
	a.key(platform.KeyEnter)
	if got != "bank.rob" {
		t.Fatal(got)
	}
	ask("")
	a.press("Nothing")
	if got != "" {
		t.Fatal(got)
	}
}

func TestPickPicture(t *testing.T) {
	a := menuStudio(t)
	got := ""
	ask := func() *picturePicker {
		a.s.choosePick(desk.Pick{Kind: desk.PickPicture, Prop: "source", Value: "logo.png", Set: func(v string) error { got = v; return nil }}, image.Pt(900, 200))
		b := a.s.menu.body.(*picturePicker)
		for b.drawn != nil {
			b.poll(a.s)
			time.Sleep(time.Millisecond)
		}
		a.s.paint(a.size)
		return b
	}
	b := ask()
	if len(b.files) != 2 || b.files[0] != "ui/logo.png" || b.thumbs["ui/logo.png"] == nil || b.thumbs["art/ship.png"].Rect.Dx() > 2*pictureCell {
		t.Fatal(b.files, b.thumbs)
	}
	a.press("logo.png")
	if got != "logo.png" {
		t.Fatal(got)
	}
	for range 2 { // the second time it is there already
		ask()
		a.text("ship")
		a.key(platform.KeyEnter)
		if got != "ship.png" {
			t.Fatal(got, a.s.status)
		}
	}
	entries, err := os.ReadDir(filepath.Join(a.s.root, "ui"))
	if err != nil || len(entries) != 5 { // with the .journal of the open screen
		names := []string{}
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Log(names, err)
	}
	plainPicture(t, a.s.root, "ui/ship.png", color.RGBA{0, 0, 255, 255}, image.Pt(8, 8))
	ask()
	a.text("art ship")
	a.key(platform.KeyEnter)
	if got != "ship-2.png" {
		t.Fatal("must not write over another picture", got)
	}
}

func TestTheme(t *testing.T) {
	a := menuStudio(t)
	s := a.s
	fill := func(text string) {
		t.Helper()
		fillSheet(t, s, text)
		if s.sheet == nil {
			t.Fatal("closed", s.status)
		}
		if s.sheet.problem != "" {
			t.Fatal(s.sheet.problem)
		}
	}
	s.openTheme()
	clickField(t, s, "sheet/theme/Name your first colour")
	fill("gold")
	clickField(t, s, "sheet/themecolour/Yellow")
	th, err := s.theme()
	if err != nil || th.Colors["gold"] != "#FFC83D" {
		t.Fatal(th, err)
	}
	if c := s.design.s.Options().Look.Colors["gold"]; inkOf(c) != 0xFFC83D {
		t.Fatal("the open screen does not know it", c)
	}
	s.askThemeName(true)
	fill("damage")
	clickField(t, s, "sheet/textstyle/Bold")
	clickField(t, s, "sheet/textstyle/Size")
	fill("31")
	clickField(t, s, "sheet/textstyle/Colour")
	clickField(t, s, "sheet/stylecolour/gold")
	if th, _ = s.theme(); th.Texts["damage"] != (gameui.TextStyle{Size: 31, Bold: true, Color: "gold"}) {
		t.Fatal(th)
	}
	// A name in use stays.
	s.openTheme()
	clickField(t, s, "sheet/theme/colour/gold/trash")
	if th, _ = s.theme(); th.Colors["gold"] == "" || !strings.Contains(s.sheet.problem, "damage") {
		t.Fatal("deleted", s.sheet.problem)
	}
	clickField(t, s, "sheet/theme/text/damage/trash")
	clickField(t, s, "sheet/theme/colour/gold/trash")
	if th, _ = s.theme(); len(th.Colors)+len(th.Texts) != 0 {
		t.Fatal(th, s.sheet.problem)
	}
	// Studio does not write over a file that it cannot read.
	write(t, s.root, gameui.ThemeFile, "{oops")
	if err := s.setTheme(func(*gameui.Theme) {}); err == nil {
		t.Fatal("wrote over it")
	}
}

func TestMakePart(t *testing.T) {
	a := menuStudio(t)
	a.click(a.middle("start"))
	a.s.askPart()
	fillSheet(t, a.s, "small")
	if a.s.sheet == nil || a.s.sheet.problem == "" {
		t.Fatal("took a bad name")
	}
	fillSheet(t, a.s, "StartButton")
	if a.s.sheet != nil {
		t.Fatal(a.s.sheet.problem)
	}
	data, err := os.ReadFile(filepath.Join(a.s.root, "ui", "StartButton.screen"))
	if err != nil || !strings.Contains(string(data), "game.play") || !strings.Contains(a.s.design.s.Text(), "StartButton {") {
		t.Fatal(err, string(data), a.s.design.s.Text())
	}
}

func TestPlayScreens(t *testing.T) {
	a := menuStudio(t)
	s, d := a.s, &a.s.design
	a.key(keyPlay)
	a.step(0)
	if d.live == nil {
		t.Fatal(s.status)
	}
	focused := func() string {
		w, _ := d.live.App.Window().FocusManager().Focused().(widget.Widget)
		if v, ok := d.live.App.Window().Root().(interface{ ID(widget.Widget) string }); ok {
			return v.ID(w)
		}
		r, _ := d.live.widgetBounds(w)
		return r.String()
	}
	first := focused()
	a.key(platform.KeyDown)
	if !d.aim.on || focused() == first {
		t.Fatal("the arrows do not move the focus", first)
	}
	a.step(0)
	if d.aim.to[0] == nil || d.aim.to[1] == nil {
		t.Fatal("no marks", d.aim.to)
	}
	a.key(platform.KeyEnter) // Options
	a.step(0)
	if d.live == nil || d.name != "ui/options.screen" || len(d.below) != 1 {
		t.Fatal(d.name, s.status)
	}
	a.key(platform.KeyEscape)
	if d.live == nil || d.name != "ui/settings.screen" {
		t.Fatal("back", d.name, s.status)
	}
	a.key(platform.KeyDown, platform.KeyEnter)
	if d.live == nil || !strings.Contains(s.status, "shop.open") {
		t.Fatal(s.status)
	}
	// A gamepad does the same, but not under a panel of Studio.
	s.panelOpen = true
	s.padInput(core.InputEvent{Kind: core.InputPress, Device: core.DeviceGamepad, Code: 1})
	s.panelOpen = false
	if d.name != "ui/settings.screen" {
		t.Fatal("pad under a panel", d.name)
	}
	s.padInput(core.InputEvent{Kind: core.InputPress, Device: core.DeviceGamepad, Code: 12})
	s.padInput(core.InputEvent{Kind: core.InputRelease, Device: core.DeviceGamepad, Code: 12})
	s.padInput(core.InputEvent{Kind: core.InputPress, Device: core.DeviceGamepad, Code: 0})
	s.padInput(core.InputEvent{Kind: core.InputRelease, Device: core.DeviceGamepad, Code: 0})
	if d.name != "ui/options.screen" {
		t.Fatal("pad", d.name, s.status)
	}
	s.padInput(core.InputEvent{Kind: core.InputPress, Device: core.DeviceGamepad, Code: 1})
	s.padInput(core.InputEvent{Kind: core.InputPress, Device: core.DeviceGamepad, Code: 1})
	if d.live != nil {
		t.Fatal("back does not end Play")
	}
	// Start goes to the scene.
	a.key(keyPlay)
	a.step(0)
	a.key(platform.KeyEnter)
	if d.on || s.play == nil {
		t.Fatal("the scene does not run", s.status)
	}
}

func TestPlayOver(t *testing.T) {
	a := menuStudio(t)
	s := a.s
	before := s.design.s.Text()
	s.playOver()
	if s.play == nil || s.playing.over == nil || s.design.on {
		t.Fatal(s.status)
	}
	s.paint(a.size)
	o := s.playing.over
	if o.img == nil || o.ui.Top() != "settings" {
		t.Fatal("no picture", o.ui.Top())
	}
	key := core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: platform.KeyDown}
	if !s.overTakes(key) {
		t.Fatal("the keys go past the screen")
	}
	press := func(k platform.Key) {
		for _, kind := range []core.InputKind{core.InputPress, core.InputRelease} {
			s.overInput(core.InputEvent{Kind: kind, Device: core.DeviceKeyboard, Code: k}, 0, 0)
		}
	}
	// A key that is held while the window loses the focus is not held after it.
	s.overInput(key, 0, 0)
	at := o.ui.Focused()
	s.releaseOver(core.InputEvent{Kind: core.InputFocus})
	if o.ui.Step(2 * time.Second); o.ui.Focused() != at {
		t.Fatal("the focus runs from ", at, " to ", o.ui.Focused())
	}
	s.overInput(core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: platform.KeyUp}, 0, 0)
	s.overInput(core.InputEvent{Kind: core.InputRelease, Device: core.DeviceKeyboard, Code: platform.KeyUp}, 0, 0)
	press(platform.KeyDown)
	press(platform.KeyEnter)
	if o.ui.Top() != "options" {
		t.Fatal(o.ui.Top())
	}
	s.padInput(core.InputEvent{Kind: core.InputPress, Device: core.DeviceGamepad, Pad: 2, Code: platform.PadEast})
	s.padInput(core.InputEvent{Kind: core.InputRelease, Device: core.DeviceGamepad, Pad: 2, Code: platform.PadEast})
	if o.ui.Top() != "settings" {
		t.Fatal("a gamepad does not go back", o.ui.Top())
	}
	press(platform.KeyEscape)
	if o.ui.Top() != "" || s.overTakes(key) {
		t.Fatal("the scene has the keys now")
	}
	s.execute(keyPlay, false)
	if s.playing.over != nil || s.play != nil || s.design.s.Text() != before {
		t.Fatal("Stop", s.status)
	}
	if f, err := screen.Parse("hud.screen", `Stack { Text { text: "3" } }`); err != nil || asks(f) {
		t.Fatal("a HUD must leave the keys to the player", err)
	}
}

func TestRestartKeepsScreensOverTheScene(t *testing.T) {
	a := menuStudio(t)
	s := a.s
	s.playOver()
	s.paint(a.size)
	first := s.playing.over
	// Restart must not run the program of the project instead.
	s.game.dir = "game"
	s.runByID("play.restart")
	o := s.playing.over
	if s.play == nil || s.game.host != nil || o == nil || o == first {
		t.Fatal("the screens are gone", s.status)
	}
	if o.ui.Top() != "settings" || !strings.HasPrefix(s.status, "Started again") {
		t.Fatal(o.ui.Top(), s.status)
	}
	s.execute(keyPlay, false)
	if s.play != nil || s.playing.over != nil {
		t.Fatal("Stop", s.status)
	}
}

// A Play that fails takes its screens with it.
func TestFailedPlayClosesScreens(t *testing.T) {
	a := menuStudio(t)
	s := a.s
	fail := true
	s.script = func(world.Store, uint64) error {
		if fail {
			return errors.New("boom")
		}
		return nil
	}
	s.playOver()
	if s.play == nil || s.playing.over == nil {
		t.Fatal(s.status)
	}
	s.advance(1)
	if s.play != nil || s.playing.over != nil {
		t.Fatal("screens stayed", s.status)
	}
	fail = false
	s.execute(keyPlay, false)
	if s.play == nil || s.playing.over != nil {
		t.Fatal("the next Play has old screens", s.status)
	}
	s.execute(keyPlay, false)
}
