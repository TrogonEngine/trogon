package studio

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/testing/playtest"
)

func TestAgentPlaytestTemplates(t *testing.T) {
	for _, tc := range []struct{ template, mode string }{{"lift", "3d"}, {"platformer", "2d"}, {"first-person", "3d"}} {
		t.Run(tc.template, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "project")
			logicCheck(t, project.CreateFrom(root, "Play", tc.template))
			file := filepath.Join(root, project.FirstScene)
			before, err := os.ReadFile(file)
			logicCheck(t, err)
			run := func() AgentReport {
				r, err := PlaytestScene(t.Context(), root, project.FirstScene, tc.mode, 900)
				logicCheck(t, err)
				return r
			}
			rep := run()
			if tc.template == "lift" {
				if len(rep.Findings) != 0 || rep.Player != "" || rep.Ticks != 900 {
					t.Fatal(rep)
				}
				logicCheck(t, os.WriteFile(filepath.Join(root, "scripts/lift.tmod"), []byte("var count=0\nfunc update(){count+=1\nif count==73 { y=1/0 }}"), 0600))
				rep = run()
				if rep.Failures != 1 || len(rep.Findings) != 1 || rep.Findings[0].Source == nil || rep.Findings[0].Source.Line != 3 || rep.Findings[0].Source.Column < 1 || rep.Findings[0].Kind != playtest.Crash || rep.Ticks != 73 || rep.Findings[0].Unstable || !strings.Contains(rep.Findings[0].Detail, "scripts/lift.tmod: update: line 3") {
					t.Fatal(rep)
				}
			} else {
				if rep.Player != "Player" || rep.Cells < 2 || rep.Ticks < 900 {
					t.Fatal(rep)
				}
				for _, f := range rep.Findings {
					if f.Kind == playtest.Crash || f.Severity != "review" || f.Unstable {
						t.Fatal(f)
					}
				}
			}
			if got := run(); !reflect.DeepEqual(got, rep) {
				t.Fatal("different reports", rep, got)
			}
			after, err := os.ReadFile(file)
			logicCheck(t, err)
			if string(before) != string(after) {
				t.Fatal("changed the scene")
			}
		})
	}
}
func TestAgentPlaytestCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := PlaytestScene(ctx, t.TempDir(), "a.scene", "3d", 100); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestAgentPlaytestGoal(t *testing.T) {
	root := filepath.Join(t.TempDir(), "play")
	logicCheck(t, project.CreateFrom(root, "Play", "platformer"))
	r, err := PlaytestScene(t.Context(), root, project.FirstScene, "2d", AgentTicks)
	logicCheck(t, err)
	if r.Goal == nil || r.Goal.Tick < 1 || r.Failures != 0 {
		t.Fatal(r)
	}
	for _, f := range r.Findings {
		if f.Kind == playtest.Unreached {
			t.Fatal("reached goal reported missing")
		}
	}
	// The winning input sequence must actually finish the same level.
	g := &agentGame{ctx: t.Context(), flat: true}
	g.app = newAgentApp()
	logicCheck(t, g.app.Start())
	defer func() { logicCheck(t, g.stop()); logicCheck(t, g.app.Shutdown()) }()
	g.saved, err = project.ReadSaved(g.app, root, project.FirstScene)
	logicCheck(t, err)
	logicCheck(t, g.start())
	for _, h := range r.Goal.Inputs {
		for range h.Ticks {
			logicCheck(t, g.Step(h.Input))
		}
	}
	if !g.ReachedArea("Goal") || int(g.play.Tick) != r.Goal.Tick {
		t.Fatal(r.Goal, g.play.Tick)
	}
	e, _ := openViews(t, root, project.FirstScene)
	defer func() { logicCheck(t, e.scene.Document.Close()) }()
	if !e.flat {
		e.execute(keyFlat, false)
	}
	e.frameMap(testSize)
	e.showAgentReport(&r)
	e.paint(testSize)
	saveLayer(t, e, "agent-platformer.png")
	clickField(t, e, "sheet/agent-report/goal")
	if e.sheet.name != "agent-goal" || len(e.sheet.rows("")) != len(r.Goal.Inputs) {
		t.Fatal(e.sheet)
	}
}

func TestAgentPlaytestSetupErrors(t *testing.T) {
	root := filepath.Join(t.TempDir(), "play")
	logicCheck(t, project.CreateFrom(root, "Play", "lift"))
	for _, tc := range []struct {
		mode  string
		ticks int
	}{{"other", 1}, {"2d", 0}, {"3d", 36001}} {
		r, err := PlaytestScene(t.Context(), root, project.FirstScene, tc.mode, tc.ticks)
		if err == nil || r.Error == "" || r.Ticks != 0 {
			t.Fatal(r)
		}
	}
	logicCheck(t, os.WriteFile(filepath.Join(root, "scripts/lift.tmod"), []byte("func update() { x = }"), 0600))
	r, err := PlaytestScene(t.Context(), root, project.FirstScene, "3d", 1)
	if err == nil || r.Error == "" || r.Source == nil || r.Source.File != "scripts/lift.tmod" || r.Source.Line != 1 {
		t.Fatal(r, err)
	}
}

func TestAgentPlaytestImmobilePlayer(t *testing.T) {
	root := filepath.Join(t.TempDir(), "game")
	logicCheck(t, project.CreateFrom(root, "Test", "platformer"))
	file := filepath.Join(root, project.FirstScene)
	data, err := os.ReadFile(file)
	logicCheck(t, err)
	stuck := strings.Replace(string(data), `"map2d.movement": {}`, `"map2d.movement": {"speed":0,"jump_speed":0}`, 1)
	logicCheck(t, os.WriteFile(file, []byte(stuck), 0600))
	r, err := PlaytestScene(t.Context(), root, project.FirstScene, "2d", 900)
	logicCheck(t, err)
	if r.Failures != 1 || len(r.Findings) != 2 {
		t.Fatal(r)
	}
	f, goal := r.Findings[0], r.Findings[1]
	if f.Kind != playtest.Stuck || f.Severity != "failure" || f.Unstable || f.Tick == 0 || len(f.Inputs) == 0 || !reflect.DeepEqual(f.Seeds, r.Seeds) {
		t.Fatal(f)
	}
	if goal.Kind != playtest.Unreached || goal.Severity != "review" || goal.Steps != 900 || goal.Tick != 0 || r.Goal != nil {
		t.Fatal(goal)
	}
}
