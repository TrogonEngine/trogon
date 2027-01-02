package main

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/screen/designer"
)

func write(t *testing.T, dir, name, text string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCheck(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "good.screen", `Row { Bar { hp: player.hp } }`)
	write(t, dir, "Bar.screen", `ProgressBar { property hp: 1; value: hp }`)
	var out strings.Builder
	if err := run([]string{"check", dir}, &out); err != nil || out.String() != "" {
		t.Fatalf("%v\n%s", err, &out)
	}
	write(t, dir, "bad.screen", "Column {\n    gap: wide\n}")
	write(t, dir, "wide.screen", `Row { Button { width: 900; text: "a" }; Button { width: 900; text: "b" } }`)
	write(t, dir, "broken.screen", `Row {`)
	err := run([]string{"check", "-json", dir + "/..."}, &out)
	for _, want := range []string{
		`"line":2,"column":10,"kind":"mistake","message":"gap takes a number, not wide"`, `"kind":"layout","message":"Button needs to be 1800 wide and has 1280"`, "broken.screen",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("want %s in\n%s", want, &out)
		}
	}
	if err == nil || err.Error() != "3 problems" {
		t.Errorf("got %v", err)
	}
}

func TestFormatDrawAndDocs(t *testing.T) {
	dir := t.TempDir()
	name := write(t, dir, "a.screen", "Column{gap:4 // x\nText{text:\"a\"}}")
	if err := run([]string{"fmt", dir}, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(name); string(got) != "Column {\n    gap: 4 // x\n    Text { text: \"a\" }\n}\n" {
		t.Errorf("got %s", got)
	}
	to := filepath.Join(dir, "a.png")
	if err := run([]string{"draw", "-size", "200x100", "-scale", "2", "-o", to, name}, nil); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(to)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if c, err := png.DecodeConfig(f); err != nil || c.Width != 400 || c.Height != 200 {
		t.Errorf("got %v, %v", c, err)
	}
	var out strings.Builder
	if err := run([]string{"docs"}, &out); err != nil || !strings.Contains(out.String(), "## ProgressBar") {
		t.Error("the reference is incomplete")
	}
	for _, args := range [][]string{nil, {"what"}, {"draw"}, {"edit"}, {"draw", "-size", "x", name}, {"check", "-size", "0x1"}, {"fmt", filepath.Join(dir, "no.screen")}} {
		if run(args, &out) == nil {
			t.Errorf("%v: want an error", args)
		}
	}
}

func TestSaveDoesNotOverwriteOthers(t *testing.T) {
	name := write(t, t.TempDir(), "a.screen", "Column {}\n")
	ed, err := open(name, false)
	if err != nil {
		t.Fatal(err)
	}
	ed.Select(ed.File().Root)
	save := saver(ed, name)
	read := func() string { b, _ := os.ReadFile(name); return string(b) }
	if err := ed.Set("gap", screen.NumberValue(2)); err != nil {
		t.Fatal(err)
	}
	save()
	if read() != ed.Text() || ed.Dirty() {
		t.Fatalf("not saved: %s", read())
	}
	write(t, filepath.Dir(name), "a.screen", "Row {}\n")
	if err := ed.Set("gap", screen.NumberValue(3)); err != nil {
		t.Fatal(err)
	}
	save()
	if read() != "Row {}\n" || ed.Message() == "" {
		t.Error("it replaced another change without asking")
	}
	save()
	if read() != ed.Text() {
		t.Error("the second time does not save")
	}
}

// The files in the guide are right, with the forms for games.
func TestGuide(t *testing.T) {
	guide, err := os.ReadFile("../../presentation/ui/docs/SCREENS.md")
	if err != nil {
		t.Fatal(err)
	}
	dir, count := t.TempDir(), 0
	for _, block := range strings.Split(strings.ReplaceAll(string(guide), "\r\n", "\n"), "```qml\n// ")[1:] {
		name, rest, _ := strings.Cut(block, "\n")
		src, _, _ := strings.Cut(rest, "```")
		write(t, dir, name, src)
		count++
	}
	write(t, dir, "form.screen", `Column { Field { label: "Name"; value: user.name }; Text { text: "Level 3"; Lava { heat: 0.8 } } }`)
	var out strings.Builder
	if err := run([]string{"check", "-game", dir}, &out); err != nil || count != 6 {
		t.Errorf("%d files: %v\n%s", count, err, &out)
	}
	if err := run([]string{"check", filepath.Join(dir, "hud.screen")}, &out); err == nil {
		t.Error("the forms for games are there without -game")
	}
}

// A look that is saved is a form that the other screens of the folder can use.
func TestSaveLook(t *testing.T) {
	dir := t.TempDir()
	name := write(t, dir, "a.screen", "Text { text: \"a\"; Gold { scale: 0.5 } }\n")
	ed, err := open(name, false)
	if err != nil {
		t.Fatal(err)
	}
	ed.WriteFile = designer.Folder(dir)
	ed.Select(ed.File().Root)
	if err := ed.SaveLook("ThinGold"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "ThinGold.screen")); string(got) != "Effects {\n    Gold { scale: 0.5 }\n}\n" {
		t.Errorf("got %s", got)
	}
	if !strings.Contains(ed.Text(), "ThinGold {}") {
		t.Errorf("the text has %s", ed.Text())
	}

	// Saving the screen saves a look that is being changed, too.
	if err := ed.EditLook("ThinGold"); err != nil {
		t.Fatal(err)
	}
	if err := ed.Add("Shine {}"); err != nil {
		t.Fatal(err)
	}
	saver(ed, name)()
	for file, want := range map[string]string{"ThinGold.screen": "Shine", "a.screen": "ThinGold"} {
		if got, _ := os.ReadFile(filepath.Join(dir, file)); !strings.Contains(string(got), want) || ed.Dirty() {
			t.Errorf("%s holds %s", file, got)
		}
	}
}
