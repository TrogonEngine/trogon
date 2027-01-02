package studio

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/internal/runtimeplay"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/testing/playtest"
)

func (e *studio) historyRow(back func()) sheetRow {
	note := e.say("Recent sessions")
	if l := e.runtimeMCP; l != nil {
		note = e.historyCount(l.history)
	}
	return sheetRow{id: "history", label: "Agent step history", note: note, icon: "eye", do: func() {
		a := e.stepArchive()
		var h *agentHistory
		if l := e.runtimeMCP; l != nil {
			h = l.history
		} else if len(a.sessions) > 0 {
			h = a.sessions[0]
		}
		e.showAgentHistory(a, h, back)
	}}
}

func (e *studio) historyCount(h *agentHistory) string {
	if h.Steps == 1 {
		return e.say("1 step")
	}
	return fmt.Sprintf(e.say("%d steps"), h.Steps)
}

func (e *studio) historyName(h *agentHistory) string {
	title := h.Started.Local().Format("2006-01-02   15:04:05")
	if l := e.runtimeMCP; l != nil && h == l.history {
		title = e.say("Live session")
	}
	title += "    /    " + strings.ToUpper(h.Mode)
	for i := len(h.Entries) - 1; i >= 0; i-- {
		m := h.Entries[i]
		if m.Method == agent.MethodPlayTry && m.Step > 0 || m.Method == agent.MethodPlayBack {
			label, _ := e.historyAction(m)
			title += "    /    " + label
			break
		}
	}
	return title
}

func (e *studio) showAgentHistory(a *historyArchive, h *agentHistory, back func()) {
	s := &sheet{name: "agent-history", title: "Agent step history", note: e.scene.Path, back: back}
	s.foot = []popupItem{{action{label: "Back", key: "Esc"}, back}}
	if a.problem != nil {
		s.problem = e.say("Step history is only available in memory")
	}
	_, gameErr := runtimeplay.ReadLog(e.root)
	if h == nil {
		s.rows = func(string) []sheetRow {
			if gameErr == nil {
				return []sheetRow{e.activityRow(true, back)}
			}
			return textRows(e.say("Share a Play session over MCP to see the agent’s steps here."))
		}
		e.showSheet(s)
		return
	}
	s.note = e.historyName(h) + "    /    " + h.Scene
	s.ask = "Filter by action, outcome or tick"
	if len(a.sessions) > 1 || e.runtimeMCP != nil || gameErr == nil {
		s.foot = append(s.foot, popupItem{action{label: "Sessions"}, func() {
			e.showAgentSessions(a, h, back, func() { e.showSheet(s) })
		}})
	}
	s.foot = append(s.foot, popupItem{action{icon: "copy", label: "Copy history", off: e.win == nil}, func() {
		data, err := json.MarshalIndent(h, "", "  ")
		if err == nil {
			err = e.win.ClipboardWrite(string(data))
		}
		if err != nil {
			s.problem = sentence(err)
			return
		}
		e.status = "Agent step history copied"
	}})
	s.foot = append(s.foot, popupItem{action{label: "Replay", icon: "play", primary: true}, func() {
		e.showAgentReplay(a, h, nil, func() { e.showSheet(s) })
	}})
	s.rows = func(query string) []sheetRow {
		if len(h.Entries) == 0 {
			return textRows(e.say("Waiting for an agent to inspect or play this session."))
		}
		var rows []sheetRow
		if h.Dropped != 0 && query == "" {
			rows = append(rows, sheetRow{heading: true, label: fmt.Sprintf(e.say("%d earlier entries omitted"), h.Dropped)})
		}
		// A tick may be in the middle of a hold, away from either
		// number printed on the row.
		tick, tickErr := strconv.ParseUint(strings.TrimSpace(query), 10, 64)
		for _, m := range h.Entries {
			if tickErr == nil && (tick > m.To || tick <= m.From && tick != m.To) {
				continue
			}
			title, icon := e.historyAction(m)
			outcome := e.historyOutcome(m)
			times := e.historyTicks(m)
			note := times
			if outcome != "" {
				note = outcome + "    /    " + times
				if m.Event == "fault" || m.Event == "failure" || m.Event == "fell" || m.Ended == agent.PlayUnmet {
					icon = "warning"
				}
			}
			if query != "" && tickErr != nil && !matches(query, strings.Join([]string{title, note, m.Event, m.Method, m.Ended}, " ")) {
				continue
			}
			label := fmt.Sprintf("%02d    %s", m.Number, title)
			rows = append(rows, sheetRow{id: fmt.Sprintf("entry-%d", m.Number), icon: icon, label: label, raw: true, note: note, do: func() {
				if m.Method == agent.MethodPlayTry && m.Step == 0 {
					e.showTrial(a, h, m, func() { e.showSheet(s) })
					return
				}
				e.showHistoryEntry(a, h, m, func() { e.showSheet(s) })
			}})
		}
		if len(rows) > 0 && query == "" {
			rows[len(rows)-1].mark = true
		}
		return rows
	}
	e.showSheet(s)
}

