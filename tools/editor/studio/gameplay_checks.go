package studio

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay/code"
	"github.com/trogonengine/trogon/foundation/core/gameplay/scenario"
	"github.com/trogonengine/trogon/foundation/core/store"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// A standalone store lets a long test yield between frames. Closing the
// inspector drops the job without leaving a Play world or script running.
type graphChecks struct {
	back      logicPanel
	cases     []gameplayCase
	caseIndex int
	revision  uint64
	st        world.Store
	run       *scenario.Run
	report    scenario.Report
	at        int
	ticks     []checkTick
	focus     *checkFocus
	replay    *checkReplay
}

// A reload can keep the cursor without retaining the previous simulation.
type checkFocus struct {
	check scenario.Result
	tick  int
	graph uuid.UUID
}

// Go tests hold their scenario in memory. Files are re-read on every run.
type gameplayCase struct {
	name string
	path string
	spec scenario.Scenario
}

func (c gameplayCase) read() (scenario.Scenario, error) {
	if c.path == "" {
		return c.spec, nil
	}
	f, err := os.Open(c.path)
	if err != nil {
		return scenario.Scenario{}, err
	}
	defer f.Close()
	return scenario.Read(f)
}

type checkTick struct {
	tick, first int
	failed      bool
}

func (c *graphChecks) version() string {
	if r := c.back.review; r != nil && !r.current {
		return "Proposed"
	}
	return "Current"
}

// Match the case by name across Go rebuilds, including reordered tests.
func (e *studio) runCodeChecks(previous *graphChecks) {
	var focus *checkFocus
	var cases []gameplayCase
	at := 0
	for i, spec := range e.program.Tests {
		cases = append(cases, gameplayCase{name: spec.Name, spec: spec})
		if previous != nil && spec.Name == previous.cases[previous.caseIndex].name {
			at = i
			if len(previous.report.Checks) > 0 {
				focus = &checkFocus{check: previous.report.Checks[previous.at]}
				if r := previous.replay; r != nil {
					focus.tick, focus.graph = r.target, r.id
				}
			} else {
				focus = previous.focus
			}
		}
	}
	if len(cases) == 0 {
		e.fail(fmt.Errorf("add a test in Go with scene.Test"))
		return
	}
	e.runGameplayCase(e.logic, cases, at, focus)
}

func (e *studio) openGameplayChecks() {
	if e.play != nil || !e.logicOpen() {
		return
	}
	if c := e.logic.checks; c != nil {
		e.runGameplayCase(c.back, c.cases, c.caseIndex, nil)
		return
	}
	if e.program != nil {
		e.runCodeChecks(nil)
		return
	}
	var cases []gameplayCase
	path := e.logic.doc.Source().Path
	dir, name := filepath.Split(path)
	entries, err := os.ReadDir(dir)
	if err != nil {
		e.fail(err)
		return
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !strings.HasSuffix(entry.Name(), scenario.Suffix) {
			continue
		}
		test := gameplayCase{name: entry.Name(), path: filepath.Join(dir, entry.Name())}
		stem := strings.TrimSuffix(entry.Name(), scenario.Suffix)
		if stem == name {
			cases = append([]gameplayCase{test}, cases...)
		} else if strings.HasPrefix(stem, name+".") {
			cases = append(cases, test)
		}
	}
	if len(cases) == 0 {
		e.fail(fmt.Errorf("no checks found. Add %s%s beside the scene", name, scenario.Suffix))
		return
	}
	e.runGameplayCase(e.logic, cases, 0, nil)
}

func (e *studio) runGameplayCase(back logicPanel, cases []gameplayCase, at int, focus *checkFocus) {
	job, err := e.startGameplayChecks(back, cases[at])
	if err != nil {
		e.fail(fmt.Errorf("%s: %w", cases[at].name, err))
		return
	}
	job.cases, job.caseIndex, job.focus = cases, at, focus
	e.logic = logicPanel{id: e.current().id, doc: back.doc, checks: job}
	e.status = "Running gameplay checks"
	e.pollGameplayChecks()
}

func (e *studio) checkStore() (world.Store, error) {
	st := store.NewStore(e.store().Types())
	_, err := world.Clone(st, e.store(), core.SnapshotPersist, nil)
	return st, err
}

func (e *studio) startGameplayChecks(back logicPanel, test gameplayCase) (*graphChecks, error) {
	spec, err := test.read()
	if err != nil {
		return nil, err
	}
	st, err := e.checkStore()
	if err != nil {
		return nil, err
	}
	if r := back.review; r != nil && !r.current {
		proposal, err := e.reviewedProposal(r, false)
		if err != nil {
			return nil, err
		}
		if err := proposal.Preview(st); err != nil {
			return nil, err
		}
	}
	run, err := spec.Start(st)
	if err != nil {
		return nil, err
	}
	return &graphChecks{back: back, revision: back.doc.Revision(), st: st, run: run}, nil
}

