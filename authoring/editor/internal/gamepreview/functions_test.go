package gamepreview

import (
	"context"
	"encoding/binary"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/internal/framepipe"
)

const liveGame = `package main
import (
	"context"
	"encoding/binary"
	"errors"
	"image"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/authoring/editor/preview"
	"github.com/trogonengine/trogon/content/plugin/livego"
	"preview.test/game/rules"
)
func main() {
	app := core.NewApp()
	check := func(n uint64) error {
		if n == 0 { return errors.New("counter reset") }
		return nil
	}
	move,err := livego.Bind("game.move", rules.Move, check)
	if err != nil { panic(err) }
	tick,err := livego.Bind("game.tick", rules.Tick, check)
	if err != nil { panic(err) }
	workers,err := livego.Attach(app, move, tick)
	if err != nil { panic(err) }
	var x, frames uint64
	if err := preview.Run(app, func(img *image.RGBA) error {
		x,err = move.Step(context.Background(),x)
		if err != nil {return err}
		frames,err = tick.Step(context.Background(),frames)
		if err != nil {return err}
		binary.LittleEndian.PutUint64(img.Pix,x)
		binary.LittleEndian.PutUint64(img.Pix[8:],frames)
		return nil
	}, workers...); err != nil { panic(err) }
}
`

type liveSession struct {
	dir       string
	write     func(string, string)
	wait      func(string, func(Status) bool) Status
	x, frames uint64
}

