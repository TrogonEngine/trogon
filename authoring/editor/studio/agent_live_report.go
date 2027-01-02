package studio

import (
	"fmt"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/testing/playtest"
)

// LiveTrace covers (StartTick, EndTick] of a shared preview. A local player
// can move between agent turns, so these inputs cannot replay from spawn.
type LiveTrace struct {
	StartTick  uint64      `json:"start_tick"`
	EndTick    uint64      `json:"end_tick"`
	FailedTick uint64      `json:"failed_tick,omitempty"`
	GoalTick   uint64      `json:"goal_tick,omitempty"`
	AgentTicks int         `json:"agent_ticks"`
	Inputs     []LiveInput `json:"inputs,omitempty"`
	Truncated  bool        `json:"inputs_truncated,omitempty"`
	Omitted    int         `json:"omitted_findings,omitempty"`
}

// LiveInput describes consecutive ticks of identical agent input.
type LiveInput struct {
	Tick   uint64  `json:"tick"`
	Ticks  int     `json:"ticks"`
	Action string  `json:"action"`
	TurnX  float32 `json:"turn_x,omitempty"`
	TurnY  float32 `json:"turn_y,omitempty"`
}

func (e *studio) beginLiveReport(l *runtimeLink) {
	r := &AgentReport{Scene: e.scene.Path, Mode: "3d", Findings: []AgentFinding{},
		Live: &LiveTrace{StartTick: e.play.Tick, EndTick: e.play.Tick}}
	if e.playFlat {
		r.Mode = "2d"
	}
	st := e.play.Store()
	pos, player := playerPosition(st, l.player)
	if player {
		r.Player = nameOf(st, l.player)
		l.startY = pos[1]
	}
	// Paused scripts do not fault again. Report them without inventing a
	// failure tick or stopping the first move with a historical event.
	if scripts := e.play.Scripts; scripts != nil {
		for i := range st.Len() {
			id := st.ID(st.At(i))
			if fault := scripts.Fault(id); fault != nil {
				r.liveFinding(playtest.Crash, pos, fault.Error(), agentSource(e.linkedScript(id), fault), 0)
			}
		}
	}
	l.report, e.tester.live = r, r
}

func (l *runtimeLink) input(tick uint64) LiveInput {
	var actions []string
	for _, a := range []struct {
		key  uint8
		name string
	}{
		{walkAhead, "forward"}, {walkBack, "back"}, {walkLeft, "left"}, {walkRight, "right"}, {walkJump, "jump"},
	} {
		if l.keys&a.key != 0 {
			actions = append(actions, a.name)
		}
	}
	if l.buttons&map2d.Drop != 0 {
		actions = append(actions, "drop")
	}
	if len(actions) == 0 {
		actions = append(actions, "idle")
	}
	in := LiveInput{Tick: tick, Ticks: 1, Action: strings.Join(actions, "+")}
	if l.report.Mode == "3d" {
		in.TurnX, in.TurnY = l.app.Input().Snapshot().Motion()
	}
	return in
}

func (t *LiveTrace) record(in LiveInput) {
	t.AgentTicks++
	if n := len(t.Inputs); n > 0 {
		last := &t.Inputs[n-1]
		if last.Tick+uint64(last.Ticks) == in.Tick && last.Action == in.Action && last.TurnX == in.TurnX && last.TurnY == in.TurnY {
			last.Ticks++
			return
		}
	}
	// Keep the state small for every look, even on long running games.
	if len(t.Inputs) == 24 {
		t.Inputs = slices.Delete(t.Inputs, 0, 1)
		t.Truncated = true
	}
	t.Inputs = append(t.Inputs, in)
}

func (r *AgentReport) liveFinding(kind playtest.Kind, pos playtest.Vec, detail string, source *AgentSource, tick uint64) {
	if len(r.Findings) >= 16 {
		r.Live.Omitted++
		return
	}
	if len(detail) > 1024 {
		detail = strings.ToValidUTF8(detail[:1024], "") + "…"
	}
	r.add(playtest.Finding{Kind: kind, Detail: detail, Place: pos, Count: 1}, source)
	f := &r.Findings[len(r.Findings)-1]
	f.Tick, f.Preexisting = int(tick), tick == 0
}

