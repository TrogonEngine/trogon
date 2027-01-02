//go:build agentapi

package agentapi

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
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

// stepWait is a call that waits for ticks it asked for.
type stepWait struct {
	w      *core.World // the step-only world that runs them, or nil for the App clock
	n      int
	target uint64 // the tick at which they and those asked before have run
	lost   bool   // a restore dropped them
}

// ended reports whether the ticks have run on w. It fails if they never will.
func (s *stepWait) ended(w *core.World) (bool, error) {
	if s.lost {
		return false, errorf(core.CodeConflict, "the world went back to a checkpoint meanwhile, which dropped the ticks that had not run")
	}
	return w.Tick() >= s.target, nil
}

// requestTicks asks for n more ticks of w: a step-only world's own ticks,
// otherwise the App clock's. The caller ends the wait with endWait or
// abandonWait.
func (p *Plugin) requestTicks(w *core.World, n int) *stepWait {
	s := &stepWait{n: n}
	if w.StepOnly() {
		s.w, s.target = w, w.Tick()+uint64(w.PendingTicks())+uint64(n)
		_ = w.RequestTicks(n) // n >= 1 and the world is step-only
	} else {
		clk := p.app.Clock()
		s.target = clk.Tick() + uint64(clk.RequestedTicks()) + uint64(n)
		p.stepsEnd = s.target
		clk.RequestTicks(n)
	}
	p.steps = append(p.steps, s)
	return s
}

// endWait takes back the ticks of s that have not run and returns how many
// those are. Calls that asked later wait that much less. It runs on the App
// goroutine.
func (p *Plugin) endWait(s *stepWait) int {
	i := slices.Index(p.steps, s)
	if i < 0 {
		return 0
	}
	p.steps = slices.Delete(p.steps, i, i+1)
	clk := p.app.Clock()
	tick, queued := clk.Tick(), clk.RequestedTicks()
	if s.w != nil {
		tick, queued = s.w.Tick(), s.w.PendingTicks()
	}
	if tick >= s.target {
		return 0
	}
	left := min(s.n, int(s.target-tick), queued)
	if s.w != nil {
		s.w.CancelTicks(left)
	} else {
		clk.CancelTicks(left)
		p.stepsEnd -= min(p.stepsEnd, uint64(left))
	}
	for _, later := range p.steps[i:] {
		if later.w == s.w {
			later.target -= uint64(left)
		}
	}
	return left
}

// dropWaits ends the waits for ticks of w that a restore has dropped.
func (p *Plugin) dropWaits(w *core.World) {
	var by *core.World // as in stepWait
	if w.StepOnly() {
		by = w
	} else {
		p.stepsEnd = 0
	}
	p.steps = slices.DeleteFunc(p.steps, func(s *stepWait) bool {
		s.lost = s.lost || s.w == by
		return s.lost
	})
}

// abandonWait ends the wait of a call that failed with err, so that its ticks
// do not move the world on afterwards. It returns the error to answer with. s
// is nil if the call asked for no ticks.
func (p *Plugin) abandonWait(s *stepWait, err error) error {
	if s == nil {
		return err
	}
	left := make(chan int, 1)
	p.post("take ticks back", func() { left <- p.endWait(s) })
	select {
	case n := <-left:
		if ae, ok := err.(*apiError); ok && ae.code == core.CodeQuota && s.n > 1 {
			return errorf(core.CodeQuota, "the request passed its deadline after %d of %d ticks; the rest will not run: ask for less", s.n-n, s.n)
		}
	case <-time.After(playMargin): // it is still done at the next safe point
	case <-p.group.Context().Done():
	}
	return err
}

// stepping reports whether ticks that sim.* asked for are still to run. Those
// of a workspace would move the game too once play.do has stopped the clock.
func (p *Plugin) stepping() bool {
	for _, w := range p.app.Worlds() {
		if w.PendingTicks() > 0 {
			return true
		}
	}
	clk := p.app.Clock()
	return clk.RequestedTicks() > 0 && clk.Tick() < p.stepsEnd
}

