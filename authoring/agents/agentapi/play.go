//go:build agentapi

package agentapi

// The play methods: an agent plays the project's own game through its
// controls. The first play.do takes the game over: its clock stops and the
// person's keys are masked, so that the game waits while the agent thinks.
// play.release, or the end of the session, undoes both.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	xdraw "golang.org/x/image/draw"

	"github.com/trogonengine/trogon/authoring/agents/plays"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

const (
	maxPlaySteps = 256
	maxPlayMarks = 16
	maxPlayPlans = 32
	maxPlayRun   = 20_000
	maxPlaySee   = 64
	maxPlayState = 256 << 10
	playWidth    = 640
	// playMargin is the time kept at the end of a call to answer in.
	playMargin = 2 * time.Second
	// pictureWait is the longest wait for the pixels of a picture.
	pictureWait = 10 * time.Second
)

// playControl is the state of the game being played. It is used on the App
// goroutine only.
type playControl struct {
	agentID  string
	owner    uint32 // the session that plays, 0 for none
	paused   bool   // the clock before
	accepted core.SourceMask
	hands    plays.Hands
	call     *playCall // the one that runs, or that broke off
	marks    []playMark
	nextMark uint64
	trying   bool // play.try has yet to bring the game back
	leaving  bool // the player went meanwhile: release the game after that

	// What was played since the game started, for play.save.
	run     []agent.PlayStep
	runTick uint64         // the tick that run comes to
	last    agent.PlayStep // what is still held
	spoiled string         // why run is not all that happened
	view    [2]int         // the picture that a step pointed into
}

type playMark struct {
	id      string
	restore func() error
	run     []agent.PlayStep
	knobs   map[string]float64
	hands   plays.Hands
	input   core.InputSnapshot
	held    core.HeldActions
}

// markGame saves the game with all that its next tick depends on.
func (p *Plugin) markGame(g *agent.Playable) (playMark, error) {
	restore, err := g.Mark()
	if err != nil {
		return playMark{}, errorf(core.CodeConflict, "the game cannot be marked now: %v", err)
	}
	c := &p.play
	c.catchUp(p.app.Clock().Tick())
	return playMark{restore: restore, run: slices.Clip(c.run), knobs: plays.Knobs(g),
		hands: c.hands, input: p.app.Input().SaveSnapshot(), held: g.Controls.Held()}, nil
}

// wrote adds a step to the run.
func (c *playControl) wrote(st agent.PlayStep) {
	if len(c.run) >= maxPlayRun {
		c.spoiled = fmt.Sprintf("the run has more than %d steps", maxPlayRun)
	}
	if c.spoiled != "" {
		c.run = nil
		return
	}
	c.run = append(c.run, st)
}

// catchUp adds the ticks that no call counted: those before the agent came,
// and one that was asked for when a call broke off.
func (c *playControl) catchUp(tick uint64) {
	if c.call != nil {
		c.call.cut("interrupted")
	}
	if tick > c.runTick {
		st := c.last
		st.Ticks = int(tick - c.runTick)
		c.wrote(st)
		c.runTick = tick
	}
}

// watchPlayer notes when a person plays, since a run then has more in it than
// the agent did. Only the mouse and the focus can be written down: the mouse
// may have turned the view that the agent plays on from, and a game may pause
// while its window is behind another one.
func (p *Plugin) watchPlayer(ctx *core.SystemCtx) {
	c := &p.play
	if c.owner != 0 || c.spoiled != "" {
		return
	}
	in := ctx.MustResource[*core.InputSnapshot]()
	if away := !in.Focused(); away != c.last.Away {
		c.catchUp(in.Tick() - 1)
		c.last.Away = away
	}
	for _, ev := range in.Events() {
		switch ev.Kind {
		case core.InputPress, core.InputAxis, core.InputScroll, core.InputText, core.InputTouch:
			c.spoiled = "a person played too"
			c.run = nil
			return
		}
	}
	if x, y := in.Motion(); in.Focused() && (x != 0 || y != 0) {
		c.catchUp(in.Tick() - 1)
		c.wrote(agent.PlayStep{Turn: &[2]float32{x, y}, Ticks: 1})
		c.runTick = in.Tick()
	}
}

// Playing reports whether a session owns the game controls. Call between
// frames on the App goroutine only.
func (p *Plugin) Playing() bool { return p.play.owner != 0 }

func (p *Plugin) playable() (*agent.Playable, error) {
	g, ok := p.app.Resource[*agent.Playable]()
	if !ok || g == nil || g.Controls == nil || g.See == nil {
		return nil, errorf(core.CodeNotFound, "this host runs no game that agents can play: the game sets an agent.Playable resource")
	}
	return g, nil
}

// holdClock keeps the clock stopped for the agent when something else starts
// it, such as a loading screen that ends. It starts again on release.
func (p *Plugin) holdClock() {
	if clk := p.app.Clock(); p.play.owner != 0 && !clk.Paused() {
		p.play.paused = false
		clk.SetPaused(true)
	}
}

// meet lets the events that a new session is told begin now.
func (s *session) meet(g *agent.Playable) {
	if !s.playMet {
		s.playMet, s.playSeen = true, g.Events.Total()
	}
}

