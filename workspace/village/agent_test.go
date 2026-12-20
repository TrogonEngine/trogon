package main

import (
	"bytes"
	"encoding/json"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/core"
	"github.com/trogonengine/worlds/life"
)

func TestLiteNoSideEffects(t *testing.T) {
	g := start(t, allOptions)
	before := encoded(t, g)
	const messages = `{"jsonrpc":"2.0","method":"tools/call","params":{"name":"pineford","arguments":{"op":"drop"}}}
{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"pineford","arguments":{"op":"load","path":"/tmp/other"}}}
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"pineford","arguments":{"op":"step","ticks":36001}}}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"pineford","arguments":{"op":"save"}}}
{"jsonrpc":"2.0","id":4,"method":"tools/list"}`
	var out bytes.Buffer
	if err := serve(g, "", 0, strings.NewReader(messages), &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 4 || !strings.Contains(lines[0], "-32602") || !strings.Contains(lines[1], "isError") || !strings.Contains(lines[2], "isError") {
		t.Fatal(out.String())
	}
	if strings.Contains(lines[3], `"map"`) || strings.Contains(lines[3], `"save"`) {
		t.Fatal("unavailable tools advertised")
	}
	if !bytes.Equal(before, encoded(t, g)) {
		t.Fatal("unexpected mutation")
	}
}

func TestLiteGatesRequireResidents(t *testing.T) {
	for _, opts := range []life.Options{{}, {PersistentDrops: true}} {
		a := playerAgent{game: start(t, opts)}
		before := encoded(t, a.game)
		for _, op := range []string{"close", "open"} {
			if _, err := a.perform(action{Op: op, Target: "landmark/1"}); err == nil {
				t.Fatal("unexpected gate access", op)
			}
		}
		if !bytes.Equal(before, encoded(t, a.game)) {
			t.Fatal("disabled gate changed the save")
		}
	}
}

func TestLiteMapBudget(t *testing.T) {
	a := playerAgent{game: start(t, allOptions)}
	cmd := action{Op: "map"}
	if _, err := a.perform(cmd); err == nil {
		t.Fatal("map without opt-in")
	}
	a.interval = time.Hour
	first, err := a.perform(cmd)
	if err != nil {
		t.Fatal(err)
	}
	data := first["data"].([]byte)
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width != 160 || cfg.Height != 160 {
		t.Fatal(cfg, err)
	}
	if _, err = a.perform(cmd); err == nil {
		t.Fatal("capture over budget")
	}
	ticks := stepsPerSecond
	before := a.game.town.Time()
	if _, err = a.perform(action{Op: "step", Ticks: &ticks}); err != nil || a.game.town.Time() != before+1 {
		t.Fatal("map limit blocked simulation", err)
	}
	a.nextMap = time.Time{}
	if _, err = a.perform(cmd); err != nil {
		t.Fatal(err)
	}
}

func TestLiteWalkAndLoad(t *testing.T) {
	a := playerAgent{game: start(t, allOptions), slot: filepath.Join(t.TempDir(), "test.save")}
	for _, cmd := range []action{{Op: "talk"}, {Op: "drop"}, {Op: "walk", Target: "landmark/1"}, {Op: "save"}} {
		if _, err := a.perform(cmd); err != nil {
			t.Fatal(err)
		}
	}
	g := a.game
	if g.player != g.net.Landmarks[2].Cell || len(g.town.Errands()) != 1 {
		t.Fatal("route or delivery missing")
	}
	before := encoded(t, g)
	if err := os.WriteFile(a.slot, bytes.Repeat([]byte{'x'}, maxSlotBytes+1), 0600); err != nil {
		t.Fatal(err)
	}
	if g.load(a.slot) == nil || g.save(a.slot) == nil || !bytes.Equal(before, encoded(t, g)) {
		t.Fatal("invalid slot disturbed live state")
	}
}

func TestInterruptedWrite(t *testing.T) {
	// Stop after data has been synced but before the atomic rename.
	if path := os.Getenv("PINEFORD_INTERRUPT_PATH"); path != "" {
		g := start(t, allOptions)
		g.talk()
		err := core.WriteFileAtomicChecked(path, encoded(t, g), func() error { os.Exit(42); return nil })
		t.Fatal(err)
	}
	slot := filepath.Join(t.TempDir(), "campaign")
	g := start(t, allOptions)
	if err := g.save(slot); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestInterruptedWrite$")
	cmd.Env = append(os.Environ(), "PINEFORD_INTERRUPT_PATH="+slot)
	if err := cmd.Run(); err == nil || cmd.ProcessState.ExitCode() != 42 {
		t.Fatal(err)
	}
	want := encoded(t, g)
	g.talk()
	if err := g.load(slot); err != nil || !bytes.Equal(want, encoded(t, g)) {
		t.Fatal("lost valid slot", err)
	}
}

func TestLiteDisabledDefaults(t *testing.T) {
	g := start(t, life.Options{})
	part, err := g.observation()
	if err != nil {
		t.Fatal(err)
	}
	var state struct {
		Residents []life.Actor
		Items     []life.Item
		Seconds   uint64
	}
	if err = json.Unmarshal([]byte(part["text"].(string)), &state); err != nil || len(state.Residents)+len(state.Items) != 0 || state.Seconds != 0 {
		t.Fatal(err, state)
	}
	if n := testing.AllocsPerRun(1000, func() { g.tick(0, 0) }); n != 0 {
		t.Fatal(n, "idle allocations")
	}
}
