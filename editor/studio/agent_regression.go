package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/trogonengine/trogon/assets"

	"github.com/trogonengine/trogon/core/contracts/agent"
)

// Regression checks use recorded game inputs only. Never persist raw
// requests, session identifiers, frame pixels or arbitrary client commands.
type regression struct {
	Scene string         `json:"scene"`
	Mode  string         `json:"mode"`
	Moves []historyEntry `json:"moves"`
}

type CheckResult struct {
	File   string       `json:"file"`
	Passed bool         `json:"passed"`
	Tick   uint64       `json:"tick"`
	Reason string       `json:"reason,omitempty"`
	Source *AgentSource `json:"source,omitempty"`
}

func (r *agentReplay) saveTest(root, scene string) (string, error) {
	if reason := r.replayLimit(); reason != "" {
		return "", errors.New(reason)
	}
	test := regression{Scene: scene, Mode: "3d"}
	if r.flat {
		test.Mode = "2d"
	}
	for _, m := range r.entries {
		if m.Method != agent.MethodPlayDo {
			continue
		}
		if m.Ended == agent.PlayUnmet {
			return "", errors.New("a failed client condition needs an explicit game check")
		}
		test.Moves = append(test.Moves, historyEntry{Method: m.Method, From: m.From, To: m.To, Held: m.Held, Tapped: m.Tapped, Turn: m.Turn, Ended: m.Ended, Event: m.Event, EventTick: m.EventTick, After: m.After})
		if m.Event == "fault" || m.Event == "failure" || m.Event == "fell" {
			break
		}
	}
	data, err := json.MarshalIndent(test, "", "  ")
	if err != nil {
		return "", err
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return "", err
	}
	defer dir.Close()
	if err = dir.MkdirAll("tests/play", 0755); err != nil {
		return "", err
	}
	name := fmt.Sprintf("tests/play/%s-%x.json", test.Mode, sha256.Sum256(data))
	f, err := dir.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if errors.Is(err, fs.ErrExist) {
		return "", errors.New("this regression test already exists")
	}
	if err != nil {
		return "", err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		_ = dir.Remove(name)
		return "", err
	}
	return name, nil
}

func runRegression(ctx context.Context, root string, test regression, out *CheckResult) error {
	if (test.Mode != "2d" && test.Mode != "3d") || len(test.Moves) == 0 || len(test.Moves) > historyEntries {
		return errors.New("invalid test mode or length")
	}
	for _, m := range test.Moves {
		if m.Method != agent.MethodPlayDo || m.Edit != nil {
			return errors.New("regression files accept moves only")
		}
	}
	r := agentReplay{flat: test.Mode == "2d", entries: test.Moves}
	steps, err := r.compare(ctx, root, test.Scene)
	if err != nil {
		return err
	}
	for _, step := range steps {
		m := r.entries[step.entry]
		out.Tick = m.To
		switch step.event {
		case "fault", "failure", "fell":
			out.Tick, out.Reason, out.Source = step.tick, step.event, step.source
			return nil
		}
		if m.Event == "goal" && step.event != "goal" {
			out.Reason = "goal missed"
			return nil
		}
		if (m.Event == "" || m.Event == "goal") && step.delta > .01 {
			out.Reason = fmt.Sprintf("position changed by %.3f m", step.delta)
			return nil
		}
	}
	out.Passed = true
	return nil
}

// RunRegressions executes saved tests for a single scene, against fresh
// scene and controller files. A failed test is data for the caller.
func RunRegressions(ctx context.Context, root, scene string) ([]CheckResult, error) {
	out := []CheckResult{}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return out, err
	}
	defer dir.Close()
	names, err := fs.ReadDir(dir.FS(), "tests/play")
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	for _, file := range names {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		if !file.Type().IsRegular() || !strings.HasSuffix(file.Name(), ".json") {
			continue
		}
		f, err := dir.Open(filepath.Join("tests", "play", file.Name()))
		if err != nil {
			return out, err
		}
		b, err := io.ReadAll(io.LimitReader(f, 1<<20+1))
		f.Close()
		if err != nil {
			return out, err
		}
		var test regression
		if len(b) > 1<<20 || json.Unmarshal(b, &test) != nil || test.Scene == "" {
			return out, fmt.Errorf("invalid regression test %s", file.Name())
		}
		if test.Scene != scene {
			continue
		}
		result := CheckResult{File: file.Name()}
		if err := runRegression(ctx, root, test, &result); err != nil {
			if ctx.Err() != nil {
				return out, ctx.Err()
			}
			result.Reason = err.Error()
		}
		out = append(out, result)
	}
	return out, nil
}

