package playtest

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"runtime"
	"strings"
)

// scout explores with one seed.
type scout struct {
	atlas
	x       *Explorer
	rng     *rand.Rand
	game    Game // nil after a crash
	left    int  // ticks still to play
	reached []bool
	found   []*sighted
	weights weights // of the cells, for pick

	shut     []trap // the traps when it last looked for them
	looked   bool
	lookedAt int // the ticks that were left then

	origin *trail // where to start instead of at Reset
	free   bool   // walking back costs no ticks

	// The way to the current state: past, then input held for held ticks.
	past  *trail
	input int
	held  int

	now    look
	at     int32 // the cell of now
	fresh  bool  // the last tick saw a new cell
	still  int   // ticks since the character moved away from rest
	rest   Vec
	ground Vec // where it last stood
	sank   Vec // where it went below that
	sinks  bool
}

// sighted is a finding of one seed, before alike ones are joined.
type sighted struct {
	kind         Kind
	alike        string
	name, detail string
	place        Vec
	hash         string
	trail        *trail
	count        int
}

// look is what a state shows.
type look struct {
	place  Vec
	ground bool
	key    string
	silent []string
}

// guard runs f and turns a panic into an error that names the function it
// came from.
func guard(f func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic in %s: %v", origin(), r)
		}
	}()
	return f()
}

// origin names the function that panicked, from within the deferred call.
func origin() string {
	pcs := make([]uintptr, 64)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(3, pcs)])
	for {
		f, more := frames.Next()
		if f.Function != "" && !strings.HasPrefix(f.Function, "runtime.") {
			return f.Function
		}
		if !more {
			return "the game"
		}
	}
}

func observe(g Game) look {
	l := look{place: g.Position(), ground: g.OnGround(), key: g.Key()}
	if s, ok := g.(SoundChecker); ok {
		l.silent = s.SilentEvents()
	}
	return l
}

// advance plays one tick.
func advance(g Game, input string) (l look, err error) {
	err = guard(func() error {
		if err := g.Step(input); err != nil {
			return err
		}
		if l = observe(g); !l.place.finite() {
			return errors.New("the position is not a number")
		}
		return nil
	})
	return l, err
}

func hashOf(g Game) string { return fmt.Sprintf("%016x", g.Hash()) }

func newScout(x *Explorer, seed uint64, steps int) *scout {
	return &scout{
		atlas: atlas{index: map[string]int32{}}, x: x, rng: rand.New(rand.NewPCG(seed, 0)),
		left: steps, reached: make([]bool, len(x.Areas)),
	}
}

func (s *scout) explore(ctx context.Context) error {
	if err := s.walk(s.origin); err != nil {
		return err
	}
	if s.game == nil {
		return errors.New("the game crashed on the way to its start")
	}
	all := s.left
	first := true
	for s.left > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !first {
			if ok, err := s.back(s.pick(s.left < all/4)); err != nil {
				return err
			} else if !ok {
				continue
			}
		}
		first = false
		s.burst()
	}
	return nil
}

// walk plays a trail from Reset. Its error means that the game cannot
// start; a crash on the way leaves no game.
func (s *scout) walk(way *trail) error {
	if s.game == nil {
		s.game = s.x.New()
		if s.game == nil {
			return errors.New("no game")
		}
	}
	s.past, s.held = nil, 0
	err := guard(func() error {
		s.game.Reset()
		s.now = observe(s.game)
		return nil
	})
	if err != nil {
		return fmt.Errorf("the game cannot start: %w", err)
	}
	if !s.now.place.finite() {
		return errors.New("the game cannot start: the position is not a number")
	}
	var legs []*trail
	for t := way; t != nil; t = t.prev {
		legs = append(legs, t)
	}
	for i := len(legs) - 1; i >= 0; i-- {
		for range legs[i].ticks {
			if !s.free {
				if s.left == 0 {
					return nil
				}
				s.left--
			}
			l, err := advance(s.game, s.x.Inputs[legs[i].input])
			s.extend(legs[i].input)
			if err != nil {
				s.crash(err)
				return nil
			}
			s.now = l
		}
	}
	s.arrive()
	return nil
}

