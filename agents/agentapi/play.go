//go:build agentapi

package agentapi

// The play methods: an agent plays the project's own game through its
// controls. The first play.do takes the game over: its clock stops and the
// person's keys are masked, so that the game waits while the agent thinks.
// play.release, or the end of the session, undoes both.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	xdraw "golang.org/x/image/draw"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/agent"
	"github.com/trogonengine/trogon/core/contracts/gfx"
)

const (
	maxPlaySteps = 256
	maxPlayMarks = 16
	maxPlayState = 256 << 10
	playWidth    = 640
	// playMargin is the time kept at the end of a call to answer in.
	playMargin = 2 * time.Second
)

// playControl is the state of the game being played. It is used on the App
// goroutine only.
type playControl struct {
	owner    uint32 // the session that plays, 0 for none
	paused   bool   // the clock before
	accepted core.SourceMask
	held     []heldAction
	marks    []playMark
	nextMark uint64
}

type heldAction struct {
	name   string
	button core.InputButton
}

type playMark struct {
	id      string
	restore func() error
}

func (p *Plugin) playable() (*agent.Playable, error) {
	g, ok := p.app.Resource[*agent.Playable]()
	if !ok || g == nil || g.Controls == nil || g.See == nil {
		return nil, errorf(core.CodeNotFound, "this host runs no game that agents can play: the game sets an agent.Playable resource")
	}
	return g, nil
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
	c := &p.play
	switch {
	case closed:
		return nil, errorf(core.CodeDenied, "the session is closed")
	case c.owner == s.id:
		return g, nil
	case c.owner != 0:
		return nil, &apiError{code: core.CodeBusy, retry: time.Second, msg: fmt.Sprintf("session %d is playing", c.owner)}
	}
	clk, in := p.app.Clock(), p.app.Input()
	c.owner, c.paused, c.accepted = s.id, clk.Paused(), in.Accepted()
	clk.SetPaused(true)
	in.SetAccepted(core.Sources(core.SourceAgent))
	// The window may be behind another one. The game shall not mind.
	in.Push(core.InputEvent{Kind: core.InputFocus, Source: core.SourceAgent, X: 1})
	return g, nil
}

// releaseGame gives the controls back if session id has them.
func (p *Plugin) releaseGame(id uint32) {
	c := &p.play
	if id == 0 || c.owner != id {
		return
	}
	c.owner, c.held = 0, nil
	p.app.Input().SetAccepted(c.accepted) // releases what was held
	p.app.Clock().SetPaused(c.paused)
}

// retirePlayer is releaseGame at the next safe point, for a session that ended.
func (p *Plugin) retirePlayer(id uint32) {
	if p.app != nil {
		p.post("release the game", func() { p.releaseGame(id) })
	}
}

// playDevices are where an action's button is looked for, in this order.
func playDevices() []core.InputDevice {
	return []core.InputDevice{core.DeviceKeyboard, core.DeviceGamepad, core.DeviceMouse}
}

// playActions lists the actions of the game, each once.
func playActions(m *core.ActionMap) []agent.PlayAction {
	var out []agent.PlayAction
	for _, b := range m.Bindings("") {
		name := b.ID.Action
		if slices.ContainsFunc(out, func(a agent.PlayAction) bool { return a.Name == name }) {
			continue
		}
		_, on := playButton(m, name)
		out = append(out, agent.PlayAction{Name: name, Off: !on})
	}
	return out
}

func playButton(m *core.ActionMap, action string) (core.InputButton, bool) {
	for _, d := range playDevices() {
		if code, ok := m.FirstBinding("", action, d); ok {
			return core.InputButton{Device: d, Code: code}, true
		}
	}
	return core.InputButton{}, false
}

// playCall is one play.do.
type playCall struct {
	p     *Plugin
	s     *session
	prm   *agent.PlayDoParams
	res   *agent.PlayResult
	tests []*playTest // by step
	began uint64      // events before the call
	step  int
	left  int // ticks of the step
	tap   bool
	due   uint64 // the tick asked for
}

