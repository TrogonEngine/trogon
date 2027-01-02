package main

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/authoring/agents/plays"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

// TestPlays plays the runs that an agent saved. If the rules changed on
// purpose and a run no longer works, let the agent record it again.
func TestPlays(t *testing.T) {
	files, err := filepath.Glob("testdata/plays/*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("%d runs, %v", len(files), err)
	}
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			run, err := plays.Load(file)
			if err != nil {
				t.Fatal(err)
			}
			p := sit(t, t.TempDir())
			defer p.leave()
			if err := run.Play(p.app); err != nil {
				t.Error(err)
			}
		})
	}
}

// A mark brings everything back, also over a won level and in the menus.
func TestMark(t *testing.T) {
	p := sit(t, t.TempDir())
	defer p.leave()
	offer, ok := p.app.Resource[*agent.Playable]()
	if !ok {
		t.Fatal("the game offers nothing to agents")
	}
	see := func() string {
		data, err := json.Marshal(offer.See())
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	p.tap(platform.KeyDown)
	atTitle := see()
	title, err := offer.Mark()
	if err != nil {
		t.Fatal(err)
	}
	p.tap(platform.KeyUp, platform.KeyEnter)
	p.key(platform.KeyD, true)
	p.ticks(10)
	inPlay := see()
	play, err := offer.Mark()
	if err != nil {
		t.Fatal(err)
	}
	p.ticks(30)
	after := see()
	p.play.Flies, p.play.Keeper = p.play.Flies[:0], p.play.Gate
	p.ticks(1)
	if p.screen != cleared || p.done.Open != 2 {
		t.Fatalf("screen %v, %+v", p.screen, p.done)
	}
	for range 2 {
		if err := play(); err != nil {
			t.Fatal(err)
		}
		if got := see(); got != inPlay || p.done.Open != 1 {
			t.Errorf("came back to %s, want %s", got, inPlay)
		}
		if p.ticks(30); see() != after {
			t.Errorf("went on to %s, want %s", see(), after)
		}
	}
	p.key(platform.KeyD, false)
	if err := title(); err != nil {
		t.Fatal(err)
	}
	if got := see(); got != atTitle {
		t.Errorf("came back to %s, want %s", got, atTitle)
	}
}

// A wait or a test can name what is zero, false or empty now.
func TestSightTellsZeros(t *testing.T) {
	p := sit(t, t.TempDir())
	defer p.leave()
	offer, _ := p.app.Resource[*agent.Playable]()
	check := func(at, value string) {
		t.Helper()
		c, err := plays.Compile(&agent.PlayTest{At: at, Op: "eq", Value: json.RawMessage(value)})
		if err != nil {
			t.Fatal(err)
		}
		if met, err := c.Met(offer); err != nil || !met {
			t.Errorf("%v: %s, want %s", err, c.Unmet(), value)
		}
	}
	check("/chosen", "0")
	check("/notice", `""`)
	if err := p.begin(1); err != nil {
		t.Fatal(err)
	}
	check("/room/covered", "false")
	check("/room/fallen", "false")
}

// An agent sees no more than the screen shows: not the shades behind walls.
func TestSightIsFair(t *testing.T) {
	p := sit(t, t.TempDir())
	defer p.leave()
	if err := p.begin(1); err != nil {
		t.Fatal(err)
	}
	if r := p.see().(sight).Room; len(p.play.Shades) == 0 || len(r.Shades) != 0 || len(r.Map) != rowsShown {
		t.Errorf("%+v", r)
	}
}