// arrive enters the current state without a step from the one before.
func (s *scout) arrive() {
	s.at = s.cell(s.now.key)
	s.cells[s.at].visits++
	s.still, s.rest, s.ground, s.sinks = 0, s.now.place, s.now.place, false
	s.note(len(s.cells) == 1)
}

// note records the current state in its cell.
func (s *scout) note(always bool) {
	c := s.cells[s.at]
	c.ground = c.ground || s.now.ground
	for i := range s.x.Areas {
		a := &s.x.Areas[i]
		reached := a.holds(s.now.place)
		if g, ok := s.game.(AreaChecker); ok {
			reached = g.ReachedArea(a.Name)
		}
		if reached {
			s.reached[i] = true
			if a.Exit {
				c.exit, c.ended = true, true
			}
		}
	}
	// States in the air are poor places to return to: many are lost.
	if (s.now.ground || always) && (!c.kept || s.past.total()+s.held < c.trail.total()) {
		c.kept, c.trail, c.place = true, s.mark(), s.now.place
		c.hash = hashOf(s.game)
		if g, ok := s.game.(Snapshotter); ok {
			c.saved = g.Snapshot()
		}
	}
	s.weigh()
}

func (s *scout) extend(input int) {
	if s.held > 0 && input != s.input {
		s.mark()
	}
	s.input = input
	s.held++
}

// mark returns the way to the current state.
func (s *scout) mark() *trail {
	if s.held > 0 {
		s.past = &trail{prev: s.past, input: s.input, ticks: s.held, sum: s.past.total() + s.held}
		s.held = 0
	}
	return s.past
}

// pick chooses a cell to return to, more often one it has seen less. Late
// in the exploration it goes to the places that look like traps and have
// not been tried enough to tell.
func (s *scout) pick(late bool) *cell {
	if late {
		s.lookForTraps()
		var from []int32
		sum := int64(0)
		for _, t := range s.shut {
			ticks := 0
			for _, i := range t.cells {
				ticks += s.cells[i].ticks
			}
			if ticks < s.x.Trap {
				from = append(from, t.cells...)
			}
		}
		for _, i := range from {
			sum += s.weights.of[i]
		}
		if from != nil {
			if sum == 0 {
				return s.cells[0]
			}
			r := s.rng.Int64N(sum)
			for _, i := range from {
				if r -= s.weights.of[i]; r < 0 {
					return s.cells[i]
				}
			}
		}
	}
	if s.weights.sum == 0 {
		return s.cells[0]
	}
	return s.cells[s.weights.at(s.rng.Int64N(s.weights.sum))]
}

// lookForTraps brings shut up to date. That takes longer the more cells there
// are, so it plays a part of as many ticks in between.
func (s *scout) lookForTraps() {
	if s.looked && s.lookedAt-s.left < len(s.cells)/16 {
		return
	}
	s.shut, s.looked, s.lookedAt = s.traps(), true, s.left
}

// weigh sets how often pick returns to the current cell.
func (s *scout) weigh() {
	c, w := s.cells[s.at], int64(0)
	if c.kept && !c.exit {
		w = max(1, (1<<20)/int64(1+c.visits))
	}
	s.weights.set(int(s.at), w)
}

// back returns to a cell: at once by a snapshot, or else by the inputs
// that led there. After those it takes a snapshot for the next time. It is
// false when the game did not get there.
func (s *scout) back(c *cell) (bool, error) {
	if g, ok := s.game.(Snapshotter); ok && c.saved != nil {
		err := guard(func() error {
			g.Restore(c.saved)
			s.now = observe(s.game)
			return nil
		})
		if err != nil {
			return false, fmt.Errorf("restore a snapshot: %w", err)
		}
		s.past, s.held = c.trail, 0
		s.arrive()
		return true, nil
	}
	if err := s.walk(c.trail); err != nil {
		return false, err
	}
	if s.game == nil || s.left == 0 {
		return false, nil
	}
	if g, ok := s.game.(Snapshotter); ok {
		c.saved = g.Snapshot()
	}
	return true, nil
}