// A trial can be repeated from the same checkpoint. Use the share and
// request identities, never the preview tick, to find the right branches.
func (e *studio) showTrial(a *historyArchive, h *agentHistory, summary *historyEntry, back func()) {
	s := &sheet{name: "agent-trial", title: "Tested plans", note: e.historyTicks(summary), back: back}
	s.foot = []popupItem{{action{label: "Back", key: "Esc"}, back}}
	var rows []sheetRow
	for i := len(a.sessions) - 1; i >= 0; i-- {
		branch := a.sessions[i]
		if !branch.Started.Equal(h.Started) {
			continue
		}
		var plan, first, last *historyEntry
		for _, m := range branch.Entries {
			if m.Method == agent.MethodPlayTry && m.Trial == summary.Trial && m.Step > 0 {
				plan = m
			} else if plan != nil && m.Method == agent.MethodPlayDo {
				if first == nil {
					first = m
				}
				last = m
				if m.Event != "" {
					break
				}
			}
		}
		if plan == nil || first == nil {
			continue
		}
		name, _ := e.historyAction(plan)
		move, _ := e.historyAction(first)
		tick, icon := last.To, "play"
		if last.Event != "" {
			tick = last.EventTick
			if last.Event != "goal" {
				icon = "warning"
			}
		}
		note := e.historyOutcome(last) + "    /    " + fmt.Sprintf(e.say("Tick %d"), tick)
		rows = append(rows, sheetRow{id: fmt.Sprintf("plan-%d", plan.Step), icon: icon, raw: true, label: name + "    /    " + move, note: note, do: func() {
			e.showAgentHistory(a, branch, func() { e.showSheet(s) })
		}})
	}
	if len(rows) < summary.Count {
		rows = append(rows, textRows(e.say("Some plans are no longer in the local history."))...)
	}
	if len(rows) == 0 {
		rows = textRows(e.say("No completed moves to run."))
	}
	s.rows = func(string) []sheetRow { return rows }
	e.showSheet(s)
}

func (e *studio) showAgentSessions(a *historyArchive, selected *agentHistory, openBack, back func()) {
	s := &sheet{name: "agent-sessions", title: "Agent sessions", note: selected.Scene, back: back}
	game, gameErr := runtimeplay.ReadLog(e.root)
	s.foot = []popupItem{{action{label: "Back", key: "Esc"}, back}}
	s.rows = func(string) []sheetRow {
		var rows []sheetRow
		add := func(h *agentHistory) {
			rows = append(rows, sheetRow{id: fmt.Sprintf("session-%d", len(rows)), icon: "play", label: e.historyName(h), note: e.historyCount(h), mark: h == selected, do: func() {
				e.showAgentHistory(a, h, openBack)
			}})
		}
		if l := e.runtimeMCP; l != nil {
			add(l.history)
		}
		for _, h := range a.sessions {
			add(h)
		}
		if gameErr == nil {
			row := e.activityRow(true, func() { e.showSheet(s) })
			row.note = game.Started.Local().Format("2006-01-02   15:04:05")
			rows = append(rows, row)
		}
		return rows
	}
	e.showSheet(s)
}

