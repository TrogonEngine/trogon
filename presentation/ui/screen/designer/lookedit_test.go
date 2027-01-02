package designer

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/screen"
)

// canSave lets an editor write into its folder in memory, as [Folder] does.
func canSave(e *Editor) fstest.MapFS {
	files := e.options.Files.(fstest.MapFS)
	e.WriteFile = func(name, old, text string) error {
		f, now := files[name], ""
		if f != nil {
			now = string(f.Data)
		}
		switch {
		case now != old:
			return fmt.Errorf("%s: %w", name, ErrChanged)
		case text == "":
			delete(files, name)
		case text != old:
			files[name] = &fstest.MapFile{Data: []byte(text)}
		}
		return nil
	}
	return files
}

// effectsOf returns what the canvas paints a text with.
func effectsOf(t *testing.T, e *Editor, n *screen.Node) []textfx.Effect {
	t.Helper()
	w := find[*primitives.TextWidget](e.view.WidgetOf(n))
	if w == nil {
		t.Fatal("there is no text")
	}
	return w.CurrentEffects()
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

const loose = "        // Soft\n        Shadow { y: 4 }\n        Gold { edge: deep } // thick\n        Shine { color: tint }\n"

func withProps(effects string) string {
	return "Column {\n    property tint: \"#f00\"\n    property deep: 3\n    Text {\n        text: \"Level 3\"\n        size: 60\n" + effects + "    }\n    Text { text: \"b\"; Torch {} }\n}\n"
}

// All that a text has becomes a look, in its order and with its comments.
func TestSaveLook_Loose(t *testing.T) {
	e := openMetal(t, withProps(loose))
	files := canSave(e)
	e.Select(at(e, 0))
	was := effectsOf(t, e, at(e, 0))
	must(t, e.SaveLook("Mine"))
	const want = "Effects {\n    property deep: 3\n    property tint: \"#f00\"\n    // Soft\n    Shadow { y: 4 }\n    Gold { edge: deep } // thick\n    Shine { color: tint }\n}\n"
	if got := string(files["Mine.screen"].Data); got != want {
		t.Errorf("the file has\n%s", got)
	}
	if want := withProps("        Mine { deep: deep; tint: tint }\n"); e.Text() != want {
		t.Errorf("the screen has\n%s", e.Text())
	}
	if now := effectsOf(t, e, at(e, 0)); fmt.Sprint(now) != fmt.Sprint(was) {
		t.Errorf("it looks different: %v, was %v", now, was)
	}
	if e.look != nil {
		t.Error("it begins to change the look")
	}
	e.Undo()
	if e.Text() != withProps(loose) || e.CanUndo() {
		t.Errorf("undo gives\n%s", e.Text())
	}
	if len(e.lookUses("Mine")) != 0 || files["Mine.screen"] == nil {
		t.Error("the look does not stay")
	}
}

func TestEditLook(t *testing.T) {
	e := openMetal(t, "Column {\n    Text { text: \"a\"; Torch {} }\n    Text { text: \"b\"; Torch { heat: 1 } }\n}\n")
	files := canSave(e)
	disk, text := string(files["Torch.screen"].Data), e.Text()
	e.Select(at(e, 1))
	must(t, e.EditLook("Torch"))
	sub := e.look.ed
	if e.Dirty() || e.CanUndo() {
		t.Error("opening is a change")
	}
	if n := sub.Selected(); n == nil || n.Type != "Glow" {
		t.Errorf("selected %v", n)
	}

	// Each change shows in both texts, and not in the file.
	must(t, e.Add(`Outline { width: 7 }`))
	for i := range 2 {
		if fx := effectsOf(t, e, at(e, i)); len(fx) != 3 || fx[1].(textfx.Outline).Width != 7 {
			t.Errorf("text %d has %v", i, fx)
		}
	}
	if string(files["Torch.screen"].Data) != disk || e.Text() != text || !e.Dirty() {
		t.Error("a file has changed, or nothing is to be saved")
	}
	// Undo and redo are for the look.
	e.Undo()
	if len(effectsOf(t, e, at(e, 0))) != 2 || e.Dirty() || e.CanUndo() || !e.CanRedo() {
		t.Error("undo does not take the effect away")
	}
	e.Redo()

	// The screen waits.
	if err := e.Set("text", screen.StringValue("c")); err == nil || !strings.Contains(e.Message(), "finish the look Torch first") || e.Text() != text {
		t.Errorf("the screen has changed: %v", err)
	}
	if e.EditLook("Torch") == nil || e.DeleteLook("Torch") == nil || e.SaveLook("Other") == nil {
		t.Error("two looks at once")
	}

	// What breaks the screen or the look is refused.
	if err := sub.Change("", func(f *screen.File) *screen.Node { f.Root.Items = f.Root.Items[1:]; return nil }); err == nil {
		t.Error("the look works without its option")
	}
	if err := e.dropLookOption("heat"); err == nil || !strings.Contains(e.Message(), "a.screen sets heat") {
		t.Errorf("an option goes that a text sets: %v", err)
	}
	if err := e.Add("Divider {}"); err == nil {
		t.Error("a widget in a look")
	}

	// A hidden effect stays in the file, wherever it moves.
	sub.Select(sub.file.Root.Kids()[0])
	sub.toggleHidden(0)
	if fx := effectsOf(t, e, at(e, 0)); len(fx) != 2 || fx[0].(textfx.Outline).Width != 7 {
		t.Errorf("without the glow there are %v", fx)
	}
	must(t, sub.Shift(1))
	if !slices.Equal(sub.hidden, []int{1}) || len(effectsOf(t, e, at(e, 0))) != 2 {
		t.Errorf("after a move %v is hidden", sub.hidden)
	}
	sub.toggleHidden(1)
	sub.toggleHidden(0)
	e.Undo()
	if !slices.Equal(sub.hidden, nil) && len(sub.hidden) != 0 {
		t.Errorf("undo does not show it: %v", sub.hidden)
	}
	sub.toggleHidden(0)
	must(t, e.DoneLook())
	want := "Effects {\n    property heat: 0.6\n    Outline { width: 7 }\n    Glow { heat: heat; color: \"#ff5000\" }\n    Fill { colors: [\"#fff3b0\", \"#ff5000\"]; angle: 90 }\n}\n"
	if got := string(files["Torch.screen"].Data); got != want {
		t.Errorf("the file has\n%s", got)
	}
	if e.look != nil || e.Dirty() || e.Text() != text || len(effectsOf(t, e, at(e, 0))) != 3 || e.Message() != "Torch is saved." {
		t.Errorf("after Done: %s", e.Message())
	}
	must(t, e.Set("text", screen.StringValue("c")))

	// Cancel drops the changes.
	must(t, e.EditLook("Torch"))
	must(t, e.look.ed.Delete())
	must(t, e.CancelLook())
	if string(files["Torch.screen"].Data) != want || len(effectsOf(t, e, at(e, 0))) != 3 || e.look != nil {
		t.Error("Cancel leaves changes")
	}
	// Done without a change writes nothing, and keeps how the file is written.
	files["Torch.screen"].Data = []byte(disk)
	e.Refresh()
	must(t, e.EditLook("Torch"))
	must(t, e.DoneLook())
	if string(files["Torch.screen"].Data) != disk {
		t.Error("it writes the file in another form")
	}
}

// The changes of others are not lost.
func TestEditLook_ChangedOnDisk(t *testing.T) {
	const theirs = "Effects {\n    Fill { color: \"#00f\" }\n}\n"
	for _, gone := range []bool{false, true} {
		e := openMetal(t, inText("        Torch {}\n"))
		files := canSave(e)
		e.Select(at(e, 0))
		must(t, e.EditLook("Torch"))
		must(t, e.Add("Shine {}"))
		other := theirs
		if gone {
			other = ""
			delete(files, "Torch.screen")
		} else {
			files["Torch.screen"] = &fstest.MapFile{Data: []byte(theirs)}
		}
		e.Refresh() // as the watch does
		if len(effectsOf(t, e, at(e, 0))) != 3 {
			t.Error("the changes are gone")
		}
		if err := e.DoneLook(); !errors.Is(err, ErrChanged) || !strings.Contains(e.Message(), "on the disk") || e.look == nil {
			t.Fatalf("Done says %v, %s", err, e.Message())
		}
		if f := files["Torch.screen"]; (f == nil) != gone || f != nil && string(f.Data) != other {
			t.Error("it writes over the change")
		}
		must(t, e.DoneLook())
		if got := string(files["Torch.screen"].Data); !strings.Contains(got, "Shine") {
			t.Errorf("the second time it has\n%s", got)
		}
	}

	// Without changes here, theirs show.
	e := openMetal(t, inText("        Torch {}\n"))
	files := canSave(e)
	e.Select(at(e, 0))
	must(t, e.EditLook("Torch"))
	for _, bad := range []string{"Effects {", "Effects { Torch {} }", "Text {}"} {
		files["Torch.screen"] = &fstest.MapFile{Data: []byte(bad)}
		e.Refresh()
		if len(effectsOf(t, e, at(e, 0))) != 2 || e.look.ed.Err() != nil {
			t.Errorf("%s is taken over", bad)
		}
	}
	files["Torch.screen"] = &fstest.MapFile{Data: []byte(theirs)}
	e.Refresh()
	if fx := effectsOf(t, e, at(e, 0)); len(fx) != 1 || e.Dirty() {
		t.Errorf("the canvas has %v", fx)
	}
	must(t, e.CancelLook())
	if string(files["Torch.screen"].Data) != theirs {
		t.Error("Cancel writes")
	}
}

// What cannot be changed says why.
func TestEditLook_Refuses(t *testing.T) {
	e := openMetal(t, inText("        Gold {}\n"))
	files := canSave(e)
	for name, text := range map[string]string{
		"Broken": "Effects { Glow {", "Round": "Effects { Trip {} }", "Trip": "Effects { Round {} }", "Self": "Effects { Self {} }",
		"Panel": "Column {}", "Odd": "Effects { Nothing {} }",
	} {
		files[name+".screen"] = &fstest.MapFile{Data: []byte(text)}
	}
	files["Gold2.screen"] = &fstest.MapFile{Data: []byte("Gold { shine: 1 }\n")}
	e.Refresh()
	e.Select(at(e, 0))
	for name, want := range map[string]string{
		"Broken": "Broken.screen has a mistake", "Round": "contains itself", "Self": "contains itself", "Panel": "not a look", "Odd": "there is no widget Nothing",
		"Gold": "not a saved look", "None": "not a saved look",
	} {
		if err := e.EditLook(name); err == nil || !strings.Contains(err.Error(), want) || e.look != nil || e.Err() != nil || e.Message() == "" {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A file with a single look opens as a list.
	must(t, e.SetLook("Gold2"))
	must(t, e.EditLook("Gold2"))
	if e.look.ed.Dirty() || len(e.look.ed.file.Root.Kids()) != 1 {
		t.Error("it is changed already")
	}
	// A look that would contain itself is refused in the list too.
	files["Uses.screen"] = &fstest.MapFile{Data: []byte("Effects { Gold2 {} }")}
	if err := e.Add("Uses {}"); err == nil || !strings.Contains(e.Message(), "contains itself") {
		t.Errorf("%v, %s", err, e.Message())
	}
	must(t, e.CancelLook())

	e.WriteFile = func(name, _, _ string) error { return errors.New("read only") }
	if err := e.EditLook("Gold2"); err == nil || !strings.Contains(err.Error(), "read only") {
		t.Errorf("a folder that cannot be written: %v", err)
	}
	e.WriteFile = nil
	if e.EditLook("Gold2") == nil || e.newLook("Mine") == nil || e.DeleteLook("Gold2") == nil {
		t.Error("it changes looks without a function to write")
	}
}

func TestNewLook(t *testing.T) {
	for _, c := range []struct {
		name, text string
		do         func(e *Editor) error
		file, use  string
	}{
		{"from nothing", inText(""), func(e *Editor) error { return e.newLook("Mine") }, "Shadow", "Mine {}"},
		{"from effects", inText("        Glow {}\n        Gold {}\n"), func(e *Editor) error { return e.newLook("Mine") }, "Gold {}", "Mine {}"},
		{"a copy with settings", inText("        Glow {}\n        Gold { shine: 1; scale: 0.5 }\n"), func(e *Editor) error { return e.copyLook("Gold", "Mine") }, "Gold { shine: 1; scale: 0.5 }", "Glow {}\n        Mine {}"},
		{"a copy of another", inText("        Glow {}\n        Gold { shine: 1; scale: 0.5 }\n"), func(e *Editor) error { return e.copyLook("Copper", "Mine") }, "Copper { scale: 0.5 }", "Glow {}\n        Mine {}"},
		{"a copy of a form", inText("        Torch { heat: 1 }\n"), func(e *Editor) error { return e.copyLook("Torch", "Mine") }, "property heat: 0.6", "Mine { heat: 1 }"},
		{"a copy of another form", inText("        Gold {}\n"), func(e *Editor) error { return e.copyLook("Torch", "Mine") }, "property heat: 0.6", "Mine {}"},
	} {
		e := openMetal(t, c.text)
		files := canSave(e)
		e.Select(at(e, 0))
		if err := c.do(e); err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if f := files["Mine.screen"]; f == nil || !strings.Contains(string(f.Data), c.file) || !strings.Contains(e.Text(), c.use) || e.look == nil {
			t.Errorf("%s: the file has\n%s\nand the screen\n%s", c.name, f.Data, e.Text())
		}
		// Cancel leaves no trace.
		must(t, e.Add("Shine {}"))
		must(t, e.CancelLook())
		if e.Text() != c.text || files["Mine.screen"] != nil || e.CanUndo() || e.CanRedo() || e.Dirty() {
			t.Errorf("%s: Cancel leaves\n%s", c.name, e.Text())
		}
		// Done keeps it, and the screen has one step.
		must(t, c.do(e))
		must(t, e.Add("Shine {}"))
		must(t, e.DoneLook())
		if !strings.Contains(string(files["Mine.screen"].Data), "Shine") {
			t.Errorf("%s: Done does not write", c.name)
		}
		e.Undo()
		if e.Text() != c.text || e.CanUndo() {
			t.Errorf("%s: undo gives\n%s", c.name, e.Text())
		}
		if err := c.do(e); err == nil || !strings.Contains(err.Error(), "already something called Mine") {
			t.Errorf("%s: a second one: %v", c.name, err)
		}
	}

	// What was saved meanwhile stays.
	e := openMetal(t, inText(""))
	files := canSave(e)
	e.Select(at(e, 0))
	must(t, e.newLook("Mine"))
	must(t, e.WriteLook())
	e.Saved(e.Text())
	must(t, e.CancelLook())
	if files["Mine.screen"] == nil || !strings.Contains(e.Text(), "Mine {}") {
		t.Error("Cancel takes back what was saved")
	}
	// A tile's look is for the text, and Cancel gives it back the old one.
	e = openMetal(t, inText("        Gold {}\n"))
	canSave(e)
	e.Select(at(e, 0))
	must(t, e.editLookOf("Torch"))
	if e.Look().Type != "Torch" {
		t.Error("the text does not have the look")
	}
	must(t, e.CancelLook())
	if e.Text() != inText("        Gold {}\n") || e.CanUndo() {
		t.Errorf("Cancel leaves\n%s", e.Text())
	}
}

// An effect in a look gets the size that the text has, also with its options.
func TestEditLook_Unfold(t *testing.T) {
	e := openMetal(t, "Text {\n    property deep: 5\n    text: \"a\"\n    size: 32\n    Gold { edge: deep }\n}\n")
	canSave(e)
	e.Select(e.file.Root)
	was := effectsOf(t, e, e.file.Root)
	must(t, e.newLook("Mine"))
	must(t, e.look.ed.Unfold())
	if now := effectsOf(t, e, e.file.Root); fmt.Sprint(now) != fmt.Sprint(was) {
		t.Errorf("it looks different: %v, was %v", now, was)
	}
}

func TestEditLook_Options(t *testing.T) {
	e := openMetal(t, "Column {\n    Text { text: \"a\"; Torch {} }\n}\n")
	canSave(e)
	e.Select(at(e, 0))
	must(t, e.EditLook("Torch"))
	sub := e.look.ed
	glow := sub.file.Root.Kids()[0]
	sub.Select(glow)
	for _, c := range []struct{ prop, name, want string }{
		{"size", "", "needs a name"}, {"size", "Size", "small letter"}, {"size", "my size", "letters and digits"}, {"size", "heat", "already an option heat"},
		{"color", "primary", "one of the values of color"}, {"size", "id", "means something else"}, {"size", "reach", "needs a value"},
	} {
		if err := sub.asOption(c.prop, c.name, screen.Value{}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if got := sub.defaultOf(glow, "size"); got.Text != "8" {
		t.Errorf("the size without a setting is %v", got)
	}
	if got := sub.optionName(glow, "heat"); got != "glowHeat" {
		t.Errorf("the name is %s", got)
	}
	must(t, sub.asOption("size", "reach", screen.NumberValue(8)))
	must(t, sub.setOptionValue("reach", screen.NumberValue(20)))
	if got := effectsOf(t, e, at(e, 0))[0].(textfx.Glow).Size; got != 20 {
		t.Errorf("the size is %v", got)
	}
	must(t, e.DoneLook())
	own, _ := e.Props(at(e, 0, 0))
	if len(own) != 2 || own[1].Name != "reach" || own[1].Kind != screen.KindNumber || own[1].Doc == "" {
		t.Errorf("the look offers %+v", own)
	}
	e.Select(at(e, 0))
	must(t, e.setOption("", "reach", screen.NumberValue(3)))
	if got := effectsOf(t, e, at(e, 0))[0].(textfx.Glow).Size; got != 3 {
		t.Errorf("the text has %v", got)
	}
	must(t, e.setOption("", "reach", screen.Value{}))
	must(t, e.EditLook("Torch"))
	must(t, e.dropLookOption("reach"))
	if got := e.look.ed.Text(); !strings.Contains(got, "Glow { heat: heat; color: \"#ff5000\"; size: 20 }") || strings.Contains(got, "reach") {
		t.Errorf("without the option it is\n%s", got)
	}
}

func TestDeleteLook(t *testing.T) {
	e := openMetal(t, inText("        Torch {}\n"))
	files := canSave(e)
	files["a.screen"] = &fstest.MapFile{Data: []byte(e.Text())}
	e.Select(at(e, 0))
	refused := func(want string) {
		t.Helper()
		if err := e.DeleteLook("Torch"); err == nil || !strings.Contains(err.Error(), want) || files["Torch.screen"] == nil {
			t.Errorf("got %v, want %s", err, want)
		}
	}
	refused("a.screen uses Torch")
	must(t, e.SetLook("Gold"))
	refused("the saved a.screen still uses Torch")
	files["a.screen"] = &fstest.MapFile{Data: []byte(e.Text())}
	files["b.screen"] = &fstest.MapFile{Data: []byte("Text { Torch {} }")}
	refused("b.screen uses Torch")
	files["b.screen"] = &fstest.MapFile{Data: []byte("Text { Torch {")}
	refused("b.screen has a mistake and mentions Torch")
	delete(files, "b.screen")
	if e.DeleteLook("Gold") == nil || e.DeleteLook("a") == nil {
		t.Error("it deletes what is no saved look")
	}
	must(t, e.DeleteLook("Torch"))
	if files["Torch.screen"] != nil || slices.ContainsFunc(e.looks(), func(it Item) bool { return it.Name == "Torch" }) {
		t.Error("it is still there")
	}
	// Undo may bring back a text that needs it. That is a mistake in the file, and
	// no more.
	e.Undo()
	if e.Err() == nil || !e.CanRedo() {
		t.Error("the text has a look without a file")
	}
	e.Redo()
	must(t, e.Err())
}

// What a crash leaves is as before, also if the file is gone.
func TestLookDraft(t *testing.T) {
	e := openMetal(t, inText("        Torch {}\n"))
	files := canSave(e)
	e.Select(at(e, 0))
	must(t, e.EditLook("Torch"))
	if _, ok := e.LookDraft(); ok {
		t.Error("there is nothing to keep")
	}
	must(t, e.Add("Shine {}"))
	d, ok := e.LookDraft()
	if !ok || d.Name != "Torch" || d.Disk != string(files["Torch.screen"].Data) || !strings.Contains(d.Text, "Shine") {
		t.Fatalf("kept %+v", d)
	}
	for _, gone := range []bool{false, true} {
		e := openMetal(t, inText("        Gold {}\n"))
		files := canSave(e)
		if gone {
			delete(files, "Torch.screen")
		}
		e.SetText(inText("        Torch {}\n"))
		must(t, e.ResumeLook(d))
		must(t, e.Err())
		if !e.Dirty() || len(effectsOf(t, e, at(e, 0))) != 3 {
			t.Error("the changes are not there")
		}
		if err := e.DoneLook(); gone != (err != nil) {
			t.Errorf("gone %v: Done says %v", gone, err)
		}
		must(t, e.DoneLook())
		if !strings.Contains(string(files["Torch.screen"].Data), "Shine") {
			t.Error("the file does not have them")
		}
	}
	if err := e.ResumeLook(d); err == nil {
		t.Error("two at once")
	}
	must(t, e.CancelLook())
	if err := e.ResumeLook(LookDraft{Name: "Torch", Text: "Effects {"}); err == nil || e.look != nil {
		t.Error("a draft with a mistake")
	}
}