func (e *studio) closeGameplayChecks() {
	c := e.logic.checks
	if c == nil {
		return
	}
	e.logic = c.back
	for i, n := range e.nodes {
		if n.id == c.back.id && n.key == "" {
			e.pick(i, false)
			break
		}
	}
	e.status = "Checks closed"
	e.redraw()
}

func (e *studio) pollGameplayChecks() {
	c := e.logic.checks
	if c == nil {
		return
	}
	if !e.logicOpen() || e.play != nil {
		e.logic.checks = nil
		return
	}
	if c.revision != e.logic.doc.Revision() {
		e.closeGameplayChecks()
		e.status = "Scene changed    /    Run checks again"
		return
	}
	if c.replay != nil {
		e.pollCheckReplay(c)
		return
	}
	if c.run == nil {
		return
	}
	until := time.Now().Add(5 * time.Millisecond)
	for {
		if err := c.run.Step(c.st); err != nil {
			e.closeGameplayChecks()
			e.fail(err)
			return
		}
		if c.run.Done() {
			break
		}
		if time.Now().After(until) {
			e.redraw()
			return
		}
	}
	c.report = c.run.Report
	c.run, c.st = nil, nil
	for i, check := range c.report.Checks {
		if len(c.ticks) == 0 || c.ticks[len(c.ticks)-1].tick != check.Tick {
			c.ticks = append(c.ticks, checkTick{tick: check.Tick, first: i})
		}
		group := &c.ticks[len(c.ticks)-1]
		if !check.OK && !group.failed {
			group.first, group.failed = i, true
		}
	}
	at := slices.IndexFunc(c.report.Checks, func(r scenario.Result) bool { return !r.OK })
	// A fresh failure takes precedence. After a fix, stay on the assertion
	// being inspected so the new value and execution path are visible.
	focus := c.focus
	c.focus = nil
	if at < 0 && focus != nil {
		at = slices.IndexFunc(c.report.Checks, func(r scenario.Result) bool {
			return r.Tick == focus.check.Tick && r.ID == focus.check.ID && r.Field == focus.check.Field
		})
	}
	e.showGameplayCheck(c, max(0, at))
	e.status = fmt.Sprintf("%s    /    %d passed    /    %d failed", c.report.Name, c.report.Passed, c.report.Failed)
	if focus != nil && focus.tick > 0 && focus.tick <= c.report.Ticks && c.report.Failed == 0 {
		if _, ok := e.program.Locations[focus.graph]; ok {
			e.seekReplayGraph(c, focus.tick, focus.graph)
		}
	}
	e.redraw()
}

func (e *studio) showGameplayCheck(c *graphChecks, at int) {
	if e.logic.checks != c || at < 0 || at >= len(c.report.Checks) {
		return
	}
	c.replay = nil
	c.at = at
	result := c.report.Checks[at]
	for i, n := range e.nodes {
		if n.key == "" && n.id.String() == result.ID {
			e.pick(i, false)
			e.logic.id = n.id
			break
		}
	}
	e.logic.loadRules(result.Trace.Program)
	e.logic.selected = max(0, result.Operation-1)
}

func checkField(r scenario.Result) string {
	name := r.Field
	if len(name) == 1 {
		name = "Position " + strings.ToUpper(name)
	} else {
		name = strings.ToUpper(name[:1]) + name[1:]
	}
	return r.Entity + "  ·  " + name
}

func checkValue(field string, value any) string {
	if len(field) == 1 {
		return fmt.Sprint(value) + " m"
	}
	return fmt.Sprint(value)
}

