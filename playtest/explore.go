package playtest

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"runtime"
	"slices"
	"strings"
	"sync"
)

// Vec is a place in the game's units: X, Y up, Z.
type Vec [3]float64

func (a Vec) far(b Vec) float64 { return math.Hypot(math.Hypot(a[0]-b[0], a[1]-b[1]), a[2]-b[2]) }

func (a Vec) finite() bool {
	for _, c := range a {
		if math.IsNaN(c) || math.IsInf(c, 0) {
			return false
		}
	}
	return true
}

// Game is what an [Explorer] plays: one character in one level. The same
// inputs after Reset must always give the same states.
type Game interface {
	// Reset returns to the start of the level.
	Reset()
	// Step holds an input for one tick. An error or a panic is a crash.
	Step(input string) error
	// Position is where the character is.
	Position() Vec
	// OnGround reports whether it stands on something.
	OnGround() bool
	// Key names what the state counts as for coverage, such as the square
	// metre the character is in. States with one key should offer about the
	// same ways on: a door that opens for good belongs in it.
	Key() string
	// Hash covers all state that a replay must repeat.
	Hash() uint64
}

// Snapshotter is a [Game] that can save its state and return to it. The
// explorer then spends no ticks on walking back to a place. A snapshot must
// stay as it is while the game goes on, and is only given to the game that
// made it.
type Snapshotter interface {
	Snapshot() any
	Restore(snapshot any)
}

// SoundChecker is a [Game] that notices events without sound.
type SoundChecker interface {
	// SilentEvents names the events of the last tick that should have made
	// a sound and did not.
	SilentEvents() []string
}

// AreaChecker reports an actual game event, such as contact with a moving
// goal. When implemented, it replaces the point-in-box test for each area.
type AreaChecker interface {
	ReachedArea(name string) bool
}

// Area is a box that the character should be able to reach.
type Area struct {
	Name     string
	Min, Max Vec
	// Exit marks the end of the level. Playing on from there is no use, and
	// a place counts as one without a way out unless it leads to an exit.
	Exit bool
}

func (a *Area) holds(p Vec) bool {
	for i, c := range p {
		if !(c >= a.Min[i] && c <= a.Max[i]) {
			return false
		}
	}
	return true
}

// Kind is what an [Explorer] found.
type Kind string

const (
	// Crash: a step failed or panicked.
	Crash Kind = "crash"
	// Fell: the character fell through the world.
	Fell Kind = "fell"
	// Stuck: no input moves the character.
	Stuck Kind = "stuck"
	// NoWayOut: the character moves, but never left the place.
	NoWayOut Kind = "no way out"
	// Unreached: no seed got to an [Area].
	Unreached Kind = "unreached"
	// Silent: an event made no sound. See [SoundChecker].
	Silent Kind = "silent"
)

func kinds() []Kind { return []Kind{Crash, Fell, Stuck, NoWayOut, Unreached, Silent} }

// Hold is an input held for a number of ticks.
type Hold struct {
	Input string `json:"input"`
	Ticks int    `json:"ticks"`
}

// Finding is one problem, with what it takes to see it again. Alike ones
// are one Finding, with the shortest replay. It encodes to JSON, and
// [Explorer.Suite] runs the file as a regression test.
type Finding struct {
	Kind Kind `json:"kind"`
	// Name is the area that was not reached or the event without sound.
	Name   string `json:"name,omitempty"`
	Detail string `json:"detail,omitempty"`
	// Place is where it happened. For Fell it is where the character sank
	// below the ground it last stood on.
	Place Vec `json:"place"`
	// Inputs lead there from Reset. Unreached has none: its replay explores
	// again with Seeds and Steps.
	Inputs []Hold `json:"inputs,omitempty"`
	Hash   string `json:"hash,omitempty"` // of the state after Inputs
	// Cells are the keys of a place without a way out.
	Cells []string `json:"cells,omitempty"`
	Seeds []uint64 `json:"seeds"` // that met it
	Steps int      `json:"steps,omitempty"`
	Count int      `json:"count"` // times it was met
	// Unstable: the replay did not give the same again, so the game does
	// not repeat itself.
	Unstable bool `json:"unstable,omitempty"`
}

// Exploration is the outcome of [Explorer.Explore].
type Exploration struct {
	// Findings are by kind, those with the shortest replays first.
	Findings []Finding
	Cells    int // different keys seen by all seeds together
	Steps    int // ticks played by all seeds together, without those that check the findings
}