func (e *studio) historyAction(m *historyEntry) (string, string) {
	switch m.Method {
	case agent.MethodPlayEdit:
		return e.say("Move live object"), "move"
	case agent.MethodPlayMark:
		return fmt.Sprintf(e.say("Saved checkpoint %s"), m.Mark), "save"
	case agent.MethodPlayBack:
		return fmt.Sprintf(e.say("Restored checkpoint %s"), m.Mark), "refresh"
	case agent.MethodPlayTry:
		if m.Step == 0 {
			if m.Count == 1 {
				return e.say("Tested 1 plan"), "check"
			}
			return fmt.Sprintf(e.say("Tested %d plans"), m.Count), "check"
		}
		return fmt.Sprintf(e.say("Plan %d of %d"), m.Step, m.Count), "play"
	case agent.MethodPlayLook:
		if m.Picture {
			return e.say("Inspect game with picture"), "eye"
		}
		return e.say("Inspect game"), "eye"
	case agent.MethodPlayRelease:
		return e.say("Control released"), "stop"
	}
	var parts []string
	if m.Held != "" && m.Held != "idle" {
		parts = append(parts, fmt.Sprintf(e.say("Hold %s"), m.Held))
	}
	if m.Tapped != "" {
		parts = append(parts, fmt.Sprintf(e.say("Tap %s"), m.Tapped))
	}
	if m.Turn != nil {
		parts = append(parts, fmt.Sprintf(e.say("Turn [%g, %g]"), m.Turn[0], m.Turn[1]))
	}
	if len(parts) == 0 {
		parts = append(parts, e.say("Idle"))
	}
	return strings.Join(parts, "    /    "), "play"
}

func (e *studio) historyTicks(m *historyEntry) string {
	if m.To-m.From <= 1 {
		return fmt.Sprintf(e.say("Tick %d"), m.To)
	}
	return fmt.Sprintf(e.say("Ticks %d to %d"), m.From+1, m.To)
}

func (e *studio) historyOutcome(m *historyEntry) string {
	if m.Method != agent.MethodPlayDo {
		return ""
	}
	switch m.Event {
	case "goal":
		return e.say("Goal reached")
	case "fell":
		return e.say("Fall")
	case "fault":
		return e.say("Script error")
	case "failure":
		return e.say("Simulation error")
	}
	switch m.Ended {
	case "":
		return e.say("Running")
	case agent.PlayTime:
		return e.say("Limit reached")
	case agent.PlayUnmet:
		return e.say("Condition unmet")
	case "interrupted":
		return e.say("Interrupted")
	case agent.PlayDone:
		if m.Until {
			return e.say("Condition met")
		}
		return e.say("Completed")
	}
	return e.say("Stopped")
}

func (e *studio) showHistoryEntry(a *historyArchive, h *agentHistory, m *historyEntry, back func()) {
	title, _ := e.historyAction(m)
	s := &sheet{name: "agent-entry", title: title, note: fmt.Sprintf(e.say("Connection %d"), m.Client) + "    /    " + m.Method, back: back}
	s.foot = []popupItem{{action{label: "Back", key: "Esc"}, back}}
	if m.Source != nil {
		s.foot = append(s.foot, e.agentOpenSource(m.Source))
	}
	s.foot = append(s.foot, popupItem{action{label: "Replay", icon: "play", primary: true}, func() {
		e.showAgentReplay(a, h, m, func() { e.showSheet(s) })
	}})
	s.rows = func(string) []sheetRow {
		rows := []sheetRow{{label: "Preview", note: e.historyTicks(m), dim: true}}
		add := func(label, note string) { rows = append(rows, sheetRow{label: label, note: note, dim: true}) }
		if m.Agent != "" {
			add("Client", m.Agent)
		}
		if m.Edit != nil {
			add("Object", m.Edit.Object)
			add("Position", fmt.Sprint(m.Edit.Position))
		}
		if m.Method == agent.MethodPlayDo && m.Step > 0 {
			add("Step in request", fmt.Sprintf("%d / %d", m.Step, m.Count))
			add("Ticks played", fmt.Sprintf("%d / %d", m.To-m.From, m.Requested))
			result := e.historyOutcome(m)
			if m.EventTick != 0 {
				result += "    /    " + fmt.Sprintf(e.say("Tick %d"), m.EventTick)
			}
			add("Outcome", result)
			if src := m.Source; src != nil {
				file := src.File
				if src.Line != 0 {
					file += fmt.Sprintf(":%d", src.Line)
				}
				add("Script", file)
			}
			position := func(p *playtest.Vec) string { return fmt.Sprintf("%.2f, %.2f, %.2f", p[0], p[1], p[2]) }
			if m.Before != nil && m.After != nil {
				add("Start position", position(m.Before))
				add("End position", position(m.After))
			}
		}
		if m.Film > 0 {
			add("Requested frames", fmt.Sprintf(e.say("Every %d ticks"), m.Film))
		} else if m.Picture {
			add("Requested picture", "PNG")
		}
		return rows
	}
	e.showSheet(s)
}