func (e *studio) paintGameplayChecks(p painter, dock image.Rectangle, c *graphChecks) {
	x, z := dock.Min.X+pad, dock.Max.X-pad
	mid := (x + z) / 2
	y := p.panel(dock, "Test results", "")
	buttonAt := func(r image.Rectangle, key, label string, off bool, do func()) {
		p.button(r, action{label: label, off: off}, button{field: "gameplay/" + key, do: func() {
			if e.logic.checks == c && e.logicOpen() && e.play == nil {
				do()
			}
		}})
	}
	buttonAt(image.Rect(z-62, dock.Min.Y+6, z, y-6), "checks-back", "Back", false, e.closeGameplayChecks)
	view := e.viewRect(p.size)
	if run := c.run; run != nil {
		p.fill(view, theme.Coal)
		p.put(view, fmt.Sprintf("Running checks  ·  Tick %d / %d", run.Report.Ticks, run.End), theme.Body, theme.Soft, false, alignMid)
		p.paragraph(x, z, y+12, run.Report.Name, theme.Bright, 3)
		return
	}
	report := &c.report
	r := report.Checks[c.at]
	tick := r.Tick
	if replay := c.replay; replay != nil {
		tick = replay.target
		if replay.run.Report.Ticks < tick {
			p.fill(view, theme.Coal)
			p.put(view, fmt.Sprintf("Replaying  ·  Tick %d / %d", replay.run.Report.Ticks, tick), theme.Body, theme.Soft, false, alignMid)
			p.paragraph(x, z, y+12, report.Name, theme.Bright, 3)
			return
		}
	}
	if e.program != nil && report.Ticks > 1 {
		track := image.Rect(view.Min.X, view.Max.Y-42, view.Max.X, view.Max.Y)
		view.Max.Y = track.Min.Y
		e.paintReplayTrack(p, track, c, tick)
	}
	bar := image.Rect(view.Min.X, view.Max.Y-62, view.Max.X, view.Max.Y)
	view.Max.Y = bar.Min.Y
	e.paintLogicCanvas(p, view, nil)
	e.paintCheckTicks(p, bar, c, tick)
	y += 10
	if len(c.cases) > 1 {
		buttonAt(image.Rect(x, y-3, x+26, y+24), "case-prev", "‹", c.caseIndex == 0, func() { e.runGameplayCase(c.back, c.cases, c.caseIndex-1, nil) })
		buttonAt(image.Rect(z-26, y-3, z, y+24), "case-next", "›", c.caseIndex+1 == len(c.cases), func() { e.runGameplayCase(c.back, c.cases, c.caseIndex+1, nil) })
		p.put(image.Rect(x+28, y, z-28, y+22), report.Name, theme.Body, theme.Bright, true, alignMid)
	} else {
		p.text(image.Rect(x, y, z, y+22), report.Name, theme.Body, theme.Bright, true)
	}
	y += 24
	p.text(image.Rect(x, y, mid, y+22), fmt.Sprintf("%d passed", report.Passed), theme.Small, theme.Jade, true)
	tint := uint32(theme.Quiet)
	if report.Failed != 0 {
		tint = theme.Danger
	}
	p.put(image.Rect(mid, y, z, y+22), fmt.Sprintf("%d failed", report.Failed), theme.Small, tint, true, alignRight)
	y += 32
	bottom := dock.Max.Y - pad - ctlH
	if c.replay != nil {
		e.paintReplayState(p, dock, c.replay, y, bottom)
		buttonAt(image.Rect(x, bottom, z, bottom+ctlH), "replay-return", fmt.Sprintf("Return to check %d", c.at+1), false, func() { e.showGameplayCheck(c, c.at) })
		return
	}
	buttonAt(image.Rect(x, y, x+30, y+ctlH), "check-prev", "‹", c.at == 0, func() { e.showGameplayCheck(c, c.at-1) })
	buttonAt(image.Rect(z-30, y, z, y+ctlH), "check-next", "›", c.at+1 == len(report.Checks), func() { e.showGameplayCheck(c, c.at+1) })
	p.put(image.Rect(x+31, y, z-31, y+ctlH), fmt.Sprintf("Check %d / %d", c.at+1, len(report.Checks)), theme.Small, theme.Bright, true, alignMid)
	y += ctlH + 16
	p.hline(dock.Min.X, dock.Max.X, y, theme.Seam)
	y += 11
	label, tint := "Passed", theme.Jade
	if !r.OK {
		label, tint = "Failed", theme.Danger
	}
	p.text(image.Rect(x, y, z-60, y+22), checkField(r), theme.Body, theme.Bright, true)
	p.put(image.Rect(z-60, y, z, y+22), label, theme.Small, tint, true, alignRight)
	y += 28
	y = p.pair(x, z, y, "Expected", checkValue(r.Field, r.Expected), theme.Soft)
	y = p.pair(x, z, y, "Actual", checkValue(r.Field, r.Actual), tint)
	if r.Operation > 0 {
		label, source := fmt.Sprintf("Rule %d", r.Rule), r.Source
		if e.program != nil {
			label, source = e.goLocation(r.Operation-1), code.Call(e.logic.nodes[r.Operation-1])
		}
		y = p.section(dock, y+9, label, fmt.Sprintf("Step %d", r.Operation))
		y = p.paragraph(x, z, y, source, theme.Soft, max(1, (bottom-y-12)/17))
	}
	if y+75 <= bottom {
		e.paintRelatedChecks(p, dock, y+9, bottom, c, r.Tick)
	}
	right := z
	if report.Failed > 1 {
		right = x + 77
		buttonAt(image.Rect(right+5, bottom, z, bottom+ctlH), "next-failure", "Next failure", false, func() {
			for i := 1; i < len(report.Checks); i++ {
				at := (c.at + i) % len(report.Checks)
				if !report.Checks[at].OK {
					e.showGameplayCheck(c, at)
					return
				}
			}
		})
	}
	buttonAt(image.Rect(x, bottom, right, bottom+ctlH), "rerun", "Rerun", false, e.openGameplayChecks)
}

