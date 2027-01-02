package studio

import (
	"image"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestOutputSeverityAndSearch(t *testing.T) {
	s := hierarchyStudio(t)
	o := &s.out
	o.log.clear()
	o.log.add(logInfo, "Game", "Câmera pronta")
	o.log.add(logWarn, "Game", "Câmera sem destino")
	o.log.add(logError, "Build", "undefined: player")
	o.log.add(logError, "Game", "Câmera ausente")
	s.openOutput(logTab)
	clickField(t, s, "output/find")
	for _, ch := range "camera" {
		s.outputText(ch)
	}
	s.paint(testSize)
	for field, want := range map[string]string{"output/all": "3", "output/level": "1", "output/errors": "1"} {
		if got := flowButton(t, s, field).value; got != want {
			t.Errorf("%s shows %s, want %s", field, got, want)
		}
	}
	clickField(t, s, "output/level")
	check := func(level logLevel, expected string) {
		t.Helper()
		lines, _ := o.log.find(o.level, o.find.text)
		if o.level != level || len(lines) != 1 || lines[0].text != expected {
			t.Fatal(level, lines)
		}
	}
	check(logWarn, "Câmera sem destino")
	clickField(t, s, "output/errors")
	check(logError, "Câmera ausente")
	clickField(t, s, "output/clear-search")
	if !o.typing || o.find.text != "" || o.level != logError {
		t.Fatal("clearing text changed the level")
	}
	s.outputText('z')
	clickField(t, s, "output/reset")
	if o.level != logInfo || o.find.text != "" || o.typing || o.scrolled {
		t.Fatal("reset did not restore all lines")
	}
	if lines, _ := o.log.find(o.level, o.find.text); len(lines) != 4 {
		t.Fatal("reset erased log data")
	}
}

func TestOutputProblemFiltersAreIndependent(t *testing.T) {
	s := hierarchyStudio(t)
	opt := s.options()
	opt.Language = langPortuguese
	s.prefs = &opt
	diag, ok := s.codeProblem(s.root, "game/main.go:23:14: undefined: player")
	if !ok {
		t.Fatal("compiler line")
	}
	o := &s.out
	hit := false
	o.live = []problem{diag, {key: "goal", where: "Goal", warn: true, text: "The 2D map cannot use this collider.", open: func() { hit = true }}}
	s.openOutput(problemsTab)
	snapshot := accessSnapshot(t, s)
	if !slices.ContainsFunc(snapshot.Controls, func(c AccessibleControl) bool { return c.Name == "main.go:23: undefined: player" }) {
		t.Fatal("translated a diagnostic")
	}
	clickField(t, s, "output/level")
	clickField(t, s, "output/find")
	for _, r := range "goal colisor" {
		s.outputText(r)
	}
	s.execute(platform.KeyEnter, false)
	if o.typing || o.problemFind.text != "goal colisor" || o.problemLevel != logWarn {
		t.Fatal("did not apply localized search")
	}
	s.paint(testSize)
	if !strings.HasPrefix(flowButton(t, s, "output/problem/goal").name, "Goal:") || flowButton(t, s, "output/all").value != "1" {
		t.Fatal("changed an object name")
	}
	clickField(t, s, "output/problem/goal")
	if !hit {
		t.Fatal("filtered action did not open its object")
	}
	clickField(t, s, "output/tab/Log")
	clickField(t, s, "output/errors")
	clickField(t, s, "output/tab/Problems")
	if o.problemLevel != logWarn || o.level != logError || o.problemFind.text != "goal colisor" || o.find.text != "" {
		t.Fatal("tab filters leaked")
	}
	clickField(t, s, "output/find")
	s.execute(platform.KeyEscape, false)
	if o.problemFind.text != "" || o.problemLevel != logWarn {
		t.Fatal("Esc should only clear the text")
	}
}

func TestOutputFilterLayout(t *testing.T) {
	s := hierarchyStudio(t)
	s.out.log.clear()
	for range maxLogLines {
		s.out.log.add(logWarn, "Game", "camera")
	}
	for _, lang := range []int{langEnglish, langPortuguese} {
		for _, width := range []int{960, 1160, 1440} {
			opt := s.options()
			opt.Language = lang
			if width == 960 {
				opt.HierarchyWidth, opt.InspectorWidth = 360, 420
			}
			s.prefs = &opt
			for _, tab := range []outputTab{logTab, problemsTab} {
				s.out.tab = tab
				*s.out.search() = startLine("camera")
				size := image.Pt(width, 600)
				s.paint(size)
				bounds := s.outputRect(size)
				var seen []button
				for _, b := range s.buttons {
					if !strings.HasPrefix(b.field, "output/") || b.bounds.Min.Y >= bounds.Max.Y {
						continue
					}
					if b.field == "output/follow" || b.name == "Live" {
						t.Fatal("unrequested live control")
					}
					if b.bounds.Empty() || !b.bounds.In(bounds) {
						t.Fatal("outside panel", b.field, b.bounds, bounds)
					}
					for _, a := range seen {
						if a.bounds.Overlaps(b.bounds) {
							t.Fatal("overlap", a.field, b.field, size)
						}
					}
					seen = append(seen, b)
				}
				for _, field := range []string{"output/find", "output/clear-search", "output/all", "output/level", "output/errors"} {
					flowButton(t, s, field)
				}
			}
		}
	}
}