func (p *Plugin) playDo(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.PlayDoParams](params)
	if err != nil {
		return nil, err
	}
	if err := p.pictureAccess(c.sess, prm.Picture, prm.Width); err != nil {
		return nil, err
	}
	if len(prm.Steps) == 0 || len(prm.Steps) > maxPlaySteps {
		return nil, errorf(core.CodeInvalid, "give 1 to %d steps", maxPlaySteps)
	}
	call := &playCall{p: p, s: c.sess, prm: &prm, res: &agent.PlayResult{}, step: -1}
	ticks := 0
	var problems []string
	for i := range prm.Steps {
		st := &prm.Steps[i]
		if st.Ticks == 0 {
			st.Ticks = 1
			if len(st.Tap) > 0 {
				st.Ticks = 2
			}
		}
		if st.Ticks < 0 || st.Ticks > p.limits.MaxStepTicks {
			problems = append(problems, fmt.Sprintf("step %d: ticks must be 1 to %d", i, p.limits.MaxStepTicks))
			continue
		}
		ticks += st.Ticks
		t, err := compilePlayTest(st.Until)
		if err != nil {
			problems = append(problems, fmt.Sprintf("step %d: until: %v", i, err))
		}
		call.tests = append(call.tests, t)
	}
	if problems == nil && ticks > p.limits.MaxStepTicks {
		return nil, errorf(core.CodeQuota, "%d ticks in one call; the limit is %d", ticks, p.limits.MaxStepTicks)
	}
	if problems != nil {
		return nil, &apiError{code: core.CodeInvalid, msg: "steps rejected", details: problems}
	}
	if err := c.sess.ticks.take(int64(ticks), p.now(), "simulation ticks"); err != nil {
		return nil, err
	}
	if err := p.do(ctx, call.start); err != nil {
		return nil, err
	}
	begin, rate := time.Now(), time.Duration(p.app.Clock().TickRate())
	end, timed := ctx.Deadline()
	for call.res.Ended == "" {
		if p.cfg.PlayPace { // a person watches: not faster than the game
			due := begin.Add(time.Duration(call.res.Ran) * time.Second / rate)
			select {
			case <-time.After(time.Until(due)):
			case <-ctx.Done():
			}
		}
		late := timed && time.Until(end) < playMargin
		if err := p.do(ctx, func() error { return call.advance(late) }); err != nil {
			return nil, err
		}
	}
	if prm.Picture {
		err = p.playPicture(ctx, c.sess, prm.Width, call.res)
	}
	return call.res, err
}

// start takes the game over and checks the names of all steps.
func (c *playCall) start() error {
	g, err := c.p.takeGame(c.s)
	if err != nil {
		return err
	}
	actions := playActions(g.Controls)
	var problems []string
	for i, st := range c.prm.Steps {
		for _, name := range slices.Concat(st.Hold, st.Tap) {
			if !slices.ContainsFunc(actions, func(a agent.PlayAction) bool { return a.Name == name }) {
				problems = append(problems, fmt.Sprintf("step %d: no action %q", i, name))
			}
		}
	}
	if problems != nil {
		names := make([]string, len(actions))
		for i, a := range actions {
			names[i] = a.Name
		}
		return &apiError{code: core.CodeInvalid, msg: "steps rejected; the actions are " + strings.Join(names, ", "), details: problems}
	}
	c.began = g.Events.Total()
	c.due = c.p.app.Clock().Tick()
	return nil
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
	if tick < c.due {
		if late {
			return c.end(g, agent.PlayTime)
		}
		return nil
	}
	if c.step >= 0 {
		c.res.Ran++
		c.left--
		events, _ := g.Events.Since(c.began)
		c.began = g.Events.Total()
		if i := slices.IndexFunc(events, func(e agent.PlayEvent) bool { return slices.Contains(c.prm.Stop, e.Name) }); i >= 0 {
			c.res.Note = events[i].Name
			return c.end(g, agent.PlayEnded)
		}
		met, err := c.met(g)
		if err != nil {
			return err
		}
		switch {
		case met || c.left == 0 && c.tests[c.step] == nil:
			c.res.Steps++
			if c.step == len(c.prm.Steps)-1 {
				return c.end(g, agent.PlayDone)
			}
			if err := c.next(g); err != nil {
				return err
			}
		case c.left == 0:
			c.res.Note = c.tests[c.step].unmet()
			return c.end(g, agent.PlayUnmet)
		}
	} else if err := c.next(g); err != nil {
		return err
	}
	if c.res.Ended != "" {
		return nil
	}
	if late {
		return c.end(g, agent.PlayTime)
	}
	st := &c.prm.Steps[c.step]
	want := st.Hold
	if c.tap {
		want = slices.Concat(st.Hold, st.Tap)
	}
	if err := p.press(g, want, st.Tap, c.tap); err != nil {
		return err
	}
	c.tap = false
	c.due = tick + 1
	p.app.Clock().RequestTicks(1)
	return nil
}

// next begins the next step, passing over those whose test holds already.
func (c *playCall) next(g *agent.Playable) error {
	for {
		c.step++
		st := &c.prm.Steps[c.step]
		c.left, c.tap = st.Ticks, len(st.Tap) > 0
		if c.tap || c.tests[c.step] == nil {
			return nil
		}
		met, err := c.met(g)
		if err != nil || !met {
			return err
		}
		c.res.Steps++
		if c.step == len(c.prm.Steps)-1 {
			return c.end(g, agent.PlayDone)
		}
	}
}

