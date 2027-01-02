package gameui

import (
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/presentation/ui/screen"
)

func file(s string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(s)} }

func TestTheme(t *testing.T) {
	files := fstest.MapFS{ThemeFile: file(`{"colors": {"enemyRed": "#ff2040"}, "texts": {"title": {"size": 40, "bold": true, "color": "enemyRed"}}}`)}
	l, err := Look(files)
	if err != nil {
		t.Fatal(err)
	}
	c, ok := l.Color(screen.NameValue("enemyRed"))
	if !ok || l.Text["title"].Color != c || l.Text["title"].Size != 40 {
		t.Fatal(c, ok, l.Text["title"])
	}
	for _, bad := range []string{
		`{"colors": {"Red": "#fff"}}`, `{"colors": {"red": "blue"}}`, `{"colors": {"fill": "#ffffff"}}`, `{"texts": {"big": {"size": 0}}}`,
		`{"texts": {"big": {"size": 20, "color": "nope"}}}`, `{"color": {}}`,
	} {
		if _, err := ReadTheme(fstest.MapFS{ThemeFile: file(bad)}); err == nil {
			t.Error("accepted ", bad)
		}
	}
	dir := t.TempDir()
	th := Theme{Colors: map[string]string{"sky": "#80c0ff"}, Texts: map[string]TextStyle{"hint": {Size: 14, Italic: true, Color: "sky"}}}
	if err := th.Save(dir); err != nil {
		t.Fatal(err)
	}
}

func TestUses(t *testing.T) {
	f, err := screen.Parse("", "Column {\n background: sky\n Text {\n text: \"a\"\n style: hint\n when width < 600 { color: sky }\n }\n Text { text: \"b\"; style: hint }\n}\n")
	if err != nil {
		t.Fatal(err)
	}
	var u Uses
	u.Count(f)
	if u.Colors["sky"] != 2 || u.Texts["hint"] != 2 {
		t.Fatal(u)
	}
}

func TestSceneActions(t *testing.T) {
	got := SceneActions([]string{"scenes/level 1.scene", "a/end.scene", "b/end.scene", "scenes/2nd.scene"})
	for a, want := range map[string]string{"scene.level_1": "scenes/level 1.scene", "scene.a_end": "a/end.scene", "scene.b_end": "b/end.scene", "scene._2nd": "scenes/2nd.scene"} {
		if got[a] != want || !IsAction(a) {
			t.Error(a, got)
		}
	}
	if _, ok := OpenAction("screens/my menu.screen"); ok {
		t.Error("a space in an action")
	}
}

// The releases of keys that are held go to the other window after Alt+Tab.
func TestFocusLossReleases(t *testing.T) {
	files := fstest.MapFS{"screens/menu.screen": file(`Column {
    Button { id: a; text: "A" }
    Button { id: b; text: "B" }
    Button { id: c; text: "C" }
    Button { id: d; text: "D" }
}`)}
	for _, lost := range []core.InputEvent{{Kind: core.InputFocus}, {Kind: core.InputReset}} {
		u, err := New(Config{Files: files, Folder: "screens"})
		if err != nil {
			t.Fatal(err)
		}
		u.Resize(1280, 720)
		if err := u.Open("menu"); err != nil {
			t.Fatal(err)
		}
		u.Image()
		key := func(k core.InputKind, code platform.Key) {
			u.Input(core.InputEvent{Kind: k, Device: core.DeviceKeyboard, Code: code})
		}
		key(core.InputPress, platform.KeyLeftShift)
		key(core.InputPress, platform.KeyDown)
		at := u.Focused()
		if u.Input(lost) {
			t.Error("the game does not hear of", lost.Kind)
		}
		u.Input(core.InputEvent{Kind: core.InputFocus, X: 1})
		if u.Step(2 * time.Second); u.Focused() != at {
			t.Errorf("%v: the focus runs from %s to %s", lost.Kind, at, u.Focused())
		}
		u.Focus("a")
		if key(core.InputPress, platform.KeyDown); u.Focused() != "b" {
			t.Errorf("%v: the key counts as held", lost.Kind)
		}
		if key(core.InputPress, platform.KeyTab); u.Focused() != "c" {
			t.Errorf("%v: Shift counts as held, Tab goes to %s", lost.Kind, u.Focused())
		}
	}
}

func TestButtons(t *testing.T) {
	var did []string
	files := fstest.MapFS{
		"screens/menu.screen": file(`Column {
    Button { id: play; text: "Play"; action: game.play }
    Button { id: level; text: "Level"; action: scene.level1 }
    Button { id: more; text: "More"; action: open.more }
    Button { id: odd; text: "Odd"; action: shop.buy }
    Button { id: quit; text: "Quit"; action: game.quit }
}`),
		"screens/more.screen":  file(`Column { Button { id: back; text: "Back"; action: back } }`),
		"screens/pause.screen": file(`Column { Button { id: resume; text: "Go on"; action: game.resume } }`),
	}
	u, err := New(Config{Files: files, Folder: "screens", Scenes: []string{"scenes/level1.scene"},
		StartScene: func(s string) { did = append(did, "start "+s) }, Quit: func() { did = append(did, "quit") }})
	if err != nil {
		t.Fatal(err)
	}
	u.Resize(1280, 720)
	key := func(k platform.Key) bool {
		took := u.Input(core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: k})
		u.Input(core.InputEvent{Kind: core.InputRelease, Device: core.DeviceKeyboard, Code: k})
		return took
	}
	if key(platform.KeyUp) || key(platform.KeyW) {
		t.Error("the screens took a key of the game")
	}
	if err := u.Open("menu"); err != nil {
		t.Fatal(err)
	}
	u.Image()
	key(platform.KeyDown)
	key(platform.KeyDown)
	if u.Focused() != "more" {
		t.Fatal(u.Focused())
	}
	key(platform.KeyEnter)
	if u.Top() != "more" {
		t.Fatal(u.Top())
	}
	u.Image()
	for _, down := range []bool{true, false} { // the gamepad's A
		kind := core.InputPress
		if !down {
			kind = core.InputRelease
		}
		u.Input(core.InputEvent{Kind: kind, Device: core.DeviceGamepad, Code: 0})
	}
	if u.Top() != "menu" {
		t.Fatal(u.Top())
	}
	for _, id := range []string{"odd", "quit", "level"} {
		u.Focus(id)
		key(platform.KeyEnter)
	}
	if got := strings.Join(did, ","); got != "quit,start scenes/level1.scene" || u.Top() != "" {
		t.Fatal(got, u.Top())
	}
	for range 2 {
		key(platform.KeyEscape)
		if u.Top() != "pause" {
			t.Fatal("no pause menu")
		}
		key(platform.KeyEscape)
		if u.Top() != "" {
			t.Fatal(u.Top())
		}
	}
}