// takeGame gives s the controls.
func (p *Plugin) takeGame(s *session) (*agent.Playable, error) {
	g, err := p.playable()
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	closed := s.closed
	p.mu.Unlock()
	s.meet(g)
	c := &p.play
	switch {
	case closed:
		return nil, errorf(core.CodeDenied, "the session is closed")
	case c.owner == s.id:
		return g, nil
	case c.owner != 0:
		return nil, &apiError{code: core.CodeBusy, retry: time.Second, msg: fmt.Sprintf("session %d is playing", c.owner)}
	case p.stepping():
		return nil, &apiError{code: core.CodeBusy, retry: 100 * time.Millisecond, msg: "a sim.* call is stepping the clock"}
	}
	clk, in := p.app.Clock(), p.app.Input()
	c.agentID = s.agentID
	c.owner, c.paused, c.accepted = s.id, clk.Paused(), in.Accepted()
	clk.SetPaused(true)
	in.SetAccepted(core.Sources(core.SourceAgent))
	// The window may be behind another one. The game shall not mind.
	in.Push(core.InputEvent{Kind: core.InputFocus, Source: core.SourceAgent, X: 1})
	c.catchUp(clk.Tick())
	c.last = agent.PlayStep{}
	return g, nil
}

// releaseGame gives the controls back if session id has them. During a try it
// waits until the game is back where it was.
func (p *Plugin) releaseGame(id uint32) {
	c := &p.play
	if id == 0 || c.owner != id {
		return
	}
	if c.trying {
		c.leaving = true
		return
	}
	c.catchUp(p.app.Clock().Tick())
	c.owner, c.last = 0, agent.PlayStep{}
	c.hands.Drop()
	p.app.Input().SetAccepted(c.accepted) // releases what was held
	p.app.Clock().SetPaused(c.paused)
	if g, _ := p.app.Resource[*agent.Playable](); g != nil && g.Activity != nil {
		g.Activity(agent.PlayActivity{Method: agent.MethodPlayRelease, Session: id, Agent: c.agentID})
	}
}

// retirePlayer gives the game and its input back at the next safe point, for a
// session that ended.
func (p *Plugin) retirePlayer(id uint32) {
	if p.app != nil {
		p.post("release the game", func() {
			p.releaseGame(id)
			p.unmaskHardware(func(h inputHold) bool { return h.session == id })
		})
	}
}

// playCall plays the steps of play.do, or of one plan of play.try.
type playCall struct {
	p       *Plugin
	s       *session
	steps   []agent.PlayStep
	stop    []string
	see     []string
	res     *agent.PlayResult
	tests   []*plays.Test // by step
	allow   *int          // ticks left for this call and its fellows
	began   uint64        // events before the call
	step    int
	left    int // ticks of the step
	first   bool
	asked   bool   // a tick was asked for and not yet counted
	due     uint64 // the tick asked for
	now     uint64 // the last tick seen
	observe func(agent.PlayActivity)
	picture bool
	film    int
}

// newPlayCall checks all that can be checked without the game.
func (p *Plugin) newPlayCall(s *session, steps []agent.PlayStep, stop, see []string) (*playCall, error) {
	if len(steps) == 0 || len(steps) > maxPlaySteps {
		return nil, errorf(core.CodeInvalid, "give 1 to %d steps", maxPlaySteps)
	}
	call := &playCall{p: p, s: s, steps: steps, stop: stop, see: see, res: &agent.PlayResult{}, step: -1}
	var problems []string
	for i := range steps {
		t, err := plays.Compile(steps[i].Until)
		if err != nil {
			problems = append(problems, fmt.Sprintf("step %d: until: %v", i, err))
		}
		call.tests = append(call.tests, t)
	}
	if problems != nil {
		return nil, &apiError{code: core.CodeInvalid, msg: "steps rejected", details: problems}
	}
	return call, nil
}

// budget charges the session for calls that check has passed, and gives them
// the ticks that they may run together. Steps that wait for something mostly
// end long before their ticks do, so more may be asked for than is run.
func (p *Plugin) budget(s *session, calls ...*playCall) error {
	most, ticks := p.limits.MaxStepTicks, 0
	allow := &most
	for _, c := range calls {
		for i, st := range c.steps {
			if st.Ticks > most {
				return errorf(core.CodeQuota, "step %d has %d ticks; the limit is %d", i, st.Ticks, most)
			}
			ticks = min(ticks+st.Ticks, most)
		}
		c.allow = allow
	}
	return s.ticks.take(int64(ticks), p.now(), "simulation ticks")
}

func (p *Plugin) playDo(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.PlayDoParams](params)
	if err != nil {
		return nil, err
	}
	if err := errors.Join(p.pictureAccess(c.sess, prm.Picture || prm.Film != 0, prm.Width), checkSee(prm.See)); err != nil {
		return nil, err
	}
	if prm.Film < 0 {
		return nil, errorf(core.CodeInvalid, "film is the number of ticks between two pictures")
	}
	call, err := p.newPlayCall(c.sess, prm.Steps, prm.Stop, prm.See)
	if err != nil {
		return nil, err
	}
	call.picture, call.film = prm.Picture, prm.Film
	if err := p.do(ctx, func() error {
		if prm.Picture || prm.Film > 0 {
			if err := p.draws(); err != nil {
				return err
			}
		}
		return call.check()
	}); err != nil {
		return nil, err
	}
	if err := p.budget(c.sess, call); err != nil {
		return nil, err
	}
	var f *film
	if prm.Film > 0 {
		f = &film{every: prm.Film, width: prm.Width}
	}
	if err := call.play(ctx, p.cfg.PlayPace, f); err != nil {
		return nil, err
	}
	switch {
	case f != nil:
		p.develop(f, call.res)
	case prm.Picture:
		p.playPicture(ctx, c.sess, prm.Width, call.res)
	}
	return call.res, nil
}