func (c *playCall) met(g *agent.Playable) (bool, error) {
	t := c.tests[c.step]
	if t == nil {
		return false, nil
	}
	raw, err := seen(g)
	if err != nil {
		return false, err
	}
	var state any
	if err := json.Unmarshal(raw, &state); err != nil {
		return false, errorf(core.CodeInternal, "the game's state: %v", err)
	}
	return t.holds(state), nil
}

func (c *playCall) end(g *agent.Playable, why string) error {
	c.res.Ended = why
	return c.p.playState(c.s, g, c.res)
}

// press changes what is held to the wanted actions. The tapped ones are
// pressed anew even if they were held.
func (p *Plugin) press(g *agent.Playable, want, tapped []string, tap bool) error {
	c, in := &p.play, p.app.Input()
	send := func(kind core.InputKind, b core.InputButton) error {
		if !in.Push(core.InputEvent{Kind: kind, Source: core.SourceAgent, Device: b.Device, Code: b.Code}) {
			return errorf(core.CodeInternal, "the input queue refused a button")
		}
		return nil
	}
	var next []heldAction
	for _, name := range want {
		b, ok := playButton(g.Controls, name)
		if !ok {
			return errorf(core.CodeInvalid, "action %q does nothing now: play.look shows what does", name)
		}
		if !slices.ContainsFunc(next, func(h heldAction) bool { return h.button == b }) {
			next = append(next, heldAction{name, b})
		}
	}
	again := func(h heldAction) bool { return tap && slices.Contains(tapped, h.name) }
	for _, h := range c.held {
		if again(h) || !slices.ContainsFunc(next, func(n heldAction) bool { return n.button == h.button }) {
			if err := send(core.InputRelease, h.button); err != nil {
				return err
			}
		}
	}
	for _, n := range next {
		if again(n) || !slices.ContainsFunc(c.held, func(h heldAction) bool { return h.button == n.button }) {
			if err := send(core.InputPress, n.button); err != nil {
				return err
			}
		}
	}
	c.held = next
	return nil
}

func seen(g *agent.Playable) (json.RawMessage, error) {
	raw, err := json.Marshal(g.See())
	if err != nil {
		return nil, errorf(core.CodeInternal, "the game's state: %v", err)
	}
	if len(raw) > maxPlayState {
		return nil, errorf(core.CodeQuota, "the game's state has %d bytes; the most is %d", len(raw), maxPlayState)
	}
	return raw, nil
}

// playState fills in what every play method answers.
func (p *Plugin) playState(s *session, g *agent.Playable, res *agent.PlayResult) (err error) {
	res.Tick = p.app.Clock().Tick()
	if p.play.owner == s.id {
		for _, h := range p.play.held {
			res.Held = append(res.Held, h.name)
		}
	}
	res.Events, res.Missed = g.Events.Since(s.playSeen)
	s.playSeen = g.Events.Total()
	res.State, err = seen(g)
	return err
}

func (p *Plugin) playLook(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.PlayLookParams](params)
	if err != nil {
		return nil, err
	}
	if err := p.pictureAccess(c.sess, prm.Picture, prm.Width); err != nil {
		return nil, err
	}
	res := &agent.PlayResult{}
	err = p.do(ctx, func() error {
		g, err := p.playable()
		if err != nil {
			return err
		}
		res.About, res.Actions, res.TickRate = g.About, playActions(g.Controls), p.app.Clock().TickRate()
		return p.playState(c.sess, g, res)
	})
	if err == nil && prm.Picture {
		err = p.playPicture(ctx, c.sess, prm.Width, res)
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
		restore, err := g.Mark()
		if err != nil {
			return errorf(core.CodeConflict, "the game cannot be marked now: %v", err)
		}
		pc := &p.play
		pc.nextMark++
		res.Mark = "m" + strconv.FormatUint(pc.nextMark, 10)
		pc.marks = append(pc.marks, playMark{res.Mark, restore})
		if len(pc.marks) > maxPlayMarks {
			res.Dropped = pc.marks[0].id
			pc.marks = slices.Delete(pc.marks, 0, 1)
		}
		return p.playState(c.sess, g, res)
	})
}