func startLiveGame(t *testing.T, files map[string]string) *liveSession {
	t.Helper()
	if testing.Short() {
		t.Skip("builds a game and native workers")
	}
	dir := fixture(t)
	rules := filepath.Join(dir, "rules")
	if err := os.Mkdir(rules, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(name, src string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path+".tmp", []byte(src), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(path+".tmp", path); err != nil {
			t.Fatal(err)
		}
	}
	write("main.go", liveGame)
	for file, src := range files {
		write(file, src)
	}
	cfg := Config{Dir: dir, LiveFunctions: rules, Project: t.TempDir()}
	size := image.Pt(12, 12)
	h, err := Start(t.Context(), cfg, size)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := h.Close(); err != nil {
			t.Error(err)
		}
	})
	session := &liveSession{dir: dir, write: write}
	session.wait = func(label string, ready func(Status) bool) Status {
		t.Helper()
		until := time.Now().Add(60 * time.Second)
		for {
			s, img := h.Poll(size, nil)
			if s.Problem != "" || time.Now().After(until) {
				t.Fatalf("%s: %+v", label, s)
			}
			if img != nil && len(s.Workers) == 2 && ready(s) {
				session.x = binary.LittleEndian.Uint64(img.Pix)
				session.frames = binary.LittleEndian.Uint64(img.Pix[8:])
				return s
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	return session
}

func TestLiveFunctionsKeepGameAndOtherWorker(t *testing.T) {
	const move = "package rules\nfunc Move(n uint64) uint64 { return "
	g := startLiveGame(t, map[string]string{
		"rules/move.go": move + "n+1 }",
		"rules/tick.go": "package rules\nfunc Tick(n uint64) uint64 { return n+1 }",
	})
	write, wait := g.write, g.wait
	initial := wait("initial workers", func(s Status) bool {
		return s.Workers[0].Generation == 1 && s.Workers[1].Generation == 1
	})
	if g.x != g.frames || g.frames == 0 {
		t.Fatalf("initial calls lost or duplicated: %d vs %d", g.x, g.frames)
	}
	// A broken sibling in the same Go package must neither poison this
	// function's compilation nor force the game to restart.
	write("rules/tick.go", "package rules\nfunc Tick(")
	wait("broken sibling", func(s Status) bool { return s.Workers[1].Problem != "" })
	write("rules/move.go", move+"n+2 }")
	changed := wait("first replacement", func(s Status) bool { return s.Workers[0].Generation == 2 })
	if changed.PID != initial.PID || changed.Workers[0].PID == initial.Workers[0].PID ||
		changed.Workers[1].PID != initial.Workers[1].PID || changed.Workers[1].Generation != 1 || g.x <= g.frames {
		t.Fatalf("unexpected replacement: before %+v, after %+v, x=%d, frames=%d", initial, changed, g.x, g.frames)
	}
	wasX, wasFrames := g.x, g.frames
	write("rules/move.go", move+"0 }")
	rejected := wait("rejected state", func(s Status) bool { return strings.Contains(s.Workers[0].Problem, "counter reset") })
	if rejected.Workers[0].PID != changed.Workers[0].PID || rejected.Workers[0].Generation != 2 ||
		g.x-wasX != 2*(g.frames-wasFrames) || g.frames <= wasFrames {
		t.Fatalf("rejected edit changed live state: %+v, x=%d, frames=%d", rejected, g.x, g.frames)
	}
	wasX, wasFrames = g.x, g.frames
	write("rules/move.go", "package rules\nfunc Move(n uint64) uint64 { for {} }")
	stuck := wait("wedged candidate", func(s Status) bool {
		return strings.Contains(s.Workers[0].Problem, "deadline exceeded")
	})
	if stuck.Workers[0].PID != changed.Workers[0].PID || g.x-wasX != 2*(g.frames-wasFrames) || g.frames <= wasFrames {
		t.Fatalf("lost state after timeout: %+v, x=%d, frames=%d", stuck, g.x, g.frames)
	}
}

func TestLiveFunctionsShareSourceAndHelpers(t *testing.T) {
	const file = "rules/steps.go"
	const src = `package rules
import (
	count "math/bits"
	"strings"
)
func Move(n uint64) uint64 { return advance(n) }
func advance(n uint64) uint64 { return add(n, stride()) }
func stride() uint64 { return uint64(count.OnesCount(1)) }
func Tick(n uint64) uint64 { return add(n, uint64(strings.Count("x", "x"))) }
func add(n, amount uint64) uint64 { return n + amount }
`
	g := startLiveGame(t, map[string]string{file: src})
	stable := func(s Status) bool {
		for _, w := range s.Workers {
			if w.Ready || w.Building || w.Problem != "" {
				return false
			}
		}
		return true
	}
	initial := g.wait("same-file workers", func(s Status) bool {
		return stable(s) && s.Workers[0].Generation == 1 && s.Workers[1].Generation == 1
	})
	if g.x != g.frames || g.frames == 0 {
		t.Fatalf("lost initial steps: %d vs %d", g.x, g.frames)
	}
	// A transitive helper edit moves the other function's source position.
	changed := strings.Replace(src, "return uint64(count.OnesCount(1))", "\nreturn uint64(count.OnesCount(3))\n", 1)
	g.write(file, changed)
	moved := g.wait("transitive helper", func(s Status) bool {
		return stable(s) && s.Workers[0].Generation >= 2
	})
	if moved.PID != initial.PID || moved.Workers[0].PID == initial.Workers[0].PID ||
		moved.Workers[1].PID != initial.Workers[1].PID || moved.Workers[1].Generation != 1 || g.x <= g.frames {
		t.Fatalf("unexpected replacement %+v -> %+v (%d vs %d)", initial, moved, g.x, g.frames)
	}
	wasX, wasFrames := g.x, g.frames
	// Rejected candidates never become the baseline for a same-source save.
	g.write(file, strings.Replace(changed, "return advance(n)", "return 0", 1))
	rejected := g.wait("same-file rejection", func(s Status) bool {
		return strings.Contains(s.Workers[0].Problem, "counter reset")
	})
	g.write(file, changed)
	reverted := g.wait("revert to accepted source", stable)
	if rejected.Workers[0].PID != moved.Workers[0].PID || reverted.Workers[0].PID != moved.Workers[0].PID ||
		reverted.Workers[1].PID != initial.Workers[1].PID || g.x-wasX != 2*(g.frames-wasFrames) {
		t.Fatalf("failed update changed the game %+v, %+v", rejected, reverted)
	}
	g.write(file, strings.Replace(changed, "return n + amount", "return n + amount + 1", 1))
	both := g.wait("shared helper", func(s Status) bool {
		return stable(s) && s.Workers[0].Generation >= 3 && s.Workers[1].Generation >= 2
	})
	if both.PID != initial.PID || both.Workers[0].Generation != 3 || both.Workers[1].Generation != 2 ||
		both.Workers[0].PID == moved.Workers[0].PID || both.Workers[1].PID == moved.Workers[1].PID {
		t.Fatalf("shared change did not update exactly both dependents %+v", both)
	}
}

func TestLiveFunctionsExampleManualRebuild(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the Studio flight example")
	}
	dir, err := filepath.Abs("../../../../examples/livego")
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{Dir: dir, LiveFunctions: filepath.Join(dir, "rules"), Project: t.TempDir()}
	size := image.Pt(160, 90)
	ctx, stop := context.WithTimeout(t.Context(), 60*time.Second)
	defer stop()
	g, _, s, err := launch(ctx, cfg, size)
	if err != nil {
		t.Fatal(err)
	}
	defer g.close()
	var steer, lift uint32
	for {
		if len(s.Workers) != 2 || s.Workers[0].Problem != "" || s.Workers[1].Problem != "" {
			t.Fatalf("unexpected example workers %+v", s.Workers)
		}
		a, b := s.Workers[0], s.Workers[1]
		var cmd framepipe.Command
		if steer == 0 && a.Generation == 1 && b.Generation == 1 {
			steer, lift = a.PID, b.PID
			cmd = framepipe.Command{Slot: 1, Action: framepipe.Rebuild, PID: steer, Generation: 1}
		}
		if a.Generation == 2 {
			if steer == 0 || a.PID == steer || b.PID != lift || b.Generation != 1 {
				t.Fatalf("manual rebuild changed the wrong workers %+v", s.Workers)
			}
			return
		}
		time.Sleep(time.Second / 60)
		_, s.Workers, err = g.frame(ctx, size, nil, nil, cmd)
		if err != nil {
			t.Fatal(g.diagnostic("example", err))
		}
	}
}

func TestLiveImportedHelpers(t *testing.T) {
	const direct = `package boost
import "preview.test/game/tuning"
func Advance(n uint64) uint64 { return n + tuning.Step() }
`
	const schema = "package model\ntype Counter = uint64"
	const step = "package tuning\nfunc Step() uint64 { return "
	// Both rules share a file. The helpers and their transitive dependencies
	// are siblings of rules, inside the ordinary whole-game watch tree.
	g := startLiveGame(t, map[string]string{
		"rules/steps.go": `package rules
import (
	"preview.test/game/model"
	speed "preview.test/game/boost"
)
func Move(n model.Counter) model.Counter { return model.Counter(speed.Advance(uint64(n))) }
func Tick(n uint64) uint64 { return n + 1 }
`,
		"boost/speed.go":   direct,
		"model/counter.go": schema,
		"tuning/step.go":   step + "1 }",
		"next/step.go":     step + "4 }",
	})
	await := func(label string, generation uint64) Status {
		t.Helper()
		return g.wait(label, func(s Status) bool {
			w := s.Workers[0]
			return w.Generation >= generation && !w.Ready && !w.Building && w.Problem == "" && s.Workers[1].Generation > 0
		})
	}
	initial := await("imported workers", 1)
	unchanged := func(s Status, generation uint64) {
		t.Helper()
		if s.PID != initial.PID || s.Workers[0].Generation != generation || s.Workers[1].PID != initial.Workers[1].PID ||
			s.Workers[1].Generation != 1 || s.Workers[1].Problem != "" {
			t.Fatalf("unrelated change %+v -> %+v", initial, s)
		}
	}
	g.write("tuning/step.go", step+"2 }")
	moved := await("transitive import changed", 2)
	unchanged(moved, 2)
	if g.x <= g.frames || moved.Workers[0].PID == initial.Workers[0].PID {
		t.Fatalf("helper did not update motion: %+v x=%d ticks=%d", moved, g.x, g.frames)
	}

	wasX, wasFrames := g.x, g.frames
	g.write("tuning/step.go", step+"missing }")
	broken := g.wait("broken imported source", func(s Status) bool { return strings.Contains(s.Workers[0].Problem, "missing") })
	unchanged(broken, 2)
	if broken.Workers[0].PID != moved.Workers[0].PID || g.frames <= wasFrames || g.x-wasX != 2*(g.frames-wasFrames) {
		t.Fatalf("failed build lost accepted state: %+v", broken)
	}
	g.write("tuning/step.go", step+"3 }")
	fixed := await("fixed helper", 3)
	unchanged(fixed, 3)

	// The layout has the same width, but using a new named type is an ABI
	// change. The old game must never consume that candidate's state.
	wasX, wasFrames = g.x, g.frames
	g.write("model/counter.go", "package model\ntype Counter uint64")
	rejected := g.wait("schema rejected", func(s Status) bool { return strings.Contains(s.Workers[0].Problem, "incompatible gameplay state") })
	unchanged(rejected, 3)
	if rejected.Workers[0].PID != fixed.Workers[0].PID || g.x-wasX != 3*(g.frames-wasFrames) {
		t.Fatalf("incompatible worker changed the game: %+v", rejected)
	}
	g.write("model/counter.go", schema)
	unchanged(await("schema restored", 3), 3)

	g.write("boost/speed.go", strings.Replace(direct, "/tuning", "/next", 1))
	unchanged(await("new dependency", 4), 4)
	g.write("next/step.go", step+"5 }")
	unchanged(await("new dependency watched", 5), 5)
	source := filepath.Join(g.dir, "next", "step.go")
	if err := os.Rename(source, source+".disabled"); err != nil {
		t.Fatal(err)
	}
	missing := g.wait("temporarily missing helper", func(s Status) bool { return s.Workers[0].Problem != "" })
	unchanged(missing, 5)
	g.write("next/step.go", step+"6 }")
	unchanged(await("restored helper", 6), 6)
}

func TestLiveSharedHostImportRebuildsGame(t *testing.T) {
	const helper = `package shared
import _ "embed"
//go:embed settings.txt
var setting string
func Advance(n uint64) uint64 { return n + uint64(len(setting)) + `
	g := startLiveGame(t, map[string]string{
		"main.go": strings.Replace(liveGame, `"context"`, `"context"; _ "preview.test/game/shared"`, 1),
		"rules/steps.go": `package rules
import "preview.test/game/shared"
func Move(n uint64) uint64 { return shared.Advance(n) }
func Tick(n uint64) uint64 { return n+1 }
`,
		"shared/advance.go":   helper + "1 }",
		"shared/settings.txt": "",
	})
	first := g.wait("shared dependency", func(s Status) bool { return s.Workers[0].Generation == 1 })
	g.write("shared/advance.go", helper+"2 }")
	second := g.wait("rebuilt host package", func(s Status) bool { return s.PID != first.PID && s.Workers[0].Generation == 1 })
	if g.x != 2*g.frames {
		t.Fatalf("rebuilt host did not use changed helper: %d / %d", g.x, g.frames)
	}
	g.write("shared/settings.txt", "A")
	g.wait("shared embedded asset", func(s Status) bool { return s.PID != second.PID && s.Workers[0].Generation == 1 })
	if g.x != 3*g.frames {
		t.Fatalf("rebuilt host did not use embedded asset: %d / %d", g.x, g.frames)
	}
}