// play runs the call to its end. With pace it goes no faster than the game.
func (c *playCall) play(ctx context.Context, pace bool, f *film) error {
	p := c.p
	if err := p.do(ctx, c.start); err != nil {
		return err
	}
	begin, rate := time.Now(), time.Duration(p.app.Clock().TickRate())
	end, timed := ctx.Deadline()
	for c.res.Ended == "" {
		if pace {
			due := begin.Add(time.Duration(c.res.Ran) * time.Second / rate)
			select {
			case <-time.After(time.Until(due)):
			case <-ctx.Done():
			}
		}
		late := timed && time.Until(end) < playMargin
		if err := p.do(ctx, func() error { return c.advance(late) }); err != nil {
			return err
		}
		if f != nil {
			f.shoot(ctx, c)
		}
	}
	return nil
}

// check takes the game over and compares the steps with its controls. It also
// finds a state too big to answer with, while nothing is played yet.
func (c *playCall) check() error {
	g, err := c.p.takeGame(c.s)
	if err != nil {
		return err
	}
	var problems []string
	unknown := false
	for i := range c.steps {
		st := &c.steps[i]
		if err := plays.Check(g, st); err != nil {
			problems = append(problems, fmt.Sprintf("step %d: %v", i, err))
			unknown = unknown || strings.HasPrefix(err.Error(), "no action")
			continue
		}
		if st.Point != nil {
			if c.p.playView() == [2]int{} {
				problems = append(problems, fmt.Sprintf("step %d: there is no picture to point at", i))
			}
		}
	}
	if problems == nil {
		_, err := seen(g, c.see)
		return err
	}
	msg := "steps rejected"
	if unknown {
		var names []string
		for _, a := range plays.Actions(g.Controls) {
			names = append(names, a.Name)
		}
		msg += "; the actions are " + strings.Join(names, ", ")
	}
	return &apiError{code: core.CodeInvalid, msg: msg, details: problems}
}

// playView is the size of the game's picture, or zero.
func (p *Plugin) playView() [2]int {
	if packets, _ := p.app.Resource[*gfx.Packets](); packets != nil {
		if front, ok := packets.Front(); ok && len(front.Views) > 0 {
			return [2]int{int(front.Views[0].Width), int(front.Views[0].Height)}
		}
	}
	return [2]int{}
}

func (c *playCall) start() error {
	g, err := c.p.takeGame(c.s)
	if err != nil {
		return err
	}
	pc := &c.p.play
	c.began = g.Events.Total()
	c.due = c.p.app.Clock().Tick()
	pc.catchUp(c.due)
	pc.call = c
	c.observe = g.Activity
	return nil
}

func (c *playCall) notifyStep(ended string) {
	if c.observe != nil {
		a := agent.PlayActivity{Method: agent.MethodPlayDo, Session: c.s.id, Agent: c.s.agentID,
			Step: &c.steps[c.step], Index: c.step + 1, Count: len(c.steps),
			Ended: ended, Picture: c.picture, Film: c.film}
		if ended != "" {
			a.Cost = new(agent.PlayCost)
		}
		c.observe(a)
		if a.Cost != nil {
			c.res.Cost.FrameMS = max(c.res.Cost.FrameMS, a.Cost.FrameMS)
			c.res.Cost.HeapBytes = max(c.res.Cost.HeapBytes, a.Cost.HeapBytes)
		}
	}
}

// cut ends the call where it is, and writes down the part of its step that
// was played.
func (c *playCall) cut(why string) {
	pc := &c.p.play
	pc.call = nil
	if c.step < 0 || c.step >= len(c.steps) {
		return
	}
	c.notifyStep(why)
	st := c.steps[c.step]
	n := st.Ticks - c.left
	if c.asked {
		n++
		pc.runTick = c.due
	}
	if n > 0 {
		st.Ticks, st.Until = n, nil
		pc.wrote(st)
	}
}

