//go:build agentapi

package agentapi

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/agent"
)

// simWorld resolves the world of a sim.* call: a play world that this
// session may simulate, or for a forked workspace its play copy. A workspace belongs to the session that created
// it, so two agents never step or reset each other's run.
func (p *Plugin) simWorld(s *session, name string) (*core.World, *worldState, error) {
	w, ws, err := p.world(name)
	if err != nil {
		return nil, nil, err
	}
	// A forked workspace simulates on its step-only play copy (workspace.go).
	if sw, sws, ok, err := p.forkSim(s, w, ws); ok {
		return sw, sws, err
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

// requestTicks asks for n more ticks of w and returns the tick w reaches
// once they and the ticks asked before have run: a step-only world's own
// ticks, otherwise the App clock's.
func requestTicks(w *core.World, n int) uint64 {
	if w.StepOnly() {
		target := w.Tick() + uint64(w.PendingTicks()) + uint64(n)
		_ = w.RequestTicks(n) // n >= 1 and the world is step-only
		return target
	}
	clk := w.App().Clock()
	target := clk.Tick() + uint64(clk.RequestedTicks()) + uint64(n)
	clk.RequestTicks(n)
	return target
}

// simStep serves sim.step: it asks the clock for exact ticks and waits,
// one frame at a time, until they have run. With Config.StepOnly the clock
// is paused, so these are the only ticks: the same batches and inputs
// between the same steps give the same state hash.
//
// A workspace is step-only and counts its own ticks; any other play world
// shares the App's clock, so stepping it advances every free play world.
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
		target = requestTicks(w, prm.Ticks)
		return nil
	})
	if err != nil {
		return nil, err
	}
	res := &agent.SimResult{}
	for {
		done := false
		err := p.do(ctx, func() error {
			w, ws, err := p.simWorld(c.sess, prm.World)
			if err != nil {
				return err
			}
			if w.Tick() < target {
				return nil
			}
			res.Tick, res.StateHash, res.Revision = w.Tick(), hashString(w.StateHash()), ws.rev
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
		res.Tick, res.StateHash, res.Revision = w.Tick(), hashString(w.StateHash()), ws.rev
		return nil
	})
	return res, err
}

// inputEvent converts one wire event.
func inputEvent(e agent.InputEvent) (core.InputEvent, error) {
	ev := core.InputEvent{Source: core.SourceAgent, Pad: e.Pad, Code: e.Code, X: e.X, Y: e.Y}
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
	case "connect", "disconnect":
		ev.Kind, ev.Device = core.InputConnect, core.DeviceGamepad
		if e.Kind == "disconnect" {
			ev.Kind = core.InputDisconnect
		}
	case "touch", "touch_cancel":
		ev.Kind, ev.Device = core.InputTouch, core.DeviceTouch
		if e.Kind == "touch_cancel" {
			ev.Kind = core.InputTouchCancel
		}
	default:
		return ev, fmt.Errorf("unknown kind %q", e.Kind)
	}
	switch e.Device {
	case "":
	case "keyboard":
		ev.Device = core.DeviceKeyboard
	case "mouse":
		ev.Device = core.DeviceMouse
	case "gamepad":
		ev.Device = core.DeviceGamepad
	case "touch":
		ev.Device = core.DeviceTouch
	default:
		return ev, fmt.Errorf("unknown device %q", e.Device)
	}
	switch {
	case e.Pad > core.MaxPads || e.Pad != 0 && ev.Device != core.DeviceGamepad:
		return ev, fmt.Errorf("pad %d: it needs device gamepad and a number up to %d", e.Pad, core.MaxPads)
	case (ev.Kind == core.InputTouch || ev.Kind == core.InputTouchCancel) && ev.Device != core.DeviceTouch:
		return ev, fmt.Errorf("%s events need device touch", e.Kind)
	case ev.Device == core.DeviceTouch && e.Code >= core.MaxTouches:
		return ev, fmt.Errorf("finger %d: a touch screen has fingers 0 to %d", e.Code, core.MaxTouches-1)
	case (ev.Kind == core.InputPress || ev.Kind == core.InputRelease) && e.Code >= core.InputCodes:
		return ev, fmt.Errorf("code %d is out of range", e.Code)
	case ev.Kind == core.InputAxis && (ev.Device != core.DeviceGamepad || e.Code >= core.GamepadAxes):
		return ev, fmt.Errorf("axis events need device gamepad and a code below %d", core.GamepadAxes)
	}
	return ev, nil
}

// simInjectInput serves sim.inject_input: the events are pushed, tagged
// with SourceAgent, and the world's next tick applies them. A workspace
// (step-only) has an input of its own. For another play world the first
// injection masks the App's other sources (blueprint §15.14: agent modes
// mask hardware), which queues an input reset ahead of the events, the
// same way in every run.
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
		// A step-only workspace has its own input, applied on its own
		// next tick: the App's input, which the human at the editor
		// keeps, is not touched. Any other play world takes the App's,
		// with the hardware masked.
		in := w.Input()
		if !w.StepOnly() {
			agentOnly := core.Sources(core.SourceAgent)
			if in.Accepted() != agentOnly {
				in.SetAccepted(agentOnly)
			}
		}
		for _, ev := range evs {
			if !in.Push(ev) {
				return errorf(core.CodeQuota, "the input queue is full; step before injecting more")
			}
			res.Queued++
		}
		res.Tick, res.StateHash, res.Revision = w.Tick(), hashString(w.StateHash()), ws.rev
		return nil
	})
	return res, err
}