// Explorer plays a game by itself to find where players get lost. It
// remembers how to get to every key it saw, returns to those it saw least,
// and tries random inputs from there. It stands for the tester who tries
// everything, not for one who knows the way: what it does not find may
// still be there.
//
// A game that hangs in a step hangs the explorer.
type Explorer struct {
	// New makes a game. Seeds run in parallel, each on games of its own.
	New func() Game
	// Inputs are what a player can hold in one tick, combinations included.
	Inputs []string
	// Steps is the number of ticks that each seed may play.
	Steps int
	Seeds []uint64
	// Bottom is a height below every place the character may be.
	Bottom float64
	Areas  []Area

	// Hold is the longest that an input is held, in ticks; 0 is 30.
	Hold int
	// Still is how many ticks without motion make the explorer test whether
	// any input moves the character; 0 is 120.
	Still int
	// Trap is how many ticks it must have tried in a place before that
	// counts as one without a way out; 0 is 2000.
	Trap int
	// Near is how close alike findings are the same one; 0 is 2. A hundredth
	// of it counts as standing still.
	Near float64
	// Workers is how many seeds run at once; 0 is one per processor. It
	// does not change the outcome.
	Workers int
}

func (x Explorer) setup() (Explorer, error) {
	x.Hold = cmp.Or(x.Hold, 30)
	x.Still = cmp.Or(x.Still, 120)
	x.Trap = cmp.Or(x.Trap, 2000)
	x.Near = cmp.Or(x.Near, 2)
	x.Workers = cmp.Or(x.Workers, runtime.GOMAXPROCS(0))
	switch {
	case x.New == nil:
		return x, errors.New("missing game")
	case len(x.Inputs) == 0:
		return x, errors.New("missing inputs")
	case x.Steps < 1 || len(x.Seeds) == 0:
		return x, errors.New("missing steps or seeds")
	case x.Hold < 1 || x.Still < 1 || x.Trap < 1 || x.Workers < 1 || !(x.Near > 0):
		return x, errors.New("negative explorer limits")
	}
	for i := range x.Areas {
		if x.Areas[i].Name == "" || slices.ContainsFunc(x.Areas[:i], func(a Area) bool { return a.Name == x.Areas[i].Name }) {
			return x, fmt.Errorf("area %d needs a name of its own", i)
		}
	}
	return x, nil
}

// Explore plays every seed and reports what they found. The same Explorer
// and game give the same Exploration. The error is non-nil for an invalid
// Explorer, a game that cannot start, or cancellation.
func (x Explorer) Explore(ctx context.Context) (Exploration, error) {
	x, err := x.setup()
	if err != nil {
		return Exploration{}, err
	}
	scouts, err := x.scout(ctx)
	if err != nil {
		return Exploration{}, err
	}
	var out Exploration
	all := &atlas{index: map[string]int32{}}
	for _, s := range scouts {
		out.Steps += x.Steps - s.left
		all.add(&s.atlas)
	}
	out.Cells = len(all.cells)
	out.Findings = x.group(scouts)
	for _, t := range all.traps() {
		if t.ticks >= x.Trap {
			out.Findings = append(out.Findings, x.trapped(all, t, scouts))
		}
	}
	for i, a := range x.Areas {
		if !slices.ContainsFunc(scouts, func(s *scout) bool { return s.reached[i] }) {
			var middle Vec
			for k := range middle {
				middle[k] = a.Min[k] + (a.Max[k]-a.Min[k])/2
			}
			out.Findings = append(out.Findings, Finding{
				Kind: Unreached, Name: a.Name, Place: middle, Seeds: slices.Clone(x.Seeds), Steps: x.Steps, Count: len(x.Seeds),
				Detail: fmt.Sprintf("not reached in %d ticks from each of %d seeds", x.Steps, len(x.Seeds)),
			})
		}
	}
	for i := range out.Findings {
		if f := &out.Findings[i]; f.Kind != Unreached {
			r, err := x.replay(ctx, *f, false)
			if err != nil {
				return Exploration{}, err
			}
			f.Unstable = !r.again || r.hash != f.Hash
		}
	}
	slices.SortStableFunc(out.Findings, func(a, b Finding) int {
		return cmp.Or(cmp.Compare(slices.Index(kinds(), a.Kind), slices.Index(kinds(), b.Kind)), cmp.Compare(ticks(a.Inputs), ticks(b.Inputs)))
	})
	return out, nil
}