func (p *Plugin) playBack(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.PlayBackParams](params)
	if err != nil {
		return nil, err
	}
	res := &agent.PlayResult{Mark: prm.Mark}
	var due uint64
	err = p.do(ctx, func() error {
		g, err := p.takeGame(c.sess)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(p.play.marks, func(m playMark) bool { return m.id == prm.Mark })
		if i < 0 {
			return errorf(core.CodeNotFound, "no mark %q; the last %d are kept", prm.Mark, maxPlayMarks)
		}
		if err := p.play.marks[i].restore(); err != nil {
			return errorf(core.CodeInternal, "the game did not come back: %v", err)
		}
		// One tick with nothing held brings the picture back too: what is
		// drawn follows from the state only as the game runs.
		due = p.app.Clock().Tick() + 1
		p.app.Clock().RequestTicks(1)
		return p.press(g, nil, nil, false)
	})
	for err == nil && res.State == nil {
		err = p.do(ctx, func() error {
			g, err := p.takeGame(c.sess)
			if err != nil || p.app.Clock().Tick() < due {
				return err
			}
			return p.playState(c.sess, g, res)
		})
	}
	return res, err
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
		return p.playState(c.sess, g, res)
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

// playPicture draws the last frame of the game again, at its own size since
// games lay out their picture for it, and makes that smaller.
func (p *Plugin) playPicture(ctx context.Context, s *session, width int, res *agent.PlayResult) error {
	var img, over *image.RGBA
	err := p.do(ctx, func() error {
		g, err := p.playable()
		if err != nil {
			return err
		}
		r, _ := p.app.Resource[gfx.Renderer]()
		packets, _ := p.app.Resource[*gfx.Packets]()
		if r == nil || packets == nil {
			return errorf(core.CodeInvalid, "this host draws no pictures; the state says what is there")
		}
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
		return err
	}
	if over != nil {
		if over.Rect.Size() == img.Rect.Size() {
			draw.Draw(img, img.Rect, over, over.Rect.Min, draw.Over)
		} else {
			xdraw.ApproxBiLinear.Scale(img, img.Rect, over, over.Rect, draw.Over, nil)
		}
	}
	if width == 0 {
		width = playWidth
	}
	if size := img.Rect.Size(); size.X > width {
		small := image.NewRGBA(image.Rect(0, 0, width, max(1, size.Y*width/size.X)))
		xdraw.ApproxBiLinear.Scale(small, small.Rect, img, img.Rect, draw.Src, nil)
		img = small
	}
	var buf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&buf, img); err != nil {
		return errorf(core.CodeInternal, "PNG encoding failed: %v", err)
	}
	res.PNG, res.Width, res.Height = buf.Bytes(), img.Rect.Dx(), img.Rect.Dy()
	return nil
}

// playTest is a compiled [agent.PlayTest].
type playTest struct {
	at    string
	path  []string
	op    string
	want  any
	num   float64
	found bool // the state had the place at least once
	last  any
}

func compilePlayTest(t *agent.PlayTest) (*playTest, error) {
	if t == nil {
		return nil, nil
	}
	if !strings.HasPrefix(t.At, "/") {
		return nil, fmt.Errorf("at %q: want a JSON pointer such as /player/x", t.At)
	}
	c := &playTest{at: t.At, op: t.Op}
	unescape := strings.NewReplacer("~1", "/", "~0", "~")
	for part := range strings.SplitSeq(t.At[1:], "/") {
		c.path = append(c.path, unescape.Replace(part))
	}
	if err := json.Unmarshal(t.Value, &c.want); err != nil {
		return nil, fmt.Errorf("value: %w", err)
	}
	switch t.Op {
	case "eq", "ne":
	case "lt", "le", "gt", "ge":
		var ok bool
		if c.num, ok = c.want.(float64); !ok {
			return nil, fmt.Errorf("%s compares numbers", t.Op)
		}
	default:
		return nil, fmt.Errorf("unknown op %q: use eq, ne, lt, le, gt or ge", t.Op)
	}
	return c, nil
}

func (t *playTest) holds(state any) bool {
	for _, part := range t.path {
		switch v := state.(type) {
		case map[string]any:
			next, ok := v[part]
			if !ok {
				return false
			}
			state = next
		case []any:
			i, err := strconv.Atoi(part)
			if err != nil || i < 0 || i >= len(v) {
				return false
			}
			state = v[i]
		default:
			return false
		}
	}
	t.found, t.last = true, state
	switch t.op {
	case "eq":
		return reflect.DeepEqual(state, t.want)
	case "ne":
		return !reflect.DeepEqual(state, t.want)
	}
	x, ok := state.(float64)
	switch {
	case !ok:
		return false
	case t.op == "lt":
		return x < t.num
	case t.op == "le":
		return x <= t.num
	case t.op == "gt":
		return x > t.num
	}
	return x >= t.num
}

// unmet says how far the state was from the test.
func (t *playTest) unmet() string {
	if !t.found {
		return "the state never had " + t.at
	}
	last, _ := json.Marshal(t.last)
	if len(last) > 200 {
		last = []byte("...")
	}
	return fmt.Sprintf("%s is %s", t.at, last)
}
