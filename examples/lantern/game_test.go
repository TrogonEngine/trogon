package main

import (
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/examples/lantern/rules"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/saves"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/testing/headless"
)

// table is a player without a screen.
type table struct {
	*testing.T
	*game
	app *core.App
	out *sounds
}

func sit(t *testing.T, dir string) *table {
	t.Helper()
	g, err := newGame()
	if err != nil {
		t.Fatal(err)
	}
	p := &table{T: t, game: g, out: &sounds{game: g}}
	p.app = core.NewApp(saves.NewPlugin(saveConfig(dir)), g, p.out)
	if err := p.app.Start(); err != nil {
		t.Fatal(err)
	}
	return p
}

func (p *table) leave() {
	p.Helper()
	if err := p.app.Shutdown(); err != nil {
		p.Error(err)
	}
}

func (p *table) ticks(n int) {
	p.Helper()
	for range n {
		if err := (core.ManualDriver{}).Step(p.app); err != nil {
			p.Fatal(err)
		}
	}
}

func (p *table) key(k platform.Key, down bool) {
	kind := core.InputRelease
	if down {
		kind = core.InputPress
	}
	p.app.Input().Push(core.InputEvent{Kind: kind, Device: core.DeviceKeyboard, Code: uint16(k)})
}

func (p *table) tap(keys ...platform.Key) {
	p.Helper()
	for _, k := range keys {
		p.key(k, true)
		p.ticks(1)
		p.key(k, false)
		p.ticks(1)
	}
}

// A player starts the game, pauses, wins the first level, quits, and finds
// the second one open the next day.
func TestPlay(t *testing.T) {
	dir := t.TempDir()
	p := sit(t, dir)
	p.tap(platform.KeyEnter)
	if p.screen != playing || p.level != 0 {
		t.Fatalf("Play shows screen %d, level %d", p.screen, p.level)
	}
	p.key(platform.KeyD, true)
	p.ticks(20)
	p.key(platform.KeyD, false)
	from := p.play.Keeper
	p.tap(platform.KeyEscape)
	ticks := p.play.Ticks
	p.ticks(30)
	if p.screen != paused || p.play.Ticks != ticks || from.X <= 2*rules.Unit {
		t.Errorf("screen %d, %d ticks went by in the pause, the keeper is at %v", p.screen, p.play.Ticks-ticks, from)
	}
	p.tap(platform.KeyS, platform.KeyEnter) // start again
	if p.screen != playing || p.play.Keeper.X >= from.X {
		t.Errorf("the level did not start again: %v", p.play.Keeper)
	}

	// The rest of the level is for the test of the rules. Take the last steps.
	p.play.Flies = p.play.Flies[:0]
	p.play.Keeper = rules.Point{X: p.play.Gate.X - rules.Unit, Y: p.play.Gate.Y}
	p.key(platform.KeyD, true)
	p.ticks(30)
	p.key(platform.KeyD, false)
	if p.screen != cleared || !p.record || p.done.Open != 2 || p.done.Best[0] == 0 {
		t.Fatalf("after the gate: screen %d, %+v", p.screen, p.done)
	}
	best := p.done.Best[0]
	p.leave()

	p = sit(t, dir)
	if p.done.Open != 2 || p.done.Best[0] != best || p.menu[0].label != "Continue" || p.notice != "" {
		t.Errorf("the next day: %+v, %q, %q", p.done, p.menu[0].label, p.notice)
	}
	p.tap(platform.KeyDown, platform.KeyEnter, platform.KeyUp, platform.KeyUp, platform.KeyEnter)
	if p.screen != levels {
		t.Errorf("a closed level can be chosen: screen %d", p.screen)
	}
	p.tap(platform.KeyDown, platform.KeyEnter)
	if p.screen != title {
		t.Errorf("Back shows screen %d", p.screen)
	}
	quit := false
	p.quit = func() { quit = true }
	p.tap(platform.KeyUp, platform.KeyEnter)
	if !quit {
		t.Error("Quit does nothing")
	}
	p.leave()
}

// A key held from walking does not move the choice of a menu that opens.
func TestMenuOpensWhileWalking(t *testing.T) {
	p := sit(t, t.TempDir())
	defer p.leave()
	p.tap(platform.KeyEnter)
	for _, k := range []platform.Key{platform.KeyS, platform.KeyW} {
		p.key(k, true)
		p.ticks(5)
		p.key(platform.KeyEscape, true)
		p.ticks(5)
		p.key(platform.KeyEscape, false)
		if p.screen != paused || p.chosen != 0 {
			t.Errorf("key %d: screen %v, line %d", k, p.screen, p.chosen)
		}
		p.key(k, false)
		p.ticks(1)
		p.tap(platform.KeyS) // a new push moves it
		if p.chosen != 1 {
			t.Errorf("key %d: a push chose line %d", k, p.chosen)
		}
		p.tap(platform.KeyEscape)
	}
	p.play.Flies, p.play.Keeper = p.play.Flies[:0], p.play.Gate
	p.key(platform.KeyS, true)
	p.ticks(5)
	if p.screen != cleared || p.chosen != 0 {
		t.Errorf("after the gate: screen %v, line %d", p.screen, p.chosen)
	}
}

func TestLastLevel(t *testing.T) {
	p := sit(t, t.TempDir())
	defer p.leave()
	if err := p.begin(len(rules.Levels()) - 1); err != nil {
		t.Fatal(err)
	}
	p.play.Flies, p.play.Shades = p.play.Flies[:0], p.play.Shades[:0]
	p.play.Keeper = p.play.Gate
	p.ticks(1)
	if p.screen != finished {
		t.Fatalf("screen %d", p.screen)
	}
	p.tap(platform.KeyEnter)
	if p.screen != title || p.done.Open != 1 {
		t.Errorf("screen %d, %+v", p.screen, p.done)
	}
}

