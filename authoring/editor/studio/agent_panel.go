package studio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"strings"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/testing/playtest"
)

type agentTester struct {
	jobs    *core.TaskGroup
	cancel  context.CancelFunc
	last    *AgentReport
	live    *AgentReport
	history *historyArchive
	access  map[string]string
}

func (a *agentTester) close() error {
	if a.jobs == nil {
		return nil
	}
	return a.jobs.Shutdown(3 * time.Second)
}

func (e *studio) canAgentPlaytest() error {
	if err := e.canBuildGame(); err != nil {
		return err
	}
	if e.scene == nil || e.layout != nil {
		return errors.New("open a scene first")
	}
	if e.tester.cancel != nil {
		return errors.New("a playtest is already running")
	}
	return nil
}

func (e *studio) openAgentPlaytest() {
	s := &sheet{name: "agent-playtest", title: "Agent playtest", note: "Runs the saved scene locally with Studio physics and scripts."}
	off := ""
	if e.scene.Document.Dirty() {
		off = "Save this scene before testing"
	}
	links := e.agentMCPRows()
	s.rows = func(string) []sheetRow {
		rows := []sheetRow{
			{icon: "play", label: "Run 2D playtest", note: "Platforms and goals", off: off, do: func() { e.startAgentPlaytest("2d") }},
			{icon: "play", label: "Run 3D playtest", note: "Walking and jumping", off: off, do: func() { e.startAgentPlaytest("3d") }},
		}
		if !e.flat {
			rows[0], rows[1] = rows[1], rows[0]
		}
		if last := e.tester.last; last != nil && last.Scene == e.scene.Path {
			rows = append(rows, sheetRow{icon: "eye", label: "Last report", note: strings.ToUpper(last.Mode), do: func() { e.showAgentReport(last) }})
		}
		if r := e.tester.live; r != nil && r.Scene == e.scene.Path {
			rows = append(rows, e.liveReportRow(r))
		}
		rows = append(rows, e.historyRow(e.openAgentPlaytest), e.activityRow(true, e.openAgentPlaytest), e.pointsRow(), e.regressionRow())
		return append(rows, links...)
	}
	e.showSheet(s)
}

func (e *studio) startAgentPlaytest(mode string) {
	e.runAgentTest(mode, nil)
}

func (e *studio) runAgentTest(mode string, test *AgentTest) {
	if err := e.canAgentPlaytest(); err != nil {
		e.fail(err)
		return
	}
	if e.scene.Document.Dirty() {
		e.openAgentPlaytest()
		return
	}
	root, file := e.root, e.scene.Path
	e.agentJob(file, "Testing the scene and replaying failures", e.closeSheet, func(ctx context.Context) func() {
		// playtestScene also records setup errors in its report.
		rep, _ := playtestScene(ctx, root, file, mode, AgentTicks, test)
		return func() {
			e.tester.last = &rep
			e.recordAgentReport(&rep)
			e.showAgentReport(&rep)
		}
	})
}

// Keep simulation ticks off the UI thread. Leaving the
// progress sheet cancels the job and prevents late results replacing a
// different sheet or the previous completed report.
func (e *studio) agentJob(note, label string, back func(), work func(context.Context) func()) {
	a, app := &e.tester, e.view.w.App()
	if a.cancel != nil {
		e.fail(errors.New("a playtest is already running"))
		return
	}
	if a.jobs == nil {
		a.jobs = core.NewTaskGroup(app.Context(), "studio.playtest", nil)
	}
	ctx, cancel := context.WithCancel(a.jobs.Context())
	a.cancel = cancel
	s := &sheet{name: "agent-testing", title: "Agent playtest", note: note, leavePreview: cancel, back: back,
		rows: func(string) []sheetRow { return []sheetRow{{icon: "refresh", label: label, dim: true}} },
		foot: []popupItem{{action{icon: "stop", label: "Stop", key: "Esc"}, back}},
	}
	if err := a.jobs.Go("playtest", func(context.Context) error {
		finish := work(ctx)
		postUntil(a.jobs.Context(), app, func() {
			a.cancel = nil
			stopped := ctx.Err() != nil
			cancel()
			e.painted = image.Point{}
			if stopped || e.sheet != s {
				e.status = "Playtest stopped"
				return
			}
			finish()
		})
		return nil
	}); err != nil {
		cancel()
		a.cancel = nil
		e.fail(err)
		return
	}
	e.showSheet(s)
}