// burst tries random inputs until they lead to nothing new or the game
// ends.
func (s *scout) burst() {
	// Moving on is cheap with snapshots. Without them a short stay is not
	// worth the walk.
	patience := 8
	if _, ok := s.game.(Snapshotter); ok {
		patience = 2
	}
	for idle := 0; idle < patience || s.still >= s.x.Hold; idle++ {
		input := s.rng.IntN(len(s.x.Inputs))
		for range 1 + s.rng.IntN(s.x.Hold) {
			if !s.tick(input) {
				return
			}
			if s.fresh {
				idle = -1
			}
			if s.still >= s.x.Still {
				before := sighted{kind: Stuck, alike: s.near(s.now.place), place: s.now.place, trail: s.mark(), hash: hashOf(s.game)}
				moved, ok := s.wriggle()
				if !ok {
					return
				}
				if !moved {
					s.sight(before)
					s.cells[s.at].stuck = true
					return
				}
			}
		}
	}
}

// wriggle holds each input in turn, to see whether any moves the
// character. It is not ok when the game or the budget ended first.
func (s *scout) wriggle() (moved, ok bool) {
	s.still, s.rest = 0, s.now.place
	for input := range s.x.Inputs {
		for range s.x.Hold {
			if !s.tick(input) {
				return false, false
			}
			if s.still == 0 {
				return true, true
			}
		}
	}
	return false, true
}

// tick plays one tick and looks for trouble. It is false when there is
// nothing left to play.
func (s *scout) tick(input int) bool {
	if s.left == 0 {
		return false
	}
	s.left--
	s.fresh = false
	l, err := advance(s.game, s.x.Inputs[input])
	s.extend(input)
	c := s.cells[s.at]
	c.ticks++
	if err != nil {
		s.crash(err)
		c.ended = true
		return false
	}
	s.now = l
	n := len(s.cells)
	if at := s.cell(l.key); at != s.at {
		c.leads(at)
		s.at, c = at, s.cells[at]
		c.visits++
	}
	s.fresh = len(s.cells) > n
	s.note(false)
	for _, name := range l.silent {
		s.sight(sighted{kind: Silent, alike: name, name: name, place: l.place, trail: s.mark(), hash: hashOf(s.game)})
	}
	if s.still++; l.place.far(s.rest) > s.x.Near/100 {
		s.still, s.rest = 0, l.place
	}
	switch {
	case l.ground:
		s.ground, s.sinks = l.place, false
	case !s.sinks && l.place[1] < s.ground[1]:
		s.sank, s.sinks = l.place, true
	}
	if l.place[1] < s.x.Bottom {
		place := l.place
		if s.sinks {
			place = s.sank
		}
		s.sight(sighted{kind: Fell, alike: s.near(place), place: place, trail: s.mark(), hash: hashOf(s.game)})
		c.ended = true
		return false
	}
	return !c.exit
}

// near names the neighbourhood of a place, to count what happens in one
// spot again and again only once.
func (s *scout) near(p Vec) string {
	n := s.x.Near / 4
	return fmt.Sprintf("%.0f %.0f %.0f", p[0]/n, p[1]/n, p[2]/n)
}

// crash records an error of the game, which is then of no more use, and
// neither are its snapshots.
func (s *scout) crash(err error) {
	s.sight(sighted{kind: Crash, alike: alikeMessage(err.Error()), detail: err.Error(), place: s.now.place, trail: s.mark()})
	s.game = nil
	for _, c := range s.cells {
		c.saved = nil
	}
}

// sight records a finding, or a shorter way to one it has.
func (s *scout) sight(f sighted) {
	f.count = 1
	for _, o := range s.found {
		if o.kind == f.kind && o.alike == f.alike {
			if f.count += o.count; o.trail.total() <= f.trail.total() {
				o.count = f.count
			} else {
				*o = f
			}
			return
		}
	}
	s.found = append(s.found, &f)
}
