package game

import (
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/core/gauge"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

const hud = `SafeArea {
    Stack {
        Meter { label: "Health"; value: player.health; anchor: bottomLeft }
        Prompt { key: "E"; text: hud.prompt; anchor: bottom; visible: hud.near }
        Subtitles { speaker: "Tender"; text: "The pumps have stopped. Find the fuse before the hall floods."; anchor: bottom; y: 72 }
    }
}`

const bag = `Stack {
    Column {
        style: panel
        anchor: center
        Text { text: "Bag"; style: title }
        ItemGrid { id: grid; items: player.items; columns: 4 }
        Button { id: close; text: "Close"; action: back }
    }
}`

const options = `Column {
    anchor: center
    style: panel
    Slider { id: music; value: sound.music; width: 300 }
    Button { id: done; text: "Done"; action: back }
}`

type world struct {
	*UI
	music state.Signal[float64]
	items state.Signal[screen.Items]
	log   string
}

func start(t testing.TB) *world {
	t.Helper()
	w := &world{music: state.NewSignal(.5)}
	item := func(name string, n int) map[string]any {
		return map[string]any{"name": name, "icon": "", "count": n, "use": func() { w.log += "use " + name + " " }}
	}
	w.items = state.NewSignal(screen.Items{item("Key", 1), item("Map", 1), item("Fuse", 3), item("Rope", 2), item("Lamp", 1), item("Oil", 7)})
	w.UI = New(Options{Menu: "pause", Options: screen.Options{
		Files: fstest.MapFS{
			"hud.screen": {Data: []byte(hud)}, "bag.screen": {Data: []byte(bag)}, "settings.screen": {Data: []byte(options)},
			"pause.screen": {Data: []byte(`PauseMenu { id: menu; title: "Paused" }`)}, "bad.screen": {Data: []byte("Bad {}")},
		},
		Data: screen.Data{
			Values: map[string]any{
				"player.health": .7, "player.items": w.items, "sound.music": w.music, "hud.prompt": "Open the sluice", "hud.near": true,
			},
			Actions: map[string]func(){"game.resume": func() { w.log += "resume "; w.CloseAll() }, "game.quit": func() { w.log += "quit " }},
		},
	}})
	t.Cleanup(w.CloseAll)
	return w
}

func (w *world) tap(all ...Button) {
	for _, b := range all {
		w.Button(b, true)
		w.Button(b, false)
		w.Image()
	}
}

// shot saves the picture over a background if GAME_SHOTS names a folder.
func (w *world) shot(t *testing.T, name string) {
	t.Helper()
	dir := os.Getenv("GAME_SHOTS")
	img, _ := w.Image()
	if dir == "" {
		return
	}
	out := image.NewRGBA(img.Rect)
	for y := range out.Rect.Dy() {
		for x := range out.Rect.Dx() {
			out.SetRGBA(x, y, color.RGBA{uint8(40 + y/12), uint8(70 + x/24), 90, 255})
		}
	}
	draw.Draw(out, out.Rect, img, image.Point{}, draw.Over)
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(png.Encode(f, out), f.Close()); err != nil {
		t.Fatal(err)
	}
}

// The menus of a game, with a gamepad only.
func TestMenus(t *testing.T) {
	w := start(t)
	if err := w.Show("hud"); err != nil {
		t.Fatal(err)
	}
	w.shot(t, "hud")
	bar := all[*gauge.Widget](w.Screen("hud"))[0].ScreenBounds()
	if bar.Min.X != 64 || bar.Max.Y > 720-36 || bar.Min.Y < 720-36-24 {
		t.Errorf("health is at %v", bar)
	}
	if w.Top() != "" || w.Button(Accept, true) {
		t.Error("the HUD takes input")
	}

	// The game held Accept when the menu opened, so it gets the release.
	if !w.Button(Menu, true) || w.Top() != "pause" || w.Focused() != "menu.resume" {
		t.Fatalf("the menu button opens %q with the focus on %q: %v", w.Top(), w.Focused(), w.Err())
	}
	if w.Button(Accept, false) {
		t.Error("the release of the game's button is missing")
	}
	w.Button(Menu, false)
	w.shot(t, "pause")

	w.tap(Down, Accept)
	if w.Top() != "settings" || w.Focused() != "music" {
		t.Fatalf("on %q, %q", w.Top(), w.Focused())
	}
	w.tap(Right)
	if w.music.Get() <= .5 {
		t.Error("right does not move the slider")
	}
	w.tap(Back)
	if w.Top() != "pause" || w.Focused() != "menu.settings" {
		t.Errorf("back to %q, %q", w.Top(), w.Focused())
	}

	// The press that resumes the game is not one of the game.
	w.tap(Up)
	if !w.Button(Accept, true) && w.Top() == "" {
		t.Error("the game gets the press that closed the menu")
	}
	if !w.Button(Accept, false) || w.Top() != "" || w.log != "resume " {
		t.Errorf("after resume: top %q, log %q", w.Top(), w.log)
	}
	if w.Button(Up, true) || w.Button(Up, false) {
		t.Error("a screen takes input after it was closed")
	}
	w.tap(Menu, Menu)
	if w.Top() != "" {
		t.Error("the menu button does not close the menu")
	}
}

// An inventory is a list of the program, and the pointer works in pixels.
func TestInventory(t *testing.T) {
	w := start(t)
	w.Resize(1920, 1080)
	if err := w.Open("bag"); err != nil {
		t.Fatal(err)
	}
	w.shot(t, "bag")
	w.tap(Right, Right, Accept)
	w.tap(Down, Left, Accept) // the second row has two
	if w.log != "use Fuse use Key " && w.log != "use Fuse use Lamp " {
		t.Errorf("log %q", w.log)
	}

	w.log = ""
	slot := all[*button.Widget](w.Screen("bag"))[3].ScreenBounds().Center()
	w.Pointer(slot.X*1.5, slot.Y*1.5)
	if !w.Click(true) || !w.Click(false) || w.log != "use Rope " {
		t.Errorf("a click on the fourth: %q", w.log)
	}
	w.items.Set(w.items.Get()[:2])
	if _, changed := w.Image(); !changed || len(all[*button.Widget](w.Screen("bag"))) != 3 {
		t.Error("the grid does not follow the items")
	}
	w.Focus("close")
	w.Button(Accept, true)
	w.Button(Accept, false)
	if w.Top() != "" {
		t.Error("the action back does not close the screen")
	}
	if img, changed := w.Image(); img != nil || !changed {
		t.Error("there is a picture without screens")
	}
}

func all[T widget.Widget](w widget.Widget) (found []T) {
	if x, ok := w.(T); ok {
		found = append(found, x)
	}
	for _, c := range w.Children() {
		found = append(found, all[T](c)...)
	}
	return found
}

func TestHeldDirectionRepeats(t *testing.T) {
	w := start(t)
	_ = w.Open("pause")
	w.Button(Down, true)
	w.Step(300 * time.Millisecond)
	if w.Focused() != "menu.settings" {
		t.Errorf("early: %q", w.Focused())
	}
	w.Step(110 * time.Millisecond)
	if w.Focused() != "menu.quit" {
		t.Errorf("late: %q", w.Focused())
	}
	w.Button(Down, false)
	w.tap(Up)
	w.Step(time.Second)
	if w.Focused() != "menu.settings" {
		t.Errorf("it repeats after the release: %q", w.Focused())
	}
}

func TestFade(t *testing.T) {
	w := start(t)
	w.o.Fade = 100 * time.Millisecond
	_ = w.Open("pause")
	alpha := func() uint8 { img, _ := w.Image(); return img.RGBAAt(5, 5).A }
	if a := alpha(); a != 0 {
		t.Errorf("starts at %d", a)
	}
	w.Step(50 * time.Millisecond)
	half := alpha()
	w.Step(60 * time.Millisecond)
	if full := alpha(); half == 0 || full <= half {
		t.Errorf("half %d, full %d", half, full)
	}
	for range 5 {
		w.Image()
	}
	if _, changed := w.Image(); changed {
		t.Error("it draws although nothing changes")
	}
}

// A game drives an effect with a value, and what is translucent in it covers
// the game as it does a screen of its own color.
func TestTextEffects(t *testing.T) {
	amount := state.NewSignal(0.0)
	w := New(Options{Options: screen.Options{
		Files: fstest.MapFS{"title.screen": {Data: []byte(`Stack { Text {
			anchor: center; text: "GO"; size: 200; color: "#ff800080"
			Shadow { blur: amount; color: "#ff800080" }
		} }`)}},
		Data: screen.Data{Values: map[string]any{"amount": amount}},
	}})
	defer w.CloseAll()
	if err := w.Show("title"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		w.Image()
	}
	img, changed := w.Image()
	if changed {
		t.Error("it draws although nothing changes")
	}
	covered := false
	for i := 0; i < len(img.Pix); i += 4 {
		if p := img.Pix[i : i+4]; p[3] == 128 {
			covered = true
			if p[0] != 128 || p[1] < 63 || p[1] > 65 || p[2] != 0 {
				t.Fatalf("a pixel is %v", p)
			}
		} else if p[0] > p[3] || p[1] > p[3] {
			t.Fatalf("the alpha of %v is not premultiplied", p)
		}
	}
	if !covered {
		t.Error("the letters are not there")
	}
	amount.Set(3)
	if _, changed = w.Image(); !changed {
		t.Error("a new value changes nothing")
	}
}

func TestMistakesAndFiles(t *testing.T) {
	w := start(t)
	if err := w.Open("bad"); err == nil || w.Top() != "" {
		t.Errorf("a bad screen opens: %v", err)
	}
	if err := w.Show("missing"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing one: %v", err)
	}
	// A form of the game wins, and the others are there too.
	files := Files(fstest.MapFS{"Meter.screen": {Data: []byte("Text {}")}, "ui/a.screen": {}})
	if data, _ := fs.ReadFile(files, "Meter.screen"); string(data) != "Text {}" {
		t.Errorf("Meter is %s", data)
	}
	if _, err := fs.Stat(files, "ui/Prompt.screen"); err != nil {
		t.Error(err)
	}
	names, _ := fs.Glob(files, "ui/*.screen")
	if got := strings.Join(names, " "); !strings.Contains(got, "ui/a.screen") || !strings.Contains(got, "ui/Slot.screen") {
		t.Errorf("the folder has %s", got)
	}
}

// Every form shows on its own in an editor, and fits.
func TestForms(t *testing.T) {
	files := Files(nil)
	names, err := fs.Glob(files, "*.screen")
	if err != nil || len(names) < 6 {
		t.Fatal(names, err)
	}
	for _, name := range names {
		v, err := screen.Load(name, screen.Options{Files: files, Data: screen.Data{Preview: true}})
		if err != nil {
			t.Error(err)
			continue
		}
		widget.LayoutChild(v.Root, widget.NewContext(), geometry.Tight(geometry.Sz(1280, 720)))
		for _, p := range widget.LayoutProblems(v.Root) {
			t.Errorf("%s: %s", name, p)
		}
	}
}

// A saved file shows in the running game, and the text goes to its fields.
func TestReloadAndType(t *testing.T) {
	dir := t.TempDir()
	save := func(src string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "name.screen"), []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	save(`Column { TextField { id: name; value: player.name; width: 200 } }`)
	name := state.NewSignal("")
	u := New(Options{Watch: time.Millisecond, Options: screen.Options{Files: os.DirFS(dir), Data: screen.Data{Values: map[string]any{"player.name": name}}}})
	if u.Type('x') {
		t.Error("it takes text without a screen")
	}
	if err := u.Open("name"); err != nil {
		t.Fatal(err)
	}
	u.Image()
	u.Focus("name")
	for _, r := range "Ada" {
		if !u.Type(r) {
			t.Error("it does not take the text")
		}
	}
	if name.Get() != "Ada" {
		t.Errorf("the name is %q", name.Get())
	}

	until := func(done func() bool) {
		for end := time.Now().Add(5 * time.Second); !done() && time.Now().Before(end); {
			time.Sleep(2 * time.Millisecond)
			u.Step(2 * time.Millisecond)
			u.Image()
		}
	}
	buttons := func() int { return len(all[*button.Widget](u.Screen("name"))) }
	save(`Column { Button { id: ok; text: "OK"; action: back } }`)
	until(func() bool { return buttons() == 1 })
	if buttons() != 1 {
		t.Errorf("%d buttons after the file changed: %v", buttons(), u.Err())
	}
	save(`Column {`)
	until(func() bool { return u.Err() != nil })
	if u.Err() == nil || buttons() != 1 {
		t.Errorf("a mistake in the file takes the screen away, or is not reported: %v", u.Err())
	}
	u.CloseAll()
}

// The options menu of a game changes how the texts of every screen look, also
// of those that are open or come later.
func TestTextSettings(t *testing.T) {
	u := New(Options{
		Options: screen.Options{Files: fstest.MapFS{
			"hud.screen":  {Data: []byte(`Text { anchor: topLeft; text: "HHH"; size: 60; Move { }; Fill { color: "#f00" }; Outline { width: 4; color: "#0f0" } }`)},
			"menu.screen": {Data: []byte(`Text { anchor: bottom; text: "HHH"; size: 60; Fill { color: "#f00" }; Outline { width: 4; color: "#0f0" } }`)},
		}},
		Text: primitives.TextSettings{NoEffects: true},
	})
	t.Cleanup(u.CloseAll)
	count := func() (fills, lines int) {
		img, _ := u.Image()
		for y := range img.Rect.Dy() {
			for x := range img.Rect.Dx() {
				switch c := img.RGBAAt(x, y); {
				case c.R > 200 && c.G < 50:
					fills++
				case c.G > 200 && c.R < 50:
					lines++
				}
			}
		}
		return fills, lines
	}
	if err := u.Show("hud"); err != nil {
		t.Fatal(err)
	}
	if fills, lines := count(); fills == 0 || lines != 0 {
		t.Errorf("without effects %d pixels are filled, and %d are of the outline", fills, lines)
	}
	if _, changed := u.Image(); changed {
		t.Error("a text moves without its effects")
	}
	u.SetTextSettings(primitives.TextSettings{})
	_, hud := count()
	if err := u.Open("menu"); err != nil {
		t.Fatal(err)
	}
	if _, both := count(); hud == 0 || both < hud*3/2 {
		t.Errorf("with effects the outlines have %d and then %d pixels", hud, both)
	}
	u.SetTextSettings(primitives.TextSettings{NoEffects: true})
	if _, lines := count(); lines != 0 || !u.TextSettings().NoEffects {
		t.Errorf("without effects again %d pixels are of the outline", lines)
	}
}

// When one screen changes a little, only that part of the picture is made
// again, and the picture is the same as one made anew.
func TestImageDamage(t *testing.T) {
	picture := func(w *world) *image.RGBA {
		img, _ := w.Image()
		return img
	}
	w := start(t)
	w.Resize(1280, 720)
	if err := errors.Join(w.Show("hud"), w.Open("bag")); err != nil {
		t.Fatal(err)
	}
	picture(w)
	if w.Damage() != image.Rect(0, 0, 1280, 720) {
		t.Errorf("the first picture damages %v", w.Damage())
	}
	for range 5 {
		w.Image()
	}
	if _, changed := w.Image(); changed || !w.Damage().Empty() {
		t.Errorf("without a change: %v, %v", changed, w.Damage())
	}
	w.music.Set(.9)
	w.items.Set(w.items.Get()[:5])
	img := picture(w)
	if d := w.Damage(); d.Empty() || d.Dx()*d.Dy() > 1280*720/2 {
		t.Errorf("a change in the bag damages %v", d)
	}

	fresh := start(t)
	fresh.Resize(1280, 720)
	fresh.items.Set(w.items.Get())
	if err := errors.Join(fresh.Show("hud"), fresh.Open("bag")); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		fresh.Image()
	}
	want := picture(fresh)
	for y := range img.Rect.Dy() {
		for x := range img.Rect.Dx() {
			if img.RGBAAt(x, y) != want.RGBAAt(x, y) {
				t.Fatalf("at %d, %d the picture is %v, a new one %v", x, y, img.RGBAAt(x, y), want.RGBAAt(x, y))
			}
		}
	}
}
