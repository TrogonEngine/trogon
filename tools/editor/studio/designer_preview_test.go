package studio

import (
	"errors"
	"image"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	ubutton "github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/core/gauge"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/state"
)

func hudStudio(t *testing.T) layoutAuthor {
	t.Helper()
	root := t.TempDir()
	for _, ext := range []string{".screen", ".preview.json"} {
		copyFile(t, "../examples/minimal/screens/hud"+ext, filepath.Join(root, "ui", "settings"+ext))
	}
	copyFile(t, "../examples/minimal/locale/en.json", filepath.Join(root, "locale", "en.json"))
	a, _, err := designStudio(t, root, false)
	if err != nil {
		t.Fatal(err)
	}
	a.s.paint(a.size)
	a.key(keyCanvas)
	return a
}

func TestDesignPlayData(t *testing.T) {
	a := hudStudio(t)
	d := &a.s.design
	text := d.s.Text()
	a.key(keyPlay)
	if d.live == nil {
		t.Fatal(a.s.status)
	}
	value := func() float64 {
		g := find[*gauge.Widget](a)
		if len(g) != 1 {
			t.Fatal("gauge missing")
		}
		return g[0].Value()
	}
	if value() != 0.35 {
		t.Fatal(value())
	}
	w := find[*screen.Screen](a)[0].Widget("use")
	b := w.(*ubutton.Widget).ScreenBounds().Center()
	k := d.live.ScaleFactor()
	a.click(d.live.at.Min.Add(image.Pt(int(float64(b.X)*k), int(float64(b.Y)*k))))
	if value() != 0.45 || !strings.Contains(a.s.status, "Berry · 2 left") {
		t.Fatal(value(), a.s.status)
	}
	a.key(platform.KeyEscape)
	if d.s.Text() != text || d.s.Edited() {
		t.Fatal("play changed draft")
	}
	a.key(keyPlay)
	if d.live == nil || value() != 0.35 {
		t.Fatal("reopening leaked previous player", a.s.status)
	}
	a.key(platform.KeyEscape)
	d.s.SetText(strings.Replace(text, "player.healthText", "player.healthTypo", 1))
	a.key(keyPlay)
	if d.live != nil || !strings.Contains(a.s.status, "healthTypo") {
		t.Fatal("unknown binding", a.s.status)
	}
}

func TestDesignGamePlay(t *testing.T) {
	a := hudStudio(t)
	d := &a.s.design
	opened, closed, used, updates := 0, 0, 0, 0
	fail := false
	gameData := func(path string) (*ScreenPlay, error) {
		if path != "ui/settings.screen" {
			t.Fatalf("wrong game screen %q", path)
		}
		opened++
		hp := state.NewSignal(.5)
		return &ScreenPlay{
			Data: screen.Data{
				Values: map[string]any{
					"player.health":     hp.AsReadonly(),
					"player.healthText": "Healing",
					"player.items":      screen.Items{},
				},
				Actions: map[string]func(){"inventory.use": func() { used++; hp.Set(.8) }},
			},
			Update: func(now time.Time) error {
				if fail {
					return errors.New("game update failed")
				}
				if now.IsZero() {
					t.Fatal("missing game clock")
				}
				if hp.Get() == .5 {
					hp.Set(.6)
				}
				updates++
				return nil
			},
			Close: func() error { closed++; return nil },
		}, nil
	}
	d.start = gameData
	a.key(keyPlay)
	if d.live == nil || d.game == nil || updates == 0 {
		t.Fatal(a.s.status)
	}
	g := find[*gauge.Widget](a)[0]
	if g.Value() != .6 {
		t.Fatal("game update was not visible", g.Value())
	}
	v := find[*screen.Screen](a)[0]
	if tr := v.Options().Data.Text; tr == nil {
		t.Fatal("lost locale")
	}
	b := v.Widget("use").(*ubutton.Widget).ScreenBounds().Center()
	k := d.live.ScaleFactor()
	a.click(d.live.at.Min.Add(image.Pt(int(float64(b.X)*k), int(float64(b.Y)*k))))
	if g.Value() != .8 || used != 1 {
		t.Fatal(g.Value(), used)
	}
	a.key(platform.KeyEscape)
	if d.live != nil || d.game != nil || closed != 1 || d.s.Edited() {
		t.Fatal(closed)
	}
	a.key(keyPlay)
	fail = true
	a.step(time.Second)
	if d.live != nil || closed != 2 || !strings.Contains(a.s.status, "game update failed") {
		t.Fatal(a.s.status, closed)
	}
	d.start = func(string) (*ScreenPlay, error) { return nil, nil }
	a.key(keyPlay)
	if d.live == nil || find[*gauge.Widget](a)[0].Value() != .35 {
		t.Fatal("no fallback", a.s.status)
	}
	a.key(keyPlay)
	fail = false
	d.start = gameData
	a.key(keyPlay)
	if d.live == nil {
		t.Fatal(a.s.status)
	}
	if err := a.s.Shutdown(nil); err != nil {
		t.Fatal(err)
	}
	if err := d.stopPlay(); err != nil || closed != 3 || opened != closed {
		t.Fatal(opened, closed, err)
	}
}

func TestDesignGamePlayFailures(t *testing.T) {
	a := hudStudio(t)
	d := &a.s.design
	closed := 0
	opening, closing := errors.New("start error"), errors.New("close error")
	d.start = func(string) (*ScreenPlay, error) {
		return &ScreenPlay{Close: func() error { closed++; return closing }}, opening
	}
	err := a.s.playDesign()
	if !errors.Is(err, opening) || !errors.Is(err, closing) || closed != 1 || d.live != nil {
		t.Fatal(err, closed)
	}
	// Even a host requesting placeholders must report missing game bindings.
	d.start = func(string) (*ScreenPlay, error) {
		return &ScreenPlay{Data: screen.Data{Preview: true}, Close: func() error { closed++; return nil }}, nil
	}
	err = a.s.playDesign()
	if err == nil || !strings.Contains(err.Error(), "player.health") || closed != 2 || d.live != nil {
		t.Fatal(err, closed)
	}
}