func (s *PlaySession) Regressions(ctx context.Context) ([]CheckResult, error) {
	return RunRegressions(ctx, s.root, s.scene)
}

func (e *studio) regressionRow() sheetRow {
	return sheetRow{id: "regressions", label: "Run regression tests", icon: "refresh", note: "tests/play", do: e.checkTests}
}

func (e *studio) checkTests() {
	root, scene := e.root, e.scene.Path
	e.agentJob(scene, "Running regression tests", e.openAgentPlaytest, func(ctx context.Context) func() {
		checks, err := RunRegressions(ctx, root, scene)
		return func() {
			s := &sheet{name: "agent-regressions", title: "Regression tests", note: scene, back: e.openAgentPlaytest}
			s.foot = []popupItem{{action{label: "Back", key: "Esc"}, s.back}, {action{label: "Run again", icon: "refresh"}, e.checkTests}}
			var rows []sheetRow
			if err != nil {
				s.problem = sentence(err)
			}
			for _, c := range checks {
				label, icon := e.say("Passed"), "check"
				if !c.Passed {
					label, icon = c.Reason, "warning"
					switch c.Reason {
					case "fault":
						label = e.say("Script error")
					case "failure":
						label = e.say("Simulation failed")
					case "fell":
						label = e.say("Player fell")
					case "goal missed":
						label = e.say("Goal missed")
					}
				}
				note := fmt.Sprintf(e.say("Tick %d"), c.Tick)
				if c.Source != nil {
					note = fmt.Sprintf("%s    /    %s:%d", note, c.Source.File, c.Source.Line)
				}
				row := sheetRow{label: label + "    /    " + c.File[:min(10, len(c.File))], raw: true, note: note, icon: icon, dim: true}
				if c.Source != nil {
					row.do = e.agentOpenSource(c.Source).do
					row.dim = false
				}
				rows = append(rows, row)
			}
			if len(rows) == 0 {
				rows = textRows(e.say("Save a test from a replay recorded from spawn."))
			}
			s.rows = func(string) []sheetRow { return rows }
			e.showSheet(s)
			e.watchTests(s, root, scene)
		}
	})
}

// Watch only while the results are on screen. A fresh test run reopens the
// saved scene, including controller files changed by an external editor.
func (e *studio) watchTests(s *sheet, root, scene string) {
	app, jobs := e.view.w.App(), e.tester.jobs
	ctx, stop := context.WithCancel(jobs.Context())
	s.leavePreview = stop
	w := assets.NewWatcher(root, assets.WatchConfig{Log: e.log, Quiet: 200 * time.Millisecond, MaxDelay: time.Second, PollInterval: time.Second}, func(ctx context.Context, paths []string) {
		for _, path := range paths {
			if path == scene || strings.HasSuffix(path, ".tmod") || strings.HasPrefix(path, "tests/play/") && strings.HasSuffix(path, ".json") {
				postUntil(ctx, app, func() {
					if e.sheet == s && e.tester.cancel == nil {
						e.checkTests()
					}
				})
				break
			}
		}
	})
	if err := jobs.Go("watch playtest files", func(context.Context) error {
		if err := w.Run(ctx); err != nil && ctx.Err() == nil {
			postUntil(ctx, app, func() {
				if e.sheet == s {
					s.problem = sentence(err)
					e.redraw()
				}
			})
		}
		return nil
	}); err != nil {
		stop()
		s.problem = sentence(err)
		return
	}
	s.animate = func(time.Time) bool {
		select {
		case <-w.Ready():
			s.animate = nil
			s.note = scene + "    /    " + e.say("Watching scene and scripts")
			return true
		default:
			return false
		}
	}
}
