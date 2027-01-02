package studio

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/audio/audioscan"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func soundReport() *audioscan.Report {
	late, soon, loud := 180.0, 12.0, -21.5
	rep := &audioscan.Report{
		TickRate: 60, From: 1, To: 240,
		EventSounds: []audioscan.EventSound{
			{Event: audioscan.Event{Tick: 10, Name: "door_open"}, Verdict: audioscan.Heard, By: audioscan.ByEntity, Voice: 1, HeardLate: &soon},
			{Event: audioscan.Event{Tick: 150, Name: "footstep"}, Verdict: audioscan.Masked, By: audioscan.ByClip, Voice: 2},
			{Event: audioscan.Event{Tick: 70, Name: "pickup"}, Verdict: audioscan.NoSound},
			{Event: audioscan.Event{Tick: 200, Name: "bell"}, Verdict: audioscan.Heard, By: audioscan.ByClip, Voice: 3, HeardLate: &late},
		},
		Sounds: []audioscan.Voice{{Voice: 1, Clip: "door"}, {Voice: 2, Clip: "step", MaskedBy: 4}, {Voice: 3, Clip: "bell"}, {Voice: 4, Clip: "engine"}},
	}
	rep.Mix.LUFS = &loud
	for i := range 40 {
		rep.Mix.Timeline = append(rep.Mix.Timeline, audioscan.Bucket{Tick: uint64(1 + 6*i), RMS: -45 + float64(i%9)*4})
	}
	return rep
}

func TestSoundCheck(t *testing.T) {
	e := programStudio(t)
	a := e.view.w.App()
	open := func() { e.runCommand(findCommand(e.commandList(), "game.sound")) }
	open()
	e.paint(testSize)
	if e.sheet == nil || e.sheet.name != "sound" || !strings.Contains(sheetText(e), "no scenarios yet") {
		t.Fatal(e.status)
	}
	e.closeSheet()

	dir := filepath.Join(e.root, "game", "scenarios")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "walk.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	var ran string
	var fail error
	rep := soundReport()
	e.hearing.listen = func(_ context.Context, _, scenario string) (*audioscan.Report, error) {
		ran = scenario
		return rep, fail
	}
	open()
	clickField(t, e, "sheet/sound/game/scenarios/walk.json")
	if ran != "" || e.sheet == nil || e.sheet.name != "trust" {
		t.Fatal("it runs the program of the project: it must ask")
	}
	clickField(t, e, "sheet/trust/yes")
	until(t, e, a, "report", func() bool { return e.sheet != nil && e.sheet.name == "heard" })
	e.paint(testSize)
	if ran != filepath.Join(dir, "walk.json") || !strings.Contains(e.sheet.note, "3 of 4 events") {
		t.Fatal(ran, e.sheet.note)
	}
	var got []string
	for _, r := range e.sheet.all {
		if r.raw {
			got = append(got, r.icon+" "+r.label+" "+strings.Split(r.note, "    /    ")[0])
		}
	}
	want := "warning pickup no sound|warning footstep covered by engine|warning bell 180 ms late|check door_open 0.15 s"
	if strings.Join(got, "|") != want {
		t.Errorf("got  %s\nwant %s", strings.Join(got, "|"), want)
	}
	picture(t, e, "sound-check")

	// A failed scenario shows its report and why it failed.
	fail = errors.New("the door never opened")
	clickField(t, e, "sheet/foot/Check again")
	until(t, e, a, "second report", func() bool { return e.sheet != nil && e.sheet.name == "heard" })
	if !strings.Contains(e.sheet.problem, "door never opened") {
		t.Error(e.sheet.problem)
	}
	rep = nil
	clickField(t, e, "sheet/foot/Check again")
	until(t, e, a, "failure", func() bool { return e.hearing.cancel == nil })
	if e.sheet != nil || !strings.Contains(strings.ToLower(e.status), "door never opened") {
		t.Error(e.status)
	}

	// Esc stops one that runs.
	e.hearing.listen = func(ctx context.Context, _, _ string) (*audioscan.Report, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	e.checkSound("game/scenarios/walk.json")
	e.execute(platform.KeyEscape, false)
	until(t, e, a, "stop", func() bool { return e.hearing.cancel == nil })
	if e.sheet != nil || e.status != "Sound check stopped" {
		t.Error(e.status)
	}
}
