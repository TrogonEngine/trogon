package playtest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
)

// maxReplayTicks bounds what a finding from a file may ask for.
const maxReplayTicks = 1 << 24

func (x *Explorer) check(f *Finding) error {
	if !slices.Contains(kinds(), f.Kind) || f.Steps < 0 || f.Steps > maxReplayTicks {
		return errors.New("invalid finding")
	}
	left := maxReplayTicks
	for _, h := range f.Inputs {
		if !slices.Contains(x.Inputs, h.Input) {
			return fmt.Errorf("unknown input %q", h.Input)
		}
		if h.Ticks < 1 || h.Ticks > left {
			return errors.New("invalid ticks")
		}
		left -= h.Ticks
	}
	if f.Kind == Unreached && (f.Steps == 0 || len(f.Seeds) == 0 || !slices.ContainsFunc(x.Areas, func(a Area) bool { return a.Name == f.Name })) {
		return fmt.Errorf("no area %q, or no steps or seeds", f.Name)
	}
	return nil
}

// Reproduce plays a finding again, from Reset, and reports whether the game
// still has the problem. For NoWayOut it then searches the place for a way
// out, and for Unreached it explores as before.
func (x Explorer) Reproduce(ctx context.Context, f Finding) (bool, error) {
	x, err := x.setup()
	if err != nil {
		return false, err
	}
	if err := x.check(&f); err != nil {
		return false, err
	}
	r, err := x.replay(ctx, f, true)
	return r.again, errors.Join(err, r.crash)
}

// Suite runs findings kept as JSON files. A case fails while the game still
// has the problem, so keep the file once it is solved.
func (x Explorer) Suite() Suite[Finding] {
	return Suite[Finding]{
		Parse: func(r io.Reader) (Finding, error) {
			var f Finding
			d := json.NewDecoder(r)
			d.DisallowUnknownFields()
			if err := d.Decode(&f); err != nil {
				return f, err
			}
			if d.Decode(new(json.RawMessage)) != io.EOF {
				return f, errors.New("expected one finding")
			}
			return f, x.check(&f)
		},
		Simulate: func(ctx context.Context, f Finding, c *Case) error {
			x, err := x.setup()
			if err != nil {
				return err
			}
			r, err := x.replay(ctx, f, true)
			c.Step, c.Tick, c.Action, c.Hash = r.step, uint64(r.ticks), r.action, r.hash
			if len(f.Seeds) > 0 {
				c.Seed = f.Seeds[0]
			}
			if err = errors.Join(err, r.crash); err != nil || !r.again {
				return err
			}
			return fmt.Errorf("%s %s at %v", f.Kind, f.Name, f.Place)
		},
	}
}

type replayed struct {
	again  bool
	hash   string // empty after a crash
	step   int    // one-based, in Inputs
	ticks  int
	action string
	crash  error // the game crashed where the finding does not say so
}

// replay plays a finding again. Unless search is set it takes a place for
// one without a way out when the inputs still lead there.
func (x *Explorer) replay(ctx context.Context, f Finding, search bool) (r replayed, err error) {
	if err := ctx.Err(); err != nil {
		return r, err
	}
	if f.Kind == Unreached {
		again := *x
		again.Seeds, again.Steps = f.Seeds, f.Steps
		scouts, err := again.scout(ctx)
		if err != nil {
			return r, err
		}
		i := slices.IndexFunc(x.Areas, func(a Area) bool { return a.Name == f.Name })
		r.again = !slices.ContainsFunc(scouts, func(s *scout) bool { return s.reached[i] })
		return r, nil
	}
	var g Game
	var l look
	err = guard(func() error {
		if g = x.New(); g == nil {
			return errors.New("no game")
		}
		g.Reset()
		l = observe(g)
		return nil
	})
	if err != nil {
		return r, fmt.Errorf("the game cannot start: %w", err)
	}
	fell := false
	for i, h := range f.Inputs {
		r.step, r.action = i+1, h.Input
		for range h.Ticks {
			r.ticks++
			if l, err = advance(g, h.Input); err != nil {
				if r.again = f.Kind == Crash; !r.again {
					r.crash = fmt.Errorf("the replay crashed: %w", err)
				}
				return r, nil
			}
			fell = fell || l.place[1] < x.Bottom
			r.again = r.again || f.Kind == Silent && slices.Contains(l.silent, f.Name)
		}
	}
	if err := guard(func() error { r.hash = hashOf(g); return nil }); err != nil {
		return r, err
	}
	switch f.Kind {
	case Fell:
		r.again = fell
	case Stuck:
		r.again = x.holdsStill(g, l.place)
	case NoWayOut:
		r.again = slices.Contains(f.Cells, l.key)
		if r.again && search {
			r.again, err = x.closed(ctx, f)
		}
	}
	return r, err
}

// holdsStill holds each input in turn and reports whether none of them
// moves the character.
func (x *Explorer) holdsStill(g Game, rest Vec) bool {
	for _, input := range x.Inputs {
		for range x.Hold {
			if l, err := advance(g, input); err != nil || l.place.far(rest) > x.Near/100 {
				return false
			}
		}
	}
	return true
}

// closed explores from the end of the inputs, and reports whether the
// character never stood outside the cells of the finding nor reached an
// exit.
func (x *Explorer) closed(ctx context.Context, f Finding) (bool, error) {
	seed := uint64(0)
	if len(f.Seeds) > 0 {
		seed = f.Seeds[0]
	}
	s := newScout(x, seed, x.Trap)
	s.free = true
	for _, h := range f.Inputs {
		s.origin = &trail{prev: s.origin, input: slices.Index(x.Inputs, h.Input), ticks: h.Ticks, sum: s.origin.total() + h.Ticks}
	}
	if err := guard(func() error { return s.explore(ctx) }); err != nil {
		return false, err
	}
	for _, c := range s.cells {
		if c.exit || c.ground && !slices.Contains(f.Cells, c.key) {
			return false, nil
		}
	}
	return true, nil
}