// mayStep refuses ticks that would move the game that an agent holds with
// play.do: the ticks of a paused clock are ticks of the game too. The player
// may still step a world that ticks with its game, since it asks for that.
func (p *Plugin) mayStep(s *session, w *core.World) error {
	switch owner := p.play.owner; {
	case owner == 0 || owner == s.id && !w.StepOnly():
		return nil
	case owner == s.id:
		return errorf(core.CodeBusy, "a step of a workspace would move the game that you play: call play.release first")
	default:
		return &apiError{code: core.CodeBusy, retry: time.Second, msg: fmt.Sprintf("session %d is playing the game, which waits for it; this would move the game", owner)}
	}
}

// mayDisturb refuses a change of the clock or the input of w that would reach
// the game that another agent holds. The run up to now cannot be played again
// after such a change, so nobody can save it.
func (p *Plugin) mayDisturb(s *session, w *core.World, what string) error {
	if w.StepOnly() {
		return nil // it has a clock and an input of its own
	}
	if err := p.mayStep(s, w); err != nil {
		return err
	}
	if c := &p.play; c.spoiled == "" {
		c.run, c.spoiled = nil, what
	}
	return nil
}

// simStep serves sim.step: it asks the clock for exact ticks and waits,
// one frame at a time, until they have run. With Config.StepOnly the clock
// is paused, so these are the only ticks: the same batches and inputs
// between the same steps give the same state hash.
//
// A workspace is step-only and counts its own ticks; any other play world
// shares the App's clock, so stepping it advances every free play world.
// While an agent plays the game (play.do), the call fails with busy. A call
// that fails, as at its deadline, takes back the ticks that have not run.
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
	var wait *stepWait
	err = p.do(ctx, func() error {
		w, ws, err := p.simWorld(c.sess, prm.World)
		if err != nil {
			return err
		}
		if err := p.mayStep(c.sess, w); err != nil {
			return err
		}
		p.markStart(w, ws)
		wait = p.requestTicks(w, prm.Ticks)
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
			if ran, err := wait.ended(w); err != nil {
				return err
			} else if !ran {
				return p.mayStep(c.sess, w) // the game may have been taken meanwhile
			}
			res.Tick, res.StateHash, res.Revision = w.Tick(), hashString(w.StateHash()), ws.rev
			p.endWait(wait)
			done = true
			return nil
		})
		if err != nil {
			return nil, p.abandonWait(wait, err)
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

// inputHold is a session that keeps the App's input to agents for a play world
// that it injected events into.
type inputHold struct {
	session uint32
	world   string
}

// inputMask is what sim.inject_input did to the App's input. It is used on
// the App goroutine only.
type inputMask struct {
	holds    map[inputHold]bool
	accepted core.SourceMask // before the first of holds
}

// maskHardware lets the App's input take agent events only, for h.
func (p *Plugin) maskHardware(in *core.Input, h inputHold) {
	m, agentOnly := &p.masked, core.Sources(core.SourceAgent)
	if in.Accepted() != agentOnly {
		m.holds, m.accepted = map[inputHold]bool{}, in.Accepted()
		in.SetAccepted(agentOnly)
	}
	if m.holds != nil { // otherwise something else masked it, and unmasks it
		m.holds[h] = true
	}
}

// unmaskHardware ends the holds that gone names, and with the last one gives
// the person's keyboard and mouse back.
func (p *Plugin) unmaskHardware(gone func(inputHold) bool) {
	m := &p.masked
	if m.holds == nil {
		return
	}
	maps.DeleteFunc(m.holds, func(h inputHold, _ bool) bool { return gone(h) })
	if len(m.holds) > 0 {
		return
	}
	m.holds = nil
	if p.play.owner != 0 {
		p.play.accepted = m.accepted // for when the player lets the game go
	} else if in := p.app.Input(); in.Accepted() == core.Sources(core.SourceAgent) {
		in.SetAccepted(m.accepted)
	}
}

// simInjectInput serves sim.inject_input: the events are pushed, tagged
// with SourceAgent, and the world's next tick applies them. A workspace
// (step-only) has an input of its own. For another play world the first
// injection masks the App's other sources (blueprint §15.14: agent modes
// mask hardware), which queues an input reset ahead of the events, the
// same way in every run. The mask goes when the session ends or the world is
// destroyed. While another agent plays the game (play.do), the
// call fails with busy.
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
		if err := p.mayDisturb(c.sess, w, "sim.inject_input was called"); err != nil {
			return err
		}
		in := w.Input()
		if !w.StepOnly() {
			p.maskHardware(in, inputHold{c.sess.id, w.Name()})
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