// advance runs once per frame: it looks at the tick that has run and asks for
// the next one.
func (c *playCall) advance(late bool) error {
	p := c.p
	g, err := p.takeGame(c.s)
	if err != nil {
		return err
	}
	tick := p.app.Clock().Tick()
	c.now = tick
	if tick < c.due {
		if late {
			return c.end(g, agent.PlayTime)
		}
		return nil
	}
	if c.step >= 0 {
		c.res.Ran++
		c.asked = false
		*c.allow--
		c.left--
		p.play.runTick = tick
		events, _ := g.Events.Since(c.began)
		c.began = g.Events.Total()
		if i := slices.IndexFunc(events, func(e agent.PlayEvent) bool { return slices.Contains(c.stop, e.Name) }); i >= 0 {
			c.res.Note = events[i].Name
			return c.end(g, agent.PlayEnded)
		}
		met, err := c.met(g)
		if err != nil {
			return err
		}
		switch {
		case met || c.left == 0 && c.tests[c.step] == nil:
			if c.passed() {
				return c.end(g, agent.PlayDone)
			}
			if err := c.next(g); err != nil {
				return err
			}
		case c.left == 0:
			c.res.Note = c.tests[c.step].Unmet()
			return c.end(g, agent.PlayUnmet)
		}
	} else if err := c.next(g); err != nil {
		return err
	}
	if c.res.Ended != "" {
		return nil
	}
	if late || *c.allow <= 0 {
		return c.end(g, agent.PlayTime)
	}
	if c.first {
		plays.Tune(g, c.steps[c.step].Tune)
	}
	if err := p.press(g, &c.steps[c.step], c.first); err != nil {
		return err
	}
	c.asked = true
	c.first = false
	c.due = tick + 1
	p.app.Clock().RequestTicks(1)
	return nil
}

// press sets the controls for the next tick.
func (p *Plugin) press(g *agent.Playable, st *agent.PlayStep, first bool) error {
	c := &p.play
	if first && st.Point != nil {
		// A test plays the run in a picture of one size.
		if v := p.playView(); c.view == [2]int{} {
			c.view = v
		} else if c.view != v {
			c.run, c.spoiled = nil, "the window changed its size"
			c.view = v
		}
	}
	if err := c.hands.Press(p.app.Input(), g.Controls, core.SourceAgent, c.view, st, first); err != nil {
		return errorf(core.CodeInvalid, "%v: play.look shows which actions are off", err)
	}
	c.last = agent.PlayStep{Hold: st.Hold, Move: st.Move, Look: st.Look, Turn: st.Turn, Away: st.Away}
	return nil
}

// passed writes down the finished step and reports whether it was the last.
func (c *playCall) passed() bool {
	c.notifyStep(agent.PlayDone)
	c.p.play.wrote(c.steps[c.step])
	c.res.Steps++
	c.step++
	return c.step == len(c.steps)
}

// next begins the step, passing over those whose test holds already.
func (c *playCall) next(g *agent.Playable) error {
	c.step = max(c.step, 0)
	for {
		st := &c.steps[c.step]
		c.left, c.first = st.Ticks, true
		c.notifyStep("")
		if !plays.Skips(st) {
			return nil
		}
		met, err := c.met(g)
		if err != nil || !met {
			return err
		}
		if c.passed() {
			return c.end(g, agent.PlayDone)
		}
	}
}

func (c *playCall) met(g *agent.Playable) (bool, error) {
	t := c.tests[c.step]
	if t == nil {
		return false, nil
	}
	met, err := t.Met(g)
	if err != nil {
		return false, errorf(core.CodeInternal, "%v", err)
	}
	return met, nil
}

func (c *playCall) end(g *agent.Playable, why string) error {
	c.cut(why)
	c.res.Ended = why
	return c.p.playState(c.s, g, c.see, c.res)
}

func checkSee(see []string) error {
	if len(see) > maxPlaySee {
		return errorf(core.CodeInvalid, "see takes at most %d places", maxPlaySee)
	}
	for _, at := range see {
		if !strings.HasPrefix(at, "/") {
			return errorf(core.CodeInvalid, "see %q: want a JSON pointer such as /player/x", at)
		}
	}
	return nil
}

// seen is the state, or only the parts of it that see names.
func seen(g *agent.Playable, see []string) (json.RawMessage, error) {
	raw, err := plays.See(g)
	if err != nil {
		return nil, errorf(core.CodeInternal, "%v", err)
	}
	if len(see) > 0 {
		var state any
		if err := json.Unmarshal(raw, &state); err != nil {
			return nil, errorf(core.CodeInternal, "the game's state: %v", err)
		}
		parts := map[string]any{}
		for _, at := range see {
			if v, ok := plays.Find(state, at); ok {
				parts[at] = v
			}
		}
		if raw, err = json.Marshal(parts); err != nil {
			return nil, errorf(core.CodeInternal, "the game's state: %v", err)
		}
	}
	if len(raw) > maxPlayState {
		return nil, errorf(core.CodeQuota, "the game's state has %d bytes; the most is %d. Ask for parts of it with see", len(raw), maxPlayState)
	}
	return raw, nil
}

// playState fills in what every play method answers.
func (p *Plugin) playState(s *session, g *agent.Playable, see []string, res *agent.PlayResult) (err error) {
	res.Tick = p.app.Clock().Tick()
	if p.play.owner == s.id {
		res.Held = p.play.hands.Held()
	}
	res.Events, res.Missed = g.Events.Since(s.playSeen)
	s.playSeen = g.Events.Total()
	res.State, err = seen(g, see)
	return err
}