// Let the user move between graphs observed on this same simulation tick.
func (e *studio) paintRelatedChecks(p painter, dock image.Rectangle, y, bottom int, c *graphChecks, tick int) {
	rows := c.report.Checks
	first, last := c.at, c.at+1
	for first > 0 && rows[first-1].Tick == tick {
		first--
	}
	for last < len(rows) && rows[last].Tick == tick {
		last++
	}
	if last-first <= 1 {
		return
	}
	y = p.section(dock, y, fmt.Sprintf("At tick %d", tick), fmt.Sprintf("%d checks", last-first))
	maxRows := (bottom - y - 4) / 29
	if maxRows < 1 {
		return
	}
	first = max(first, min(last-maxRows, c.at-maxRows/2))
	for at := first; at < min(last, first+maxRows); at++ {
		row := rows[at]
		box := image.Rect(dock.Min.X+pad-6, y, dock.Max.X-pad+6, y+27)
		if at == c.at || p.over(box) {
			p.box(box, 5, theme.Steel, theme.Steel)
		}
		tint := uint32(theme.Jade)
		if !row.OK {
			tint = theme.Danger
		}
		p.box(image.Rect(box.Min.X+7, y+10, box.Min.X+14, y+17), 4, tint, tint)
		p.text(image.Rect(box.Min.X+21, y, box.Max.X-62, y+27), checkField(row), theme.Small, theme.Soft, at == c.at)
		value := checkValue(row.Field, row.Actual)
		p.put(image.Rect(box.Max.X-61, y, box.Max.X-5, y+27), value, theme.Small, tint, false, alignRight)
		p.register(box, button{field: fmt.Sprintf("gameplay/result/%d", at+1), name: checkField(row), value: value, selected: at == c.at, role: "listitem", do: func() { e.showGameplayCheck(c, at) }})
		y += 29
	}
}

// Discrete checkpoints are evenly spaced so adjacent ticks stay clickable.
func (e *studio) paintCheckTicks(p painter, bar image.Rectangle, c *graphChecks, tick int) {
	p.fill(bar, theme.Rail)
	p.hline(bar.Min.X, bar.Max.X, bar.Min.Y, theme.Seam)
	x := bar.Min.X + 18
	y := bar.Min.Y + 21
	label := "Tick"
	if e.program != nil {
		label = "Checks"
	}
	p.text(image.Rect(x, y-10, x+46, y+10), label, theme.Small, theme.Soft, true)
	x += 48
	w := bar.Max.X - x - 12
	n := min(len(c.ticks), max(1, w/46))
	at, _ := slices.BinarySearchFunc(c.ticks, tick, func(t checkTick, n int) int { return t.tick - n })
	first := max(0, min(at-n/2, len(c.ticks)-n))
	for i, t := range c.ticks[first : first+n] {
		box := image.Rect(x+i*w/n, bar.Min.Y+3, x+(i+1)*w/n, bar.Max.Y-3)
		cx := (box.Min.X + box.Max.X) / 2
		if i != 0 {
			p.hline(box.Min.X, cx, y, theme.Seam)
		}
		if i+1 < n {
			p.hline(cx, box.Max.X, y, theme.Seam)
		}
		tint := uint32(theme.Jade)
		if t.failed {
			tint = theme.Danger
		}
		selected := t.tick == tick
		if selected || p.over(box) {
			p.box(image.Rect(cx-9, y-9, cx+9, y+9), 9, theme.Coal, tint)
		}
		p.box(image.Rect(cx-5, y-5, cx+5, y+5), 5, tint, tint)
		ink := uint32(theme.Soft)
		if selected {
			ink = theme.Bright
		}
		p.put(image.Rect(box.Min.X, y+9, box.Max.X, y+31), fmt.Sprint(t.tick), theme.Small, ink, selected, alignMid)
		p.register(box, button{field: fmt.Sprintf("gameplay/tick/%d", t.tick), name: fmt.Sprintf("Tick %d", t.tick), selected: selected, role: "listitem", do: func() { e.showGameplayCheck(c, t.first) }})
	}
}
