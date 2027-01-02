package studio

import (
	"errors"
	"image"
	"os"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/panels/character"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func openDialogue(t *testing.T) author {
	t.Helper()
	return openCharacterForTest(t, "guide.character")
}
func openCharacterForTest(t *testing.T, preset string) author {
	t.Helper()
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("../panels/character/testdata")); err != nil {
		t.Fatal(err)
	}
	app := core.NewApp(store.NewPlugin(), previewTypes{})
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Shutdown() })
	s := &studio{root: root, path: "level.scene", charPath: preset}
	if err := s.Init(app); err != nil {
		t.Fatal(err)
	}
	a := author{t: t, s: s, size: image.Pt(960, 600)}
	a.key(keyCharacter, false, 1)
	return a
}

func TestDialogueEdit(t *testing.T) {
	a := openDialogue(t)
	s := a.s
	c := &s.char
	before := c.ed.Preset().Clone()
	a.key(platform.KeyEnter, false, 1)
	if c.draft == nil || !s.busy() || len(s.buttons) != 7 {
		t.Fatal("expected five fields and two actions", len(s.buttons))
	}
	for _, r := range "Olá, Zoë!" {
		s.dialogueText(r)
	}
	a.key(platform.KeyBackspace, false, 1)
	a.key(platform.KeyTab, false, 1)
	c.draft.insert("../outside.ogg")
	a.key(platform.KeyEnter, false, 1)
	if c.draft == nil || c.draft.problem == "" || c.ed.Dirty() {
		t.Fatal("accepted bad audio path")
	}
	a.key(platform.KeyA, true, 1)
	c.draft.insert("audio/greet.ogg")
	a.key(platform.KeyTab, false, 1)
	c.draft.insert("5/2") // a sum of seconds
	s.functionShortcut(platform.KeyF1 + 4)
	if s.play != nil {
		t.Fatal("audition started while typing")
	}
	a.key(platform.KeyEnter, false, 1)
	want := before.Clone()
	want.Lines[0].Text = "Olá, Zoë"
	want.Lines[0].Length = 2500 * time.Millisecond
	if c.draft != nil || !reflect.DeepEqual(want, c.ed.Preset()) {
		t.Fatalf("unexpected preset, draft=%+v", c.draft)
	}
	a.key(platform.KeyZ, true, 1)
	if !reflect.DeepEqual(before, c.ed.Preset()) || c.ed.Dirty() {
		t.Fatal("undo")
	}
	a.key(platform.KeyY, true, 1)
	a.key(platform.KeyN, true, 1)
	c.draft.insert("This line is discarded.")
	a.key(platform.KeyEscape, false, 1)
	if !reflect.DeepEqual(want, c.ed.Preset()) {
		t.Fatal("discard changed preset")
	}
	a.key(platform.KeyN, true, 1)
	c.draft.insert("Can we go?")
	a.key(platform.KeyEnter, false, 1)
	if c.draft != nil || len(c.ed.Preset().Lines) != 3 || c.line != 2 {
		t.Fatal("create", c.draft)
	}
	a.key(keyPlay, false, 1)
	if c.aud == nil || c.aud.Line().Text != "Can we go?" {
		t.Fatal("new line did not play", s.status)
	}
	a.key(keyPlay, false, 1)
	a.key(platform.KeyS, true, 1)
	b, err := os.ReadFile(s.root + "/guide.character")
	if err != nil {
		t.Fatal(err)
	}
	p, err := character.Parse(b)
	if err != nil || !reflect.DeepEqual(p, c.ed.Preset()) {
		t.Fatal("saved lines", err)
	}
}

type speechOutput struct {
	audio.Device
	render       func([]float32)
	lost, closed bool
}

func (d *speechOutput) Start(f audio.Format, render func([]float32)) error {
	if f.Rate != 48000 || f.Channels != 2 {
		return errors.New("format")
	}
	d.render = render
	return nil
}
func (d *speechOutput) Lost() bool   { return d.lost }
func (d *speechOutput) Close() error { d.closed = true; return nil }

func TestDialogueSound(t *testing.T) {
	a := openDialogue(t)
	c := &a.s.char
	a.key(keyPlay, false, 1)
	d := &speechOutput{}
	c.startSpeech(a.s.root, d)
	if d.render == nil {
		t.Fatal("device not started", a.s.auditionStatus())
	}
	buf := make([]float32, 24000)
	d.render(buf)
	nonzero := func(v float32) bool { return v != 0 }
	if !slices.ContainsFunc(buf, nonzero) {
		t.Fatal("missing speech")
	}
	start := slices.Clone(buf)
	a.key(platform.KeySpace, false, 1)
	d.render(buf)
	if slices.ContainsFunc(buf, nonzero) {
		t.Fatal("pause")
	}
	a.key(platform.KeyHome, false, 1)
	a.key(platform.KeySpace, false, 1)
	d.render(buf)
	if !slices.Equal(start, buf) {
		t.Fatal("seek")
	}
	d.lost = true
	a.s.advance(1)
	if !d.closed || c.aud == nil || c.voice.note == "" {
		t.Fatal("device loss")
	}
	a.key(keyPlay, false, 1)
	if c.voice != nil {
		t.Fatal("leaked voice")
	}
}
