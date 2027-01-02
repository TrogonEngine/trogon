package studio

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// Only complete intervals can be run against a saved scene. Never invent
// idle input for missing ticks before attachment or during manual play.
func (r *agentReplay) replayLimit() string {
	if r.liveEdit {
		return "Live edits changed this run. Start again without editing."
	}
	var tick uint64
	for _, m := range r.entries {
		if m.Method != agent.MethodPlayDo {
			continue
		}
		if m.From != tick || m.To < m.From {
			return "Start sharing at spawn and let the agent play every tick."
		}
		if m.Ended == "" {
			return "Wait for the current move to finish."
		}
		tick = m.To
		if tick > maxPreviewTicks || tick == maxPreviewTicks && m.Event == "failure" && m.EventTick == m.To+1 {
			return "Choose a run of up to 36000 ticks."
		}
		if m.Event == "failure" && m.EventTick == m.To+1 {
			tick++
		}
	}
	if tick == 0 {
		return "No completed moves to run."
	}
	return ""
}

type stepComparison struct {
	entry   int
	tick    uint64
	event   string
	source  *AgentSource
	delta   float64
	changed bool
}

func (r *agentReplay) compare(ctx context.Context, root, scene string) (results []stepComparison, err error) {
	if reason := r.replayLimit(); reason != "" {
		return nil, errors.New(reason)
	}
	g := &agentGame{ctx: ctx, flat: r.flat, app: newAgentApp(), sources: make(map[string]*AgentSource)}
	if err = g.app.Start(); err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, g.stop(), g.app.Shutdown()) }()
	if g.saved, err = project.ReadSaved(g.app, root, scene); err != nil {
		return nil, err
	}
	if err = g.start(); err != nil {
		return nil, err
	}
	bottom := g.Position()[1] - 8
	finished := false
	for i, m := range r.entries {
		if m.Method != agent.MethodPlayDo {
			continue
		}
		held, tapped := strings.Split(m.Held, " + "), strings.Split(m.Tapped, " + ")
		step := stepComparison{entry: i}
		// Reproduce the actual duration including early stops, with taps
		// applied for one tick. Pitch only affects the view.
		end := m.To
		if m.Event == "failure" && m.EventTick == end+1 {
			end++
		}
		for tick := m.From + 1; tick <= end; tick++ {
			buttons, keys := runtimeControls(func(name string) bool {
				return slices.Contains(held, name) || tick == m.From+1 && slices.Contains(tapped, name)
			})
			if m.Turn != nil && !g.flat {
				g.yaw -= m.Turn[0] * .003
			}
			if fault := g.stepWith(m.Held, buttons, keys); fault != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				step.source = g.sources[fault.Error()]
				step.event, step.tick = "failure", tick
				if step.source != nil {
					step.event = "fault"
				}
				results = append(results, compareOutcome(step, m))
				return results, nil
			}
			if !finished {
				switch {
				case g.ReachedArea("Goal"):
					step.event = "goal"
				case g.run != nil && g.run.Result().Fell || !g.flat && g.Position()[1] < bottom:
					step.event = "fell"
				}
				if step.event != "" {
					step.tick, finished = tick, true
				}
			}
		}
		if m.After != nil {
			for axis, value := range g.Position() {
				step.delta = math.Hypot(step.delta, value-m.After[axis])
			}
		}
		results = append(results, compareOutcome(step, m))
	}
	return results, nil
}

func compareOutcome(c stepComparison, m historyEntry) stepComparison {
	c.changed = c.delta > .01 || c.event != m.Event || c.tick != m.EventTick
	if c.event == "fault" && c.source != nil && m.Source != nil && *c.source != *m.Source {
		c.changed = true
	}
	return c
}

func (r *agentReplay) compareSaved() {
	e := r.e
	r.seek(r.at)
	back := func() { e.showSheet(r.s) }
	explain := func(message string) {
		e.showSheet(&sheet{name: "agent-recheck", title: "Compare run", back: back,
			rows: func(string) []sheetRow { return textRows(message) },
			foot: []popupItem{{action{label: "Back", key: "Esc"}, back}}})
	}
	if reason := r.replayLimit(); reason != "" {
		explain(e.say(reason))
		return
	}
	if err := e.canAgentPlaytest(); err != nil {
		explain(sentence(err))
		return
	}
	if e.scene.Document.Dirty() {
		explain(e.say("Save this scene before testing"))
		return
	}
	root, scene := e.root, e.scene.Path
	e.agentJob(scene, "Replaying inputs on the saved scene", back, func(ctx context.Context) func() {
		runs, err := r.compare(ctx, root, scene)
		return func() {
			if err != nil {
				explain(sentence(err))
				return
			}
			s := &sheet{name: "agent-comparison", title: "Replay comparison", note: scene, back: back}
			s.foot = []popupItem{{action{label: "Back", key: "Esc"}, back}, {action{label: "Run again", icon: "refresh"}, r.compareSaved}}
			var rows []sheetRow
			summary := "Recorded events and positions match"
			for _, c := range runs {
				m := &r.entries[c.entry]
				title, _ := e.historyAction(m)
				label := fmt.Sprintf("%02d    %s", m.Number, title)
				icon := "check"
				if c.changed {
					summary = "The saved scene produced a different result"
					icon = "warning"
					if (m.Event == "fault" || m.Event == "failure") && c.event == "" {
						icon = "check"
					}
				}
				describe := func(event string, tick uint64) string {
					if event == "" {
						return e.say("Completed")
					}
					return e.historyOutcome(&historyEntry{Method: agent.MethodPlayDo, Event: event}) + "    /    " + fmt.Sprintf(e.say("Tick %d"), tick)
				}
				note := describe(c.event, c.tick)
				if c.changed {
					if c.event != m.Event || c.tick != m.EventTick {
						note = describe(m.Event, m.EventTick) + " → " + note
					} else if c.delta > .01 {
						note = fmt.Sprintf(e.say("Position differs by %.2f m"), c.delta)
					} else {
						note = e.say("Script error moved")
					}
				}
				if c.event == "fault" || c.event == "failure" || c.event == "fell" {
					icon = "warning"
				}
				rows = append(rows, sheetRow{label: label, raw: true, icon: icon, id: fmt.Sprintf("step-%d", m.Number), note: note, do: func() { r.selectEntry(m); back() }})
				if c.event == "failure" || c.event == "fault" {
					if !c.changed && summary == "Recorded events and positions match" {
						summary = "Failure reproduced"
					}
					if c.source != nil {
						s.foot = append(s.foot, e.agentOpenSource(c.source))
					}
				}
			}
			rows = append([]sheetRow{{heading: true, label: summary}}, rows...)
			s.rows = func(string) []sheetRow { return rows }
			e.showSheet(s)
		}
	})
}
