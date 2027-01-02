package main

import (
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/testing/playtest/scenario"
)

type liveScenario struct {
	Plan     scenario.Plan     `json:"scenario"`
	Pictures map[string]string `json:"pictures,omitempty"`
	Record   bool              `json:"record,omitempty"`
}

type liveObservation struct {
	Step    int         `json:"step"`
	Tick    uint64      `json:"tick"`
	Action  string      `json:"action"`
	Expect  string      `json:"expect,omitempty"`
	Passed  bool        `json:"passed"`
	Picture *frameCheck `json:"picture,omitempty"`
	Reason  string      `json:"reason,omitempty"`
}

type liveResult struct {
	Start        uint64            `json:"start_tick"`
	Ticks        int               `json:"ticks"`
	Failures     int               `json:"failures"`
	Observations []liveObservation `json:"observations"`
	Cost         *scenario.Cost    `json:"cost,omitempty"`
}

// A long hold can span several play.do calls. Limit the budget to these
// calls and stop sending chunks as soon as one exceeds it.
func (r *liveResult) measure(cost agent.PlayCost, budget scenario.Budget) string {
	if budget == (scenario.Budget{}) {
		return ""
	}
	if budget.FrameMS > 0 && cost.FrameMS <= 0 || budget.HeapBytes > 0 && cost.HeapBytes == 0 {
		return "runtime did not report the requested step measurements"
	}
	if r.Cost == nil {
		r.Cost = &scenario.Cost{}
	}
	r.Cost.FrameMS = max(r.Cost.FrameMS, cost.FrameMS)
	r.Cost.HeapBytes = max(r.Cost.HeapBytes, cost.HeapBytes)
	return r.Cost.Exceeded(budget)
}

// Validate everything that can be checked before the first play.do.
// Attached games can expose arbitrary state through Playable.See.
func (q *liveScenario) prepare(look agent.PlayResult) (map[string]*scenario.Test, error) {
	p, err := q.Plan.Expand()
	if err != nil {
		return nil, err
	}
	if len(p.Trace) != 0 {
		return nil, errors.New("saved-scene hashes cannot be compared with a live game")
	}
	tests, err := p.Conditions()
	if err != nil {
		return nil, err
	}
	var target struct{ Scene, Mode string }
	if p.Scene != "" || p.Mode != "" {
		if json.Unmarshal(look.State, &target) != nil || p.Scene != "" && p.Scene != target.Scene || p.Mode != "" && p.Mode != target.Mode {
			return nil, errors.New("the current game does not match the scenario")
		}
	}
	available := map[string]bool{"idle": true}
	for _, a := range look.Actions {
		if !a.Off {
			available[a.Name] = true
		}
	}
	for i, s := range p.Steps {
		for action := range strings.SplitSeq(s.Action, "+") {
			if !available[action] || action == "idle" && s.Action != "idle" {
				return nil, fmt.Errorf("step %d: unavailable action %q", i+1, action)
			}
		}
		switch s.Expect {
		case "", "running", "grounded", "safe", "goal", "moved":
		default:
			if tests[s.Expect] == nil {
				return nil, fmt.Errorf("step %d: unknown check %q", i+1, s.Expect)
			}
		}
	}
	if q.Record && len(q.Pictures) == 0 {
		return nil, errors.New("record needs named pictures")
	}
	seen := map[string]bool{}
	for number, label := range q.Pictures {
		n, err := strconv.Atoi(number)
		if err != nil || n < 1 || n > len(p.Steps) || strconv.Itoa(n) != number || strings.TrimSpace(label) == "" || len(label) > 96 || seen[label] {
			return nil, errors.New("pictures must map expanded step numbers to unique short baseline names")
		}
		seen[label] = true
	}
	q.Plan = p
	return tests, nil
}

type liveState struct {
	Position *[3]float64 `json:"position"`
	Grounded bool        `json:"grounded"`
	Fell     *bool       `json:"fell"`
	Goal     bool        `json:"goal_reached"`
	Objects  []struct {
		Fault string `json:"script_error"`
	} `json:"objects"`
}

func checkLive(s scenario.Step, before, after liveState, fell bool, raw json.RawMessage, test *scenario.Test) string {
	passed := false
	switch s.Expect {
	case "", "running":
		return ""
	case "moved":
		if a, b := before.Position, after.Position; a != nil && b != nil {
			passed = math.Hypot(a[0]-b[0], a[2]-b[2]) >= .1
		}
	case "grounded":
		passed = after.Grounded
	case "goal":
		passed = after.Goal
	case "safe":
		passed = after.Fell != nil && !fell
	default:
		var state any
		if err := json.Unmarshal(raw, &state); err != nil {
			return err.Error()
		}
		if !test.Holds(state) {
			return test.Unmet()
		}
		passed = true
	}
	if !passed {
		return "expected " + s.Expect
	}
	return ""
}

