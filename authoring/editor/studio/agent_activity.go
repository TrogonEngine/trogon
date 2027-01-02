package studio

import (
	"fmt"
	"strings"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/internal/runtimeplay"
)

func (e *studio) clientAccess() map[string]string {
	if e.tester.access == nil {
		e.tester.access = map[string]string{"codex": "control", "claude": "control", "player": "control"}
	}
	return e.tester.access
}

func (e *studio) openAccess() {
	s := &sheet{name: "agent-access", title: "Client permissions", back: e.openRuntimeMCP}
	s.foot = []popupItem{{action{label: "Back", key: "Esc"}, s.back}}
	if e.runtimeMCP != nil {
		s.problem = e.say("Stop sharing to change permissions.")
	}
	access := e.clientAccess()
	s.rows = func(string) []sheetRow {
		var rows []sheetRow
		for _, id := range []string{"codex", "claude", "player"} {
			label := map[string]string{"codex": "OpenAI Codex", "claude": "Claude Code", "player": e.say("Other clients")}[id]
			rows = append(rows, sheetRow{heading: true, label: label})
			for _, level := range []string{"off", "read", "control", "edit"} {
				text := map[string]string{"off": "Off", "read": "Observe", "control": "Play", "edit": "Play and edit live objects"}[level]
				icon := ""
				if access[id] == level {
					icon = "check"
				}
				rows = append(rows, sheetRow{label: text, icon: icon, id: id + "-" + level, mark: access[id] == level, off: s.problem, do: func() { access[id] = level; e.openAccess() }})
			}
		}
		return rows
	}
	e.showSheet(s)
}

func (e *studio) activityRow(external bool, back func()) sheetRow {
	label := "Client activity"
	if external {
		label = "Standalone game activity"
	}
	return sheetRow{id: "activity", label: label, icon: "eye", do: func() { e.showActivity(external, back) }}
}

func (e *studio) showActivity(external bool, back func()) {
	title := "Client activity"
	if external {
		title = "Standalone game activity"
	}
	s := &sheet{name: "agent-activity", title: title, back: back}
	if external {
		s.width = 800
	}
	s.foot = []popupItem{{action{label: "Back", key: "Esc"}, back}, {action{label: "Refresh", icon: "refresh"}, func() { e.showActivity(external, back) }}}
	var log runtimeplay.Log
	refresh := func() {
		s.problem = ""
		if external {
			var err error
			log, err = runtimeplay.ReadLog(e.root)
			if err != nil {
				s.problem = e.say("No standalone game activity for this project.")
			}
		} else if l := e.runtimeMCP; l != nil {
			log = l.monitor.Review(l.plugin.Sessions())
		}
		if log.Problem != "" {
			s.problem = log.Problem
		}
		if !log.Started.IsZero() {
			s.note = log.Started.Local().Format(time.DateTime)
		}
	}
	refresh()
	last := time.Now()
	s.animate = func(now time.Time) bool {
		if now.Sub(last) < time.Second {
			return false
		}
		last = now
		refresh()
		return true
	}
	s.ask = "Filter by action, outcome or tick"
	if external {
		s.ask = "Filter by object, scene, action or tick"
	}
	s.rows = func(query string) []sheetRow {
		if !external && e.runtimeMCP != nil {
			refresh()
		}
		if log.Started.IsZero() {
			return nil
		}
		var rows []sheetRow
		if query == "" {
			p := log.Performance
			if len(log.Clients) > 0 {
				rows = append(rows, sheetRow{label: "Connected clients", note: strings.Join(log.Clients, ", "), dim: true})
			}
			rate := "…"
			if p.FPS > 0 {
				rate = fmt.Sprintf("%.1f FPS    /    %d ms max", p.FPS, p.Longest)
			}
			rows = append(rows, sheetRow{label: "Host frame rate", note: rate, dim: true},
				sheetRow{label: "Slow frames / stalls", note: fmt.Sprintf("%d    /    %d", p.SlowFrames, p.Stalls), dim: true},
				sheetRow{label: "Go heap / peak", note: fmt.Sprintf("%.1f MiB    /    %.1f MiB", float64(p.Heap)/(1<<20), float64(p.Peak)/(1<<20)), dim: true})
			if p.MemoryWarning {
				rows = append(rows, sheetRow{label: "Go heap above 512 MiB", icon: "warning", dim: true})
			}
			// A running clock can be within budget while the window still
			// has no image. Put the missing view ahead of healthy frames.
			var launch []sheetRow
			if external && log.Startup != nil {
				launch = e.startupRows(log.Startup)
				if log.Startup.FirstPresent == 0 {
					rows = append(rows, launch...)
					launch = nil
				}
			}
			rows = append(rows, e.activityProfiles(s, log, query)...)
			rows = append(rows, e.diagnosisRows(log.Diagnosis)...)
			rows = append(rows, launch...)
		} else {
			rows = e.activityProfiles(s, log, query)
		}
		for i := len(log.Entries) - 1; i >= 0; i-- {
			m := log.Entries[i]
			label := strings.TrimSpace(m.Agent + "    /    " + m.Method + "    " + m.Action)
			note := fmt.Sprintf("%d → %d    %s", m.From, m.To, m.Ended)
			icon := "play"
			if m.Fault != "" {
				icon = "warning"
				note = e.say("Script error") + "    /    " + note
			} else if m.Stuck {
				icon = "warning"
				note = e.say("Possibly stuck") + "    /    " + note
			}
			if query != "" && !matches(query, label+" "+note+" "+m.Scene) {
				continue
			}
			rows = append(rows, sheetRow{label: label, raw: true, id: fmt.Sprintf("item-%d", i), note: note, icon: icon, do: func() {
				detail := &sheet{name: "agent-action", title: label, note: m.Scene + "    /    " + m.At.Local().Format(time.DateTime), back: func() { e.showSheet(s) }}
				detail.foot = []popupItem{{action{label: "Back", key: "Esc"}, detail.back}}
				detail.rows = func(string) []sheetRow {
					rows := []sheetRow{{label: "Preview", note: note, dim: true}, {label: "Start position", note: fmt.Sprint(m.Before), dim: true}, {label: "End position", note: fmt.Sprint(m.After), dim: true}}
					if m.Cost.HeapBytes > 0 {
						rows = append(rows, sheetRow{label: "Step performance", note: fmt.Sprintf("Longest frame %.2f ms    /    Peak heap %.1f MiB", m.Cost.FrameMS, float64(m.Cost.HeapBytes)/(1<<20)), dim: true})
					}
					if m.Fault != "" {
						rows = append(rows, textRows(m.Fault)...)
					}
					return rows
				}
				e.showSheet(detail)
			}})
		}
		return rows
	}
	e.showSheet(s)
}