func (p *Plugin) playLook(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.PlayLookParams](params)
	if err != nil {
		return nil, err
	}
	if err := errors.Join(p.pictureAccess(c.sess, prm.Picture, prm.Width), checkSee(prm.See)); err != nil {
		return nil, err
	}
	res := &agent.PlayResult{}
	err = p.do(ctx, func() error {
		g, err := p.playable()
		if err != nil {
			return err
		}
		if prm.Picture {
			if err := p.draws(); err != nil {
				return err
			}
		}
		c.sess.meet(g)
		res.About, res.Actions, res.TickRate = g.About, plays.Actions(g.Controls), p.app.Clock().TickRate()
		for _, k := range g.Knobs {
			res.Knobs = append(res.Knobs, agent.PlayKnobValue{Name: k.Name, About: k.About, Value: k.Get(), Min: k.Min, Max: k.Max})
		}
		if err := p.playState(c.sess, g, prm.See, res); err != nil {
			return err
		}
		if g.Activity != nil {
			g.Activity(agent.PlayActivity{Method: agent.MethodPlayLook, Session: c.sess.id, Agent: c.sess.agentID, Picture: prm.Picture})
		}
		return nil
	})
	if err == nil && prm.Picture {
		p.playPicture(ctx, c.sess, prm.Width, res)
	}
	return res, err
}

func (p *Plugin) playMark(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	if _, err := decode[struct{}](params); err != nil {
		return nil, err
	}
	res := &agent.PlayResult{}
	return res, p.do(ctx, func() error {
		g, err := p.takeGame(c.sess)
		if err != nil {
			return err
		}
		if g.Mark == nil {
			return errorf(core.CodeNotFound, "this game keeps no marks")
		}
		m, err := p.markGame(g)
		if err != nil {
			return err
		}
		pc := &p.play
		m.id = "m" + strconv.FormatUint(pc.nextMark+1, 10)
		if g.SaveMark != nil {
			if err := g.SaveMark(m.id); err != nil {
				return errorf(core.CodeConflict, "cannot persist checkpoint: %v", err)
			}
		}
		pc.nextMark++
		res.Mark = m.id
		pc.marks = append(pc.marks, m)
		if len(pc.marks) > maxPlayMarks {
			res.Dropped = pc.marks[0].id
			pc.marks = slices.Delete(pc.marks, 0, 1)
		}
		if g.Activity != nil {
			g.Activity(agent.PlayActivity{Method: agent.MethodPlayMark, Session: c.sess.id, Agent: c.sess.agentID, Mark: m.id})
		}
		return p.playState(c.sess, g, nil, res)
	})
}

func (p *Plugin) playBack(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.PlayBackParams](params)
	if err != nil {
		return nil, err
	}
	res := &agent.PlayResult{Mark: prm.Mark}
	var m playMark
	if err := p.do(ctx, func() error {
		if _, err := p.takeGame(c.sess); err != nil {
			return err
		}
		i := slices.IndexFunc(p.play.marks, func(m playMark) bool { return m.id == prm.Mark })
		if i < 0 {
			return errorf(core.CodeNotFound, "no mark %q; the last %d are kept", prm.Mark, maxPlayMarks)
		}
		m = p.play.marks[i]
		return nil
	}); err != nil {
		return nil, err
	}
	if err := p.rewind(ctx, m, agent.PlayActivity{Method: agent.MethodPlayBack, Session: c.sess.id, Agent: c.sess.agentID, Mark: m.id}); err != nil {
		return nil, err
	}
	return res, p.do(ctx, func() error {
		g, err := p.takeGame(c.sess)
		if err != nil {
			return err
		}
		return p.playState(c.sess, g, nil, res)
	})
}

// rewind returns the game to m and plays one tick with nothing held, which
// brings the picture back too: what is drawn follows from the state only as
// the game runs. The controls go back first, so that the game sees in that
// tick how what was held at the mark is let go, as it will in the saved run.
func (p *Plugin) rewind(ctx context.Context, m playMark, activity agent.PlayActivity) error {
	var due uint64
	if err := p.do(ctx, func() error {
		g, err := p.playable()
		if err != nil {
			return err
		}
		if err := m.restore(); err != nil {
			return errorf(core.CodeInternal, "the game did not come back: %v", err)
		}
		plays.Tune(g, m.knobs)
		pc := &p.play
		pc.call = nil
		if pc.owner == 0 { // the player left meanwhile; the game runs by itself
			pc.run, pc.spoiled = nil, "the game went back without a player"
			return nil
		}
		in := p.app.Input()
		in.Rewind(m.input)
		g.Controls.SetHeld(m.held)
		pc.hands = m.hands
		if err := p.press(g, &agent.PlayStep{}, false); err != nil {
			return err
		}
		// A person may have held something when the mark was made.
		in.Push(core.InputEvent{Kind: core.InputReset, Source: core.SourceAgent})
		in.Push(core.InputEvent{Kind: core.InputFocus, Source: core.SourceAgent, X: 1})
		due = p.app.Clock().Tick() + 1
		pc.run, pc.runTick = m.run, due
		pc.wrote(agent.PlayStep{Ticks: 1})
		if activity.Method != "" && g.Activity != nil {
			g.Activity(activity)
		}
		p.app.Clock().RequestTicks(1)
		return nil
	}); err != nil {
		return err
	}
	for there := false; !there; {
		if err := p.do(ctx, func() error { there = p.app.Clock().Tick() >= due; return nil }); err != nil {
			return err
		}
	}
	return nil
}