func (b *bridge) runScenario(args map[string]json.RawMessage) (result *toolResult, rpc *rpcError) {
	bad := func(err error) (*toolResult, *rpcError) {
		return errorResult(core.CodeInvalid, err.Error(), 0, nil), nil
	}
	raw, _ := json.Marshal(args)
	q := liveScenario{Plan: scenario.Plan{Repeat: 1}}
	if err := jsonv2.Unmarshal(raw, &q, jsonv2.RejectUnknownMembers(true)); err != nil {
		return bad(err)
	}
	raw, fail := b.forward(agent.MethodPlayLook, json.RawMessage("{}"))
	if fail != nil {
		return fail, nil
	}
	var look agent.PlayResult
	if err := json.Unmarshal(raw, &look); err != nil {
		return bad(err)
	}
	tests, err := q.prepare(look)
	if err != nil {
		return bad(err)
	}
	var state liveState
	if err = json.Unmarshal(look.State, &state); err != nil {
		return bad(err)
	}
	report := liveResult{Start: look.Tick}
	fell := state.Fell != nil && *state.Fell
	// Never reconnect after a partial run or send a release to a new game.
	conn := b.eng.conn
	started := false
	defer func() {
		if started && conn != nil && b.eng.conn == conn {
			if _, f := b.forward(agent.MethodPlayRelease, json.RawMessage("{}")); f != nil && result != nil && !result.IsError {
				result = f
			}
		}
	}()
	for i, s := range q.Plan.Steps {
		o := liveObservation{Step: i + 1, Action: s.Action, Expect: s.Expect}
		before := state
		var last agent.PlayResult
		for left := s.Ticks; left > 0; {
			step := agent.PlayStep{Ticks: min(left, 300)}
			if s.Action != "idle" {
				step.Hold = strings.Split(s.Action, "+")
			}
			request, _ := json.Marshal(agent.PlayDoParams{Steps: []agent.PlayStep{step}, Stop: []string{"fault", "failure"}})
			raw, fail = b.forward(agent.MethodPlayDo, request)
			if fail != nil {
				return fail, nil
			}
			started = true
			last = agent.PlayResult{}
			if err := json.Unmarshal(raw, &last); err != nil {
				return bad(err)
			}
			o.Tick = last.Tick
			if last.Ran < 0 || last.Ran > step.Ticks {
				return bad(errors.New("invalid runtime tick count"))
			}
			left -= last.Ran
			report.Ticks += last.Ran
			state = liveState{}
			if err = json.Unmarshal(last.State, &state); err != nil {
				return bad(err)
			}
			fell = fell || state.Fell != nil && *state.Fell
			for _, event := range last.Events {
				switch event.Name {
				case "fell":
					fell = true
				case "fault", "failure":
					o.Reason = event.Name + " " + event.Detail
				}
			}
			for _, obj := range state.Objects {
				if obj.Fault != "" {
					o.Reason = obj.Fault
					break
				}
			}
			if o.Reason == "" && (last.Ended != agent.PlayDone || last.Ran != step.Ticks) {
				o.Reason = "move interrupted: " + last.Ended
			}
			if o.Reason == "" {
				o.Reason = report.measure(last.Cost, q.Plan.Budget)
			}
			if o.Reason != "" {
				break
			}
		}
		if o.Reason == "" {
			o.Reason = checkLive(s, before, state, fell, last.State, tests[s.Expect])
		}
		if label := q.Pictures[strconv.Itoa(o.Step)]; label != "" && o.Reason == "" {
			name, _ := json.Marshal(label)
			record, _ := json.Marshal(q.Record)
			shot, rpcErr := b.visual(map[string]json.RawMessage{"baseline": name, "record": record})
			if rpcErr != nil || shot.IsError {
				return shot, rpcErr
			}
			var frame frameCheck
			if err = json.Unmarshal([]byte(shot.Content[0].Text), &frame); err != nil {
				return bad(err)
			}
			o.Picture = &frame
			if frame.Review {
				o.Reason = "visual mismatch: " + label
			}
		}
		o.Passed = o.Reason == ""
		report.Observations = append(report.Observations, o)
		if !o.Passed {
			report.Failures++
			break
		}
	}
	return textResult(report), nil
}