func (e *studio) recordAgentReport(r *AgentReport) {
	key := "playtest/" + r.Scene
	if r.Test != nil {
		key += "/" + r.Test.key()
	}
	message := r.Error
	for _, f := range r.Findings {
		if message == "" && f.Severity == "failure" {
			message = e.agentTitle(f)
			if f.Detail != "" {
				message += "    /    " + f.Detail
			}
		}
	}
	if message != "" {
		e.happened(problem{key: key, where: r.Scene, text: e.say("Agent playtest") + "    /    " + message, open: func() { e.showAgentReport(r) }})
	} else {
		e.dismiss(key)
		e.out.log.add(logInfo, "Playtest", r.Scene+"    /    "+e.agentSummary(r))
	}
}

func (e *studio) agentSummary(r *AgentReport) string {
	if r.Error != "" {
		return e.say("Playtest incomplete")
	}
	if r.Live != nil && r.Ticks == 0 && len(r.Findings) == 0 {
		return e.say("Waiting for the first tick")
	}
	if len(r.Findings) == 0 {
		return e.say("No issues found in this run")
	}
	failures := fmt.Sprintf(e.say("%d failures"), r.Failures)
	if r.Failures == 1 {
		failures = e.say("1 failure")
	}
	review := len(r.Findings) - r.Failures
	if review == 0 {
		return failures
	}
	return failures + "    /    " + fmt.Sprintf(e.say("%d to review"), review)
}

func (e *studio) agentTitle(f AgentFinding) string {
	title := map[playtest.Kind]string{
		agentExpectation: "Check failed", playtest.Crash: "Simulation error", playtest.Stuck: "Player stuck", playtest.Fell: "Fall",
		playtest.NoWayOut: "Possible dead end", playtest.Unreached: "Goal not reached", playtest.Silent: "Missing sound",
	}[f.Kind]
	if f.Source != nil {
		title = "Script error"
	}
	title = e.say(title)
	if f.Preexisting {
		title += "    /    " + e.say("Already paused when sharing started")
	} else if f.Tick > 0 {
		title += "    /    " + fmt.Sprintf(e.say("Tick %d"), f.Tick)
	}
	return title
}

func (e *studio) showAgentReport(r *AgentReport) {
	s := &sheet{name: "agent-report", title: "Agent playtest", note: r.Scene + "    /    " + strings.ToUpper(r.Mode)}
	rows := []sheetRow{{heading: true, label: e.agentSummary(r)}}
	if r.Live != nil {
		s.title = "Live playtest report"
		s.back = e.openAgentPlaytest
		if e.play != nil {
			s.back = e.openRuntimeMCP
		}
		rows = append(rows, e.liveReportRows(r)...)
	} else if r.Error != "" {
		rows = append(rows, textRows(r.Error)...)
	} else {
		stats := e.say("No player found. Idle simulation only.")
		if r.Test != nil {
			stats = e.say("MCP playtest")
		} else if len(r.Seeds) > 0 {
			stats = fmt.Sprintf(e.say("%s    /    %d cells explored"), r.Player, r.Cells)
		} else if r.Player != "" {
			stats = r.Player + "    /    " + e.say("Stopped during idle test")
		}
		rows = append(rows, sheetRow{icon: "eye", label: stats, note: fmt.Sprintf(e.say("%d ticks"), r.Ticks), dim: true})
	}
	if r.Goal != nil {
		rows = append(rows, sheetRow{icon: "check", id: "goal", label: "Goal reached", note: fmt.Sprintf(e.say("Tick %d"), r.Goal.Tick), do: func() {
			back := func() { e.showAgentReport(r) }
			steps := e.agentSteps(r.Goal.Inputs)
			e.showSheet(&sheet{name: "agent-goal", title: "Goal reached", note: r.Scene, rows: func(string) []sheetRow { return steps }, back: back,
				foot: []popupItem{{action{label: "Back", key: "Esc"}, back}, e.copyAgentReport(r)}})
		}})
	}
	if r.Test != nil {
		rows = append(rows, sheetRow{icon: "eye", id: "test", label: "Test steps", note: fmt.Sprintf(e.say("%d steps"), len(r.Test.Steps)), do: func() { e.showTestSteps(r) }})
	}
	for i, f := range r.Findings {
		note, icon := "Review", "eye"
		if f.Severity == "failure" {
			note, icon = "Failure", "warning"
		}
		rows = append(rows, sheetRow{id: fmt.Sprintf("finding-%d", i), icon: icon, label: e.agentTitle(f), note: note, do: func() { e.showAgentFinding(r, f, func() { e.showAgentReport(r) }) }})
	}
	s.rows = func(string) []sheetRow { return rows }
	if r.Live == nil && e.scene != nil && e.scene.Path == r.Scene {
		if r.Test != nil && r.Failures > 0 && r.Error == "" {
			s.foot = append(s.foot, popupItem{action{label: "Save test", icon: "save"}, func() {
				name, err := r.SaveScenario(e.root)
				if err != nil {
					s.problem = sentence(err)
					e.redraw()
					return
				}
				e.status = name
				e.checkTests()
			}})
		}
		s.foot = append(s.foot, popupItem{action{icon: "refresh", label: "Run again", primary: true}, func() { e.runAgentTest(r.Mode, r.Test) }})
	}
	s.foot = append(s.foot, e.copyAgentReport(r))
	if r.Live != nil {
		s.foot = append(s.foot, popupItem{action{label: "Back", key: "Esc"}, s.back})
	}
	if r.Source != nil {
		s.foot = append(s.foot, e.agentOpenSource(r.Source))
	}
	e.showSheet(s)
}