func (p *Plugin) playTry(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.PlayTryParams](params)
	if err != nil {
		return nil, err
	}
	if err := checkSee(prm.See); err != nil {
		return nil, err
	}
	if len(prm.Plans) == 0 || len(prm.Plans) > maxPlayPlans {
		return nil, errorf(core.CodeInvalid, "give 1 to %d plans", maxPlayPlans)
	}
	var calls []*playCall
	for i, plan := range prm.Plans {
		call, err := p.newPlayCall(c.sess, plan.Steps, plan.Stop, prm.See)
		if err == nil {
			err = p.do(ctx, call.check)
		}
		if err != nil {
			if e, ok := errors.AsType[*apiError](err); ok {
				e.msg = fmt.Sprintf("plan %d: %s", i, e.msg)
			}
			return nil, err
		}
		calls = append(calls, call)
	}
	if err := p.budget(c.sess, calls...); err != nil {
		return nil, err
	}
	here := playMark{}
	defer p.post("end the try", func() {
		pc := &p.play
		if pc.owner != c.sess.id {
			return // this try never began, and another session may be in one
		}
		leaving := pc.leaving
		pc.trying, pc.leaving = false, false
		if leaving {
			p.releaseGame(c.sess.id)
		}
	})
	if err := p.do(ctx, func() error {
		g, err := p.takeGame(c.sess)
		if err != nil {
			return err
		}
		if g.Mark == nil {
			return errorf(core.CodeNotFound, "this game keeps no marks, so it cannot come back from a try")
		}
		if here, err = p.markGame(g); err != nil {
			return err
		}
		p.play.trying = true
		return nil
	}); err != nil {
		return nil, err
	}
	res := &agent.PlayTryResult{Tried: []agent.PlayTried{}}
	for i, call := range calls {
		// Every plan starts as play.do will after this call.
		if err = p.rewind(ctx, here, agent.PlayActivity{Method: agent.MethodPlayTry, Session: c.sess.id, Agent: c.sess.agentID, Index: i + 1, Count: len(calls)}); err != nil {
			break
		}
		if err = p.do(ctx, func() error { return p.forget(c.sess) }); err != nil {
			break
		}
		if err = call.play(ctx, false, nil); err != nil {
			break
		}
		r := call.res
		if r.Ended == agent.PlayTime {
			break
		}
		res.Tried = append(res.Tried, agent.PlayTried{Ended: r.Ended, Steps: r.Steps, Ran: r.Ran, Note: r.Note, Events: r.Events, State: r.State})
	}
	// Come back even if the caller is gone: nothing of ctx may stop this, not
	// its deadline, its session or what the session may change.
	home, cancel := context.WithTimeout(context.Background(), 2*playMargin)
	defer cancel()
	err = errors.Join(err, p.rewind(home, here, agent.PlayActivity{Method: agent.MethodPlayTry, Session: c.sess.id, Agent: c.sess.agentID, Count: len(res.Tried)}), p.do(home, func() error {
		res.Tick = p.app.Clock().Tick()
		return p.forget(c.sess)
	}))
	if err != nil {
		return nil, err
	}
	if len(res.Tried) == 0 {
		return nil, errorf(core.CodeBusy, "the first plan took too long to play")
	}
	return res, nil
}

// forget counts the events so far as told: those of a try did not happen.
func (p *Plugin) forget(s *session) error {
	g, err := p.playable()
	if err == nil {
		s.playSeen = g.Events.Total()
	}
	return err
}

func (p *Plugin) playSave(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.PlaySaveParams](params)
	if err != nil {
		return nil, err
	}
	switch {
	case p.cfg.PlaysDir == "":
		return nil, errorf(core.CodeNotFound, "this host has no folder for recordings")
	case len(prm.Name) == 0 || len(prm.Name) > 64 || strings.ContainsFunc(prm.Name, func(r rune) bool { return !(r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z') }):
		return nil, errorf(core.CodeInvalid, "name: 1 to 64 of a to z, 0 to 9 and -")
	case len(prm.Expect) == 0 || len(prm.Expect) > maxPlaySee:
		return nil, errorf(core.CodeInvalid, "expect: give 1 to %d tests, such as {\"at\": \"/won\", \"op\": \"eq\", \"value\": true}", maxPlaySee)
	}
	rec := plays.Recording{Expect: prm.Expect}
	res := &agent.PlaySaveResult{Path: filepath.Join(p.cfg.PlaysDir, prm.Name+".json")}
	if err := p.do(ctx, func() error {
		g, err := p.takeGame(c.sess)
		if err != nil {
			return err
		}
		var problems []string
		for i := range prm.Expect {
			t, err := plays.Compile(&prm.Expect[i])
			if err == nil {
				var met bool
				if met, err = t.Met(g); err == nil && !met {
					err = errors.New(t.Unmet())
				}
			}
			if err != nil {
				problems = append(problems, fmt.Sprintf("expect %d: %v", i, err))
			}
		}
		if problems != nil {
			return &apiError{code: core.CodeInvalid, msg: "the game is not as expected", details: problems}
		}
		pc := &p.play
		pc.catchUp(p.app.Clock().Tick())
		if pc.spoiled != "" {
			return errorf(core.CodeConflict, "%s, so the run cannot be played again: start the game anew", pc.spoiled)
		}
		rec.Steps, rec.View = slices.Clone(pc.run), pc.view
		return nil
	}); err != nil {
		return nil, err
	}
	res.Steps = len(rec.Steps)
	data, err := rec.Encode()
	if err != nil {
		return nil, errorf(core.CodeInternal, "%v", err)
	}
	return res, writePlay(res.Path, data, prm.Replace)
}

func writePlay(path string, data []byte, replace bool) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return errorf(core.CodeInternal, "%v", err)
	}
	mode := os.O_EXCL
	if replace {
		mode = os.O_TRUNC
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|mode, 0o644)
	if errors.Is(err, os.ErrExist) {
		return errorf(core.CodeConflict, "there is a recording %s; give another name, or replace: true", filepath.Base(path))
	}
	if err != nil {
		return errorf(core.CodeInternal, "%v", err)
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		return errorf(core.CodeInternal, "%v", err)
	}
	return nil
}

