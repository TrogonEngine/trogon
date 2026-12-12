//go:build agentapi

package agentapi

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/trogonengine/trogon/contracts/agent"
	"github.com/trogonengine/trogon/core"
)

// simWorld resolves the world of a sim.* call: a play world that this
// session may simulate. A workspace belongs to the session that created
// it, so two agents never step or reset each other's run.
func (p *Plugin) simWorld(s *session, name string) (*core.World, *worldState, error) {
	w, ws, err := p.world(name)
	if err != nil {
		return nil, nil, err
	}
	if w.Mode() != core.WorldPlay {
		return nil, nil, errorf(core.CodeInvalid, "%s is not a play world", name)
	}
	if kind, _, _ := agent.ParseWorld(name); kind == agent.WorldWorkspace && ws.owner != s.id {
		return nil, nil, errorf(core.CodeDenied, "workspace %s belongs to another session", name)
	}
	return w, ws, nil
}

func hashString(h uint64) string { return fmt.Sprintf("%016x", h) }

// simStep serves sim.step: it asks the clock for exact ticks and waits,
// one frame at a time, until they have run. With Config.StepOnly the clock
// is paused, so these are the only ticks: the same batches and inputs
// between the same steps give the same state hash.
//
// Stage A worlds share the App's clock, so a step advances every play
// world of the App; Limits.MaxPlayWorlds keeps that to one by default.
func (p *Plugin) simStep(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.StepParams](params)
	if err != nil {
		return nil, err
	}
	if prm.Ticks < 1 {
		return nil, errorf(core.CodeInvalid, "ticks must be at least 1")
	}
	if prm.Ticks > p.limits.MaxStepTicks {
		return nil, errorf(core.CodeQuota, "%d ticks in one step; the limit is %d", prm.Ticks, p.limits.MaxStepTicks)
	}
	if err := c.sess.ticks.take(int64(prm.Ticks), p.now(), "simulation ticks"); err != nil {
		return nil, err
	}
	var target uint64
	err = p.do(ctx, func() error {
		w, ws, err := p.simWorld(c.sess, prm.World)
		if err != nil {
			return err
		}
		p.markStart(w, ws)
		clk := p.app.Clock()
		target = clk.Tick() + uint64(clk.RequestedTicks()) + uint64(prm.Ticks)
		clk.RequestTicks(prm.Ticks)
		return nil
	})
	if err != nil {
		return nil, err
	}
	res := &agent.SimResult{}
	for {
		done := false
		err := p.do(ctx, func() error {
			_, ws, err := p.simWorld(c.sess, prm.World)
			if err != nil {
				return err
			}
			if p.app.Clock().Tick() < target {
				return nil
			}
			w, _ := p.app.World(prm.World)
			res.Tick, res.StateHash, res.Revision = p.app.Clock().Tick(), hashString(w.StateHash()), ws.rev
			done = true
			return nil
		})
		if err != nil {
			return nil, err
		}
		if done {
			return res, nil
		}
	}
}

func (p *Plugin) simStateHash(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.WorldParams](params)
	if err != nil {
		return nil, err
	}
	res := &agent.SimResult{}
	err = p.do(ctx, func() error {
		w, ws, err := p.simWorld(c.sess, prm.World)
		if err != nil {
			return err
		}
		res.Tick, res.StateHash, res.Revision = p.app.Clock().Tick(), hashString(w.StateHash()), ws.rev
		return nil
	})
	return res, err
}

// inputEvent converts one wire event.
func inputEvent(e agent.InputEvent) (core.InputEvent, error) {
	ev := core.InputEvent{Source: core.SourceAgent, Code: e.Code, X: e.X, Y: e.Y}
	switch e.Kind {
	case "press":
		ev.Kind = core.InputPress
	case "release":
		ev.Kind = core.InputRelease
	case "axis":
		ev.Kind = core.InputAxis
	case "pointer":
		ev.Kind = core.InputPointer
	case "motion":
		ev.Kind = core.InputMotion
	case "scroll":
		ev.Kind = core.InputScroll
	case "focus":
		ev.Kind = core.InputFocus
	default:
		return ev, fmt.Errorf("unknown kind %q", e.Kind)
	}
	switch e.Device {
	case "", "keyboard":
		ev.Device = core.DeviceKeyboard
	case "mouse":
		ev.Device = core.DeviceMouse
	case "gamepad":
		ev.Device = core.DeviceGamepad
	default:
		return ev, fmt.Errorf("unknown device %q", e.Device)
	}
	switch {
	case (ev.Kind == core.InputPress || ev.Kind == core.InputRelease) && e.Code >= core.InputCodes:
		return ev, fmt.Errorf("code %d is out of range", e.Code)
	case ev.Kind == core.InputAxis && (ev.Device != core.DeviceGamepad || e.Code >= core.GamepadAxes):
		return ev, fmt.Errorf("axis events need device gamepad and a code below %d", core.GamepadAxes)
	}
	return ev, nil
}

// simInjectInput serves sim.inject_input: the events are pushed, tagged
// with SourceAgent, and the next tick applies them. The first injection
// masks the other sources (blueprint §15.14: agent modes mask hardware),
// which queues an input reset ahead of the events, the same way in every
// run.
func (p *Plugin) simInjectInput(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.InjectParams](params)
	if err != nil {
		return nil, err
	}
	if len(prm.Events) > p.limits.MaxInjectEvents {
		return nil, errorf(core.CodeQuota, "%d events in one call; the limit is %d", len(prm.Events), p.limits.MaxInjectEvents)
	}
	evs := make([]core.InputEvent, len(prm.Events))
	var problems []string
	for i, e := range prm.Events {
		ev, err := inputEvent(e)
		if err != nil {
			problems = append(problems, fmt.Sprintf("event %d: %v", i, err))
		}
		evs[i] = ev
	}
	if problems != nil {
		return nil, &apiError{code: core.CodeInvalid, msg: "input events rejected", details: problems}
	}
	res := &agent.SimResult{}
	err = p.do(ctx, func() error {
		w, ws, err := p.simWorld(c.sess, prm.World)
		if err != nil {
			return err
		}
		in := p.app.Input()
		agentOnly := core.Sources(core.SourceAgent)
		if in.Accepted() != agentOnly {
			in.SetAccepted(agentOnly)
		}
		for _, ev := range evs {
			if !in.Push(ev) {
				return errorf(core.CodeQuota, "the input queue is full; step before injecting more")
			}
			res.Queued++
		}
		res.Tick, res.StateHash, res.Revision = p.app.Clock().Tick(), hashString(w.StateHash()), ws.rev
		return nil
	})
	return res, err
}