func (e *studio) runtimeEvents(wasDone bool) {
	l := e.runtimeMCP
	r, t := l.report, l.report.Live
	t.EndTick = e.play.Tick
	r.Ticks = int(t.EndTick - t.StartTick)
	if l.driving {
		t.record(l.input(t.EndTick))
	}
	pos, player := playerPosition(e.play.Store(), l.player)
	l.recordProgress(pos, player, len(e.byHand) != 0)
	if err := e.play.ScriptFault; err != nil {
		found := false
		var first *AgentSource
		for id, fault := range e.play.Scripts.NewFaults {
			src := agentSource(e.linkedScript(id), fault)
			if !found {
				first = src
			}
			r.liveFinding(playtest.Crash, pos, fault.Error(), src, t.EndTick)
			found = true
		}
		l.event("fault", err.Error(), first)
		if !found {
			r.liveFinding(playtest.Crash, pos, err.Error(), nil, t.EndTick)
		}
	}
	if !wasDone && e.route != nil && e.route.Done() {
		result := e.route.Result()
		if result.Reached {
			t.GoalTick = t.EndTick
			l.event("goal", "", nil)
		}
		if result.Fell {
			l.event("fell", "", nil)
			r.liveFinding(playtest.Fell, pos, "", nil, t.EndTick)
		}
	}
	if !e.playFlat && player && !l.fell && pos[1] < l.startY-8 {
		l.fell = true
		l.event("fell", "", nil)
		r.liveFinding(playtest.Fell, pos, "", nil, t.EndTick)
	}
}

func (r AgentReport) liveSnapshot() AgentReport {
	trace := *r.Live
	trace.Inputs = slices.Clone(trace.Inputs)
	r.Live = &trace
	r.Findings = slices.Clone(r.Findings)
	return r
}

func (e *studio) liveReportRow(r *AgentReport) sheetRow {
	return sheetRow{id: "live-report", icon: "eye", label: "Live playtest report", note: e.agentSummary(r), do: func() {
		// The text and clipboard must describe the same moment while Play continues.
		snapshot := r.liveSnapshot()
		e.showAgentReport(&snapshot)
	}}
}

func (e *studio) liveReportRows(r *AgentReport) []sheetRow {
	t := r.Live
	rows := []sheetRow{{label: fmt.Sprintf(e.say("Ticks %d to %d"), t.StartTick, t.EndTick), note: fmt.Sprintf(e.say("%d ticks under agent control"), t.AgentTicks), dim: true}}
	if r.Error != "" {
		rows = append(rows, sheetRow{icon: "warning", label: fmt.Sprintf(e.say("Tick %d"), t.FailedTick), dim: true})
		rows = append(rows, textRows(r.Error)...)
	}
	if t.GoalTick > 0 {
		rows = append(rows, sheetRow{icon: "check", label: "Goal reached", note: fmt.Sprintf(e.say("Tick %d"), t.GoalTick), dim: true})
	}
	if t.Omitted > 0 {
		rows = append(rows, sheetRow{icon: "warning", label: fmt.Sprintf(e.say("%d additional findings omitted"), t.Omitted), dim: true})
	}
	if len(t.Inputs) > 0 {
		rows = append(rows, sheetRow{icon: "eye", label: "Recent agent inputs", id: "inputs", note: t.Inputs[len(t.Inputs)-1].Action, do: func() {
			back := func() { e.showAgentReport(r) }
			var inputs []sheetRow
			if t.Truncated {
				inputs = append(inputs, sheetRow{label: "Earlier inputs omitted", dim: true})
			}
			for _, in := range t.Inputs {
				label := in.Action
				if in.TurnX != 0 || in.TurnY != 0 {
					label += fmt.Sprintf("    /    turn [%g, %g]", in.TurnX, in.TurnY)
				}
				note := fmt.Sprintf(e.say("Tick %d"), in.Tick)
				if in.Ticks > 1 {
					note = fmt.Sprintf(e.say("Ticks %d to %d"), in.Tick, in.Tick+uint64(in.Ticks)-1)
				}
				inputs = append(inputs, sheetRow{label: label, raw: true, note: note, dim: true})
			}
			e.showSheet(&sheet{name: "agent-inputs", title: "Recent agent inputs", note: r.Scene, back: back, rows: func(string) []sheetRow { return inputs },
				foot: []popupItem{{action{label: "Back", key: "Esc"}, back}, e.copyAgentReport(r)}})
		}})
	}
	return rows
}