func (p *Plugin) playRelease(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	if _, err := decode[struct{}](params); err != nil {
		return nil, err
	}
	res := &agent.PlayResult{}
	return res, p.do(ctx, func() error {
		g, err := p.playable()
		if err != nil {
			return err
		}
		p.releaseGame(c.sess.id)
		return p.playState(c.sess, g, nil, res)
	})
}

// pictureAccess checks that s may see pictures of this width.
func (p *Plugin) pictureAccess(s *session, on bool, width int) error {
	switch {
	case !on:
		return nil
	case !agent.Holds(s.scopes, agent.ScopeCapture):
		return errorf(core.CodeDenied, "a picture needs the capture scope")
	case width < 0 || width > p.limits.MaxCaptureWidth:
		return errorf(core.CodeQuota, "a picture is at most %d pixels wide", p.limits.MaxCaptureWidth)
	}
	return nil
}

// draws returns an error if the host cannot draw the game.
func (p *Plugin) draws() error {
	if g, _ := p.app.Resource[*agent.Playable](); g != nil && g.View != nil {
		return nil
	}
	r, _ := p.app.Resource[gfx.Renderer]()
	if packets, _ := p.app.Resource[*gfx.Packets](); r == nil || packets == nil {
		return errorf(core.CodeInvalid, "this host draws no pictures; the state says what is there")
	}
	return nil
}

// Bound the allocation and charge the session before calling into the host.
// A pending picture may be retried without ever repeating the input.
func (p *Plugin) capturePlayView(s *session, v agent.PlayView, width int) (*image.RGBA, error) {
	src := v.Size()
	if src.X <= 0 || src.Y <= 0 || src.X > 16384 || src.Y > 16384 {
		return nil, errorf(core.CodeInvalid, "the game's picture has no usable size")
	}
	w := min(src.X, width, p.limits.MaxCaptureWidth)
	h := max(1, src.Y*w/src.X)
	if h > p.limits.MaxCaptureHeight {
		h = p.limits.MaxCaptureHeight
		w = max(1, src.X*h/src.Y)
	}
	if err := s.pixels.take(min(int64(w*h), p.limits.CapturePixels.Burst), p.now(), "capture pixels"); err != nil {
		return nil, err
	}
	img, err := v.Capture(image.Pt(w, h))
	if err != nil {
		return nil, err
	}
	if img == nil {
		return nil, &apiError{code: core.CodeBusy, retry: 50 * time.Millisecond, msg: "waiting for the game view to be ready"}
	}
	if img.Rect != image.Rect(0, 0, w, h) {
		return nil, errorf(core.CodeInvalid, "the host returned an unexpected game picture size")
	}
	return img, nil
}