func ticks(inputs []Hold) int {
	n := 0
	for _, h := range inputs {
		n += h.Ticks
	}
	return n
}

// scout plays the seeds, each on its own, so their order in time does not
// matter.
func (x *Explorer) scout(ctx context.Context) ([]*scout, error) {
	scouts := make([]*scout, len(x.Seeds))
	errs := make([]error, len(x.Seeds))
	next := make(chan int)
	var wg sync.WaitGroup
	for range min(x.Workers, len(x.Seeds)) {
		wg.Go(func() {
			for i := range next {
				scouts[i] = newScout(x, x.Seeds[i], x.Steps)
				errs[i] = guard(func() error { return scouts[i].explore(ctx) })
			}
		})
	}
	for i := range x.Seeds {
		next <- i
	}
	close(next)
	wg.Wait()
	return scouts, errors.Join(ctx.Err(), errors.Join(errs...))
}

// group joins the findings of all seeds that are alike: near one another,
// or with the same message.
func (x *Explorer) group(scouts []*scout) []Finding {
	type sighting struct {
		*sighted
		seed  uint64
		group int
	}
	var all []sighting
	for i, s := range scouts {
		for _, f := range s.found {
			g := len(all)
			all = append(all, sighting{f, x.Seeds[i], g})
			for k := range all[:g] {
				o := &all[k]
				if o.kind != f.kind || o.group == g {
					continue
				}
				alike := o.alike == f.alike
				if f.kind == Fell || f.kind == Stuck {
					alike = o.place.far(f.place) <= x.Near
				}
				if alike { // the new one may join two groups
					for old, j := o.group, 0; j < len(all); j++ {
						if all[j].group == old {
							all[j].group = g
						}
					}
				}
			}
		}
	}
	var out []Finding
	at := map[int]int{}
	best := []int{}
	for _, s := range all {
		i, ok := at[s.group]
		if !ok {
			i = len(out)
			at[s.group] = i
			out = append(out, Finding{Kind: s.kind})
			best = append(best, math.MaxInt)
		}
		f := &out[i]
		f.Count += s.count
		if !slices.Contains(f.Seeds, s.seed) {
			f.Seeds = append(f.Seeds, s.seed)
		}
		if s.trail.total() < best[i] {
			best[i] = s.trail.total()
			f.Name, f.Detail, f.Place, f.Hash, f.Inputs = s.name, s.detail, s.place, s.hash, s.trail.holds(x.Inputs)
		}
	}
	return out
}

// trapped turns a place without a way out into a finding, by the shortest
// way into it.
func (x *Explorer) trapped(all *atlas, t trap, scouts []*scout) Finding {
	f := Finding{Kind: NoWayOut, Detail: fmt.Sprintf("tried %d ticks across %d cells", t.ticks, len(t.cells))}
	var way *cell
	for _, i := range t.cells {
		c := all.cells[i]
		f.Cells = append(f.Cells, c.key)
		if c.kept && (way == nil || c.trail.total() < way.trail.total()) {
			way = c
		}
	}
	slices.Sort(f.Cells)
	for i, s := range scouts {
		if slices.ContainsFunc(f.Cells, func(key string) bool { _, ok := s.index[key]; return ok }) {
			f.Seeds = append(f.Seeds, x.Seeds[i])
			f.Count++
		}
	}
	f.Place, f.Hash, f.Inputs = way.place, way.hash, way.trail.holds(x.Inputs)
	return f
}

// trail is a way from Reset: the inputs held, last one first.
type trail struct {
	prev  *trail
	input int
	ticks int
	sum   int
}

func (t *trail) total() int {
	if t == nil {
		return 0
	}
	return t.sum
}

func (t *trail) holds(inputs []string) []Hold {
	var out []Hold
	for ; t != nil; t = t.prev {
		if n := len(out); n > 0 && out[n-1].Input == inputs[t.input] {
			out[n-1].Ticks += t.ticks
			continue
		}
		out = append(out, Hold{inputs[t.input], t.ticks})
	}
	slices.Reverse(out)
	return out
}

// alikeMessage leaves the numbers out of a message, so that a crash at
// another index is the same crash.
func alikeMessage(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return -1
		}
		return r
	}, s)
}