// Progress that cannot be read is said to the player, and does no harm.
func TestDamagedProgress(t *testing.T) {
	dir := t.TempDir()
	s, err := saves.Open(saveConfig(dir))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save(slot, saves.Meta{}, []byte(`{"Open":99,"Best":[1,2,3,4,5,6,7,8,9]}`)); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	p := sit(t, dir)
	if p.done.Open != len(rules.Levels()) || len(p.done.Best) != len(rules.Levels()) {
		t.Errorf("%+v", p.done)
	}
	p.leave()
	if s, err = saves.Open(saveConfig(dir)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save(slot, saves.Meta{}, []byte("no JSON")); err != nil {
		t.Fatal(err)
	}
	_ = s.Close()
	p = sit(t, dir)
	defer p.leave()
	if p.done.Open != 1 || !strings.Contains(p.notice, "could not be read") {
		t.Errorf("%+v, %q", p.done, p.notice)
	}
}

func TestSound(t *testing.T) {
	p := sit(t, t.TempDir())
	defer p.leave()
	p.ticks(2)
	if p.out.drone == 0 {
		t.Error("no music")
	}
	for e, c := range p.out.clips {
		loud := float32(0)
		for _, v := range c.PCM {
			loud = max(loud, v, -v)
		}
		if loud < .1 || loud > 1 {
			t.Errorf("event %d peaks at %g", e, loud)
		}
	}
	m := p.out.music.PCM
	if d := m[0] - m[len(m)-1]; d > .02 || d < -.02 {
		t.Errorf("the music has a seam of %g", d)
	}
	id := p.out.id
	p.quiet = true
	p.tap(platform.KeyDown)
	if p.out.drone != 0 || p.out.id != id {
		t.Error("there is sound without sound")
	}
}

// picture draws one frame of the game with its panel.
func picture(t *testing.T, name string, ready func(*game)) *image.RGBA {
	t.Helper()
	backend := gfx.Backend(os.Getenv("GOD3_GFX_BACKEND"))
	w, h := 1280, 720
	if backend == "" {
		backend, w, h = gfx.BackendSoftware, 320, 180
	}
	g, err := newGame()
	if err != nil {
		t.Fatal(err)
	}
	ready(g)
	v := &view{game: g}
	if err := v.panel.open(); err != nil {
		t.Fatal(err)
	}
	defer v.panel.close()
	res, err := headless.RenderScene(headless.Options{Backend: backend, Width: w, Height: h,
		Build: func(_ *core.App, r *render.Renderer, w, h uint32) (*gfx.FramePacket, error) {
			if err := v.load(r); err != nil {
				return nil, err
			}
			p := &gfx.FramePacket{Frame: 1}
			v.draw(p, w, h, core.FrameTime{Tick: 100, Alpha: 1, Delta: time.Second})
			return p, nil
		}})
	if err != nil {
		t.Skipf("no %s device: %v", backend, err)
	}
	img := image.NewRGBA(res.Image.Rect)
	draw.Draw(img, img.Rect, res.Image, image.Point{}, draw.Src)
	draw.Draw(img, img.Rect, v.panel.image(g, w, h), image.Point{}, draw.Over)
	if dir := os.Getenv("LANTERN_PICTURES"); dir != "" {
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
	}
	return img
}

// brightness is that of the room where the level begins.
func brightness(img *image.RGBA) float64 {
	sum, n := 0, 0
	for y := img.Rect.Dy() / 5; y < img.Rect.Dy()/2; y++ {
		for x := img.Rect.Dx() / 16; x < img.Rect.Dx()/4; x++ {
			c := img.RGBAAt(x, y)
			sum, n = sum+int(c.R)+int(c.G)+int(c.B), n+3
		}
	}
	return float64(sum) / float64(n)
}

// The lantern lights the room, and a covered one does not. Set
// GOD3_GFX_BACKEND=vulkan to draw on the GPU, and LANTERN_PICTURES to a
// folder to look at the pictures.
func TestPictures(t *testing.T) {
	at := func(level, ticks int, hood bool) func(*game) {
		return func(g *game) {
			if err := g.begin(level); err != nil {
				t.Fatal(err)
			}
			for range ticks {
				g.before.take(g.play)
				g.play.Step(rules.Input{X: .5, Y: .3, Hood: hood})
			}
		}
	}
	lit, dark := brightness(picture(t, "lit", at(1, 40, false))), brightness(picture(t, "covered", at(1, 40, true)))
	if t.Logf("brightness %.1f and %.1f", lit, dark); lit < 1.5*dark {
		t.Errorf("the brightness is %.1f with light and %.1f without", lit, dark)
	}
	if testing.Short() {
		return
	}
	for i := range rules.Levels() {
		picture(t, fmt.Sprint("level-", i+1), at(i, 60, false))
	}
	for name, s := range map[string]screen{"title": title, "levels": levels, "how": howTo} {
		picture(t, name, func(g *game) { g.show(s) })
	}
	picture(t, "hunted", func(g *game) {
		at(1, 1, false)(g)
		g.play.Keeper, g.play.Shades[0].At = rules.Point{X: 7 * rules.Unit, Y: 7*rules.Unit + 128}, rules.Point{X: 10 * rules.Unit, Y: 7*rules.Unit + 128}
		g.play.Step(rules.Input{})
		g.before.take(g.play)
	})
	picture(t, "cleared", func(g *game) { at(0, 30, false)(g); g.win() })
}