// playImage draws the last frame of the game again, at its own size since
// games lay out their picture for it, and makes that smaller.
func (p *Plugin) playImage(ctx context.Context, s *session, width int) (*image.RGBA, error) {
	var img, over *image.RGBA
	err := p.do(ctx, func() error {
		g, err := p.playable()
		if err != nil {
			return err
		}
		if g.View != nil {
			img, err = p.capturePlayView(s, g.View, width)
			return err
		}
		if err := p.draws(); err != nil {
			return err
		}
		r, _ := p.app.Resource[gfx.Renderer]()
		packets, _ := p.app.Resource[*gfx.Packets]()
		front, ok := packets.Front()
		if !ok || len(front.Views) == 0 {
			return &apiError{code: core.CodeBusy, retry: 50 * time.Millisecond, msg: "the game has drawn nothing yet"}
		}
		pk := *front
		view := pk.Views[0]
		w, h := int(view.Width), int(view.Height)
		if w <= 0 || h <= 0 || w > 8192 || h > 8192 {
			return errorf(core.CodeInvalid, "the game's picture has no size")
		}
		if err := s.pixels.take(min(int64(w*h), p.limits.CapturePixels.Burst), p.now(), "capture pixels"); err != nil {
			return err
		}
		view.Target = gfx.TargetOffscreen
		pk.Views = []gfx.View{view}
		img = image.NewRGBA(image.Rect(0, 0, w, h))
		if _, err := p.renderSettled(r, &pk, img.Pix); err != nil {
			return err
		}
		if g.Overlay != nil {
			if o := g.Overlay(); o != nil && !o.Rect.Empty() {
				over = &image.RGBA{Pix: slices.Clone(o.Pix), Stride: o.Stride, Rect: o.Rect}
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if over != nil {
		if over.Rect.Size() == img.Rect.Size() {
			draw.Draw(img, img.Rect, over, over.Rect.Min, draw.Over)
		} else {
			xdraw.ApproxBiLinear.Scale(img, img.Rect, over, over.Rect, draw.Over, nil)
		}
	}
	if size := img.Rect.Size(); size.X > width {
		small := image.NewRGBA(image.Rect(0, 0, width, max(1, size.Y*width/size.X)))
		xdraw.ApproxBiLinear.Scale(small, small.Rect, img, img.Rect, draw.Src, nil)
		img = small
	}
	return img, nil
}

// playShot is playImage that waits for the quota, which refills fast. It gives
// up while there is time to answer.
func (p *Plugin) playShot(ctx context.Context, s *session, width int) (*image.RGBA, error) {
	last := time.Now().Add(pictureWait)
	if end, ok := ctx.Deadline(); ok && end.Add(-playMargin/2).Before(last) {
		last = end.Add(-playMargin / 2)
	}
	for {
		img, err := p.playImage(ctx, s, width)
		e, ok := errors.AsType[*apiError](err)
		if !ok || e.retry <= 0 || time.Until(last) < e.retry {
			return img, err
		}
		select {
		case <-time.After(e.retry):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// playPicture adds the picture to res, or the reason why it is missing. An
// error in its place would lose what res tells, and an agent that then calls
// again would play its steps twice.
func (p *Plugin) playPicture(ctx context.Context, s *session, width int, res *agent.PlayResult) {
	if width == 0 {
		width = playWidth
	}
	img, err := p.playShot(ctx, s, width)
	if err == nil {
		err = p.encodePicture(img, res)
	}
	if err != nil {
		res.NoPicture = err.Error()
	}
}

func (p *Plugin) encodePicture(img *image.RGBA, res *agent.PlayResult) error {
	var buf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&buf, img); err != nil {
		return errorf(core.CodeInternal, "PNG encoding failed: %v", err)
	}
	rest, err := json.Marshal(res)
	if err != nil {
		return errorf(core.CodeInternal, "%v", err)
	}
	const more = 1 << 10 // the epochs and the fields of the picture
	if size := base64.StdEncoding.EncodedLen(buf.Len()) + len(rest) + more; size > p.limits.MaxResponseBytes {
		return errorf(core.CodeQuota, "the answer would be %d bytes with it; the cap is %d: ask for less width", size, p.limits.MaxResponseBytes)
	}
	res.PNG, res.Width, res.Height = buf.Bytes(), img.Rect.Dx(), img.Rect.Dy()
	return nil
}

const (
	filmColumns  = 3
	filmPictures = 12 // at most
	filmGap      = 4  // pixels
)

// film collects the pictures of a play.do.
type film struct {
	every, width int
	shot         int // ticks of the call at the last picture
	pictures     []*image.RGBA
	ticks        []uint64
	err          error // why it broke off
}

// shoot takes a picture if one is due, and one at the end.
func (f *film) shoot(ctx context.Context, c *playCall) {
	ran := c.res.Ran
	if f.err != nil || ran == f.shot || ran%f.every != 0 && c.res.Ended == "" {
		return
	}
	f.shot = ran
	if len(f.pictures) == filmPictures {
		n := 0
		for i := 1; i < len(f.pictures); i += 2 {
			f.pictures[n], f.ticks[n] = f.pictures[i], f.ticks[i]
			n++
		}
		f.pictures, f.ticks = f.pictures[:n], f.ticks[:n]
		if f.every *= 2; ran%f.every != 0 && c.res.Ended == "" {
			return
		}
	}
	width := f.width
	if width == 0 {
		width = 960
	}
	width = max(1, (width-(filmColumns-1)*filmGap)/filmColumns)
	img, err := c.p.playShot(ctx, c.s, width)
	if err != nil {
		f.err = err
		return
	}
	f.pictures, f.ticks = append(f.pictures, img), append(f.ticks, c.now)
}

// develop puts the pictures into one.
func (p *Plugin) develop(f *film, res *agent.PlayResult) {
	if f.err != nil {
		res.NoPicture = f.err.Error()
	}
	if len(f.pictures) == 0 {
		return
	}
	cell := f.pictures[0].Rect.Size().Add(image.Pt(filmGap, filmGap))
	n := len(f.pictures)
	sheet := image.NewRGBA(image.Rect(0, 0, min(n, filmColumns)*cell.X-filmGap, (n+filmColumns-1)/filmColumns*cell.Y-filmGap))
	draw.Draw(sheet, sheet.Rect, image.White, image.Point{}, draw.Src)
	for i, img := range f.pictures {
		at := image.Pt(i%filmColumns*cell.X, i/filmColumns*cell.Y)
		draw.Draw(sheet, img.Rect.Sub(img.Rect.Min).Add(at), img, img.Rect.Min, draw.Src)
	}
	res.Film = f.ticks
	if err := p.encodePicture(sheet, res); err != nil {
		res.Film, res.NoPicture = nil, err.Error()
	}
}