func (e *studio) copyAgentReport(r *AgentReport) popupItem {
	return popupItem{action{icon: "copy", label: "Copy report", off: e.win == nil}, func() {
		data, err := json.MarshalIndent(r, "", "  ")
		if err == nil {
			err = e.win.ClipboardWrite(string(data))
		}
		if err != nil {
			e.sheet.problem = sentence(err)
			return
		}
		e.status = "Playtest report copied"
	}}
}

func (e *studio) agentOpenSource(src *AgentSource) popupItem {
	return popupItem{action{icon: "text", label: "Open script"}, e.openControllerAt(src.File, max(1, src.Line))}
}

func (e *studio) agentSteps(inputs []playtest.Hold) []sheetRow {
	rows := make([]sheetRow, 0, len(inputs))
	for _, h := range inputs {
		note := fmt.Sprintf(e.say("%d ticks"), h.Ticks)
		if h.Ticks == 1 {
			note = e.say("1 tick")
		}
		rows = append(rows, sheetRow{label: h.Input, raw: true, note: note, dim: true})
	}
	return rows
}

func (e *studio) showAgentFinding(r *AgentReport, f AgentFinding, back func()) {
	s := &sheet{name: "agent-finding", title: e.agentTitle(f), note: r.Scene, back: back}
	s.foot = []popupItem{{action{label: "Back", key: "Esc"}, back}, e.copyAgentReport(r)}
	if f.Source != nil {
		s.foot = append(s.foot, e.agentOpenSource(f.Source))
	}
	var rows []sheetRow
	if f.Detail != "" {
		rows = append(rows, textRows(f.Detail)...)
	}
	switch f.Kind {
	case playtest.Unreached:
		rows = append(rows, textRows(e.say("No route reached the goal within the search budget. A longer run may find one."))...)
	case playtest.Fell:
		note := "The player fell below the level. Check whether this drop is intentional."
		if r.Mode == "3d" {
			note = "The player fell eight units below spawn. Check whether this drop is intentional."
			if r.Live != nil {
				note = "The player fell eight units below the position where sharing started."
			}
		}
		rows = append(rows, textRows(e.say(note))...)
	case playtest.NoWayOut:
		rows = append(rows, textRows(e.say("The player moved around this area without finding a way out."))...)
	case playtest.Stuck:
		rows = append(rows, textRows(e.say("The player could not move with any tested input."))...)
	}
	if r.Player != "" {
		rows = append(rows, sheetRow{label: "Position", note: fmt.Sprintf("%.2f, %.2f, %.2f", f.Place[0], f.Place[1], f.Place[2]), dim: true})
	}
	if len(f.Seeds) > 0 {
		rows = append(rows, sheetRow{label: "Seeds", note: fmt.Sprint(f.Seeds), dim: true})
	}
	if len(f.Inputs) > 0 {
		replay := "Reproduced from the start"
		if f.Unstable {
			replay = "Replay differed from the original run"
		}
		rows = append(rows, sheetRow{heading: true, label: replay})
		rows = append(rows, e.agentSteps(f.Inputs)...)
	}
	s.rows = func(string) []sheetRow { return rows }
	e.showSheet(s)
}
