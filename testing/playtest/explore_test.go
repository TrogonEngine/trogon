package playtest

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
	"testing"
)

// line is a walk along a line from 0, with trouble at some places.
type line struct {
	x      int
	glue   int // no input moves the character from here
	pit    int // from here on there is only right, up to three places
	crash  int
	fails  int // the step fails with an error
	nan    int
	silent int
	drift  *int // counts games, to make each differ
}

func (l *line) Reset() { l.x = 0 }
func (l *line) Step(input string) error {
	if l.x != 0 && l.x == l.glue {
		return nil
	}
	to := l.x
	switch input {
	case "left":
		to--
	case "right":
		to++
	}
	if l.pit != 0 && l.x >= l.pit {
		to = min(max(to, l.pit), l.pit+3)
	}
	l.x = max(min(to, 40), -40)
	if l.crash != 0 && l.x == l.crash {
		_ = []int{}[l.x]
	}
	if l.fails != 0 && l.x == l.fails {
		return errors.New("lost the character")
	}
	return nil
}

func (l *line) Position() Vec {
	if l.nan != 0 && l.x == l.nan {
		return Vec{math.NaN()}
	}
	return Vec{float64(l.x)}
}
func (l *line) OnGround() bool { return true }
func (l *line) Key() string    { return string(rune('a' + (l.x+40)/4)) }
func (l *line) Hash() uint64 {
	h := uint64(l.x + 100)
	if l.drift != nil {
		*l.drift++
		h += uint64(*l.drift) << 32
	}
	return h
}

func (l *line) SilentEvents() []string {
	if l.silent != 0 && l.x == l.silent {
		return []string{"bell"}
	}
	return nil
}

func along(l line) Explorer {
	return Explorer{
		New:    func() Game { g := l; return &g },
		Inputs: []string{"wait", "left", "right"},
		Steps:  20_000, Seeds: []uint64{1, 2, 3}, Bottom: -1,
		Areas: []Area{{Name: "right end", Min: Vec{40}, Max: Vec{40}}},
	}
}

func findings(t *testing.T, x Explorer) []Finding {
	t.Helper()
	r, err := x.Explore(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return r.Findings
}

func TestExplorerKinds(t *testing.T) {
	for _, tt := range []struct {
		name   string
		game   line
		kinds  []Kind
		place  float64
		detail string
	}{
		{name: "no fault", game: line{}},
		{"panic", line{crash: -9}, []Kind{Crash}, -8, "panic in github.com/trogonengine/trogon/testing/playtest.(*line).Step: runtime error: index out of range [-9]"},
		{"error", line{fails: -9}, []Kind{Crash}, -8, "lost the character"},
		{"not a number", line{nan: -9}, []Kind{Crash}, -8, "the position is not a number"},
		{"glue", line{glue: -20}, []Kind{Stuck}, -20, ""},
		{"glue in the way", line{glue: 20}, []Kind{Stuck, Unreached}, 20, ""},
		{"pit", line{pit: 12}, []Kind{NoWayOut, Unreached}, 12, "tried"},
		{"silent bell", line{silent: 7}, []Kind{Silent}, 7, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			x := along(tt.game)
			got := findings(t, x)
			var kinds []Kind
			for _, f := range got {
				kinds = append(kinds, f.Kind)
				if f.Unstable {
					t.Errorf("unstable: %+v", f)
				}
				if again, err := x.Reproduce(context.Background(), f); !again || err != nil {
					t.Errorf("%+v does not happen again: %v", f, err)
				}
				// Without the fault it does not.
				if again, err := along(line{}).Reproduce(context.Background(), f); again || err != nil {
					t.Errorf("%+v happens in a game without faults: %v", f, err)
				}
			}
			if !slices.Equal(kinds, tt.kinds) {
				t.Fatalf("found %+v, want %v", got, tt.kinds)
			}
			if len(got) > 0 && (got[0].Place[0] != tt.place || !strings.HasPrefix(got[0].Detail, tt.detail)) {
				t.Errorf("found %+v", got[0])
			}
			if len(got) > 0 && got[0].Kind != NoWayOut && len(got[0].Seeds) != 3 {
				t.Errorf("seeds %v", got[0].Seeds)
			}
		})
	}
}

func TestExplorerNoticesAGameThatDiffers(t *testing.T) {
	games := 0
	x := along(line{silent: 7, drift: &games})
	x.Workers = 1
	if f := findings(t, x); len(f) != 1 || !f[0].Unstable {
		t.Fatalf("found %+v", f)
	}
}

// saver is a line that makes snapshots. They do not fit another game.
type saver struct {
	line
	walks, restored int
}

type saved struct {
	by *saver
	x  int
}

func (g *saver) Reset()        { g.line.Reset(); g.walks++ }
func (g *saver) Snapshot() any { return saved{g, g.x} }
func (g *saver) Restore(snapshot any) {
	s := snapshot.(saved)
	if s.by != g {
		panic("a snapshot of another game")
	}
	g.x = s.x
	g.restored++
}

func TestExplorerKeepsSnapshotsToTheirGame(t *testing.T) {
	var games []*saver
	x := along(line{})
	x.New = func() Game {
		games = append(games, &saver{line: line{crash: 21}})
		return games[len(games)-1]
	}
	x.Seeds, x.Workers, x.Areas = x.Seeds[:1], 1, nil
	if f := findings(t, x); len(f) != 1 || f[0].Kind != Crash || f[0].Unstable {
		t.Fatalf("found %+v", f)
	}
	// A game after a crash makes snapshots of its own, so it walks to each of
	// the 16 cells before the crash once at most.
	for i, g := range games {
		if g.walks > 16 {
			t.Errorf("game %d walked back %d times, and used %d snapshots", i, g.walks, g.restored)
		}
	}
}

func TestExplorerRefuses(t *testing.T) {
	for name, change := range map[string]func(x *Explorer){
		"no game":        func(x *Explorer) { x.New = nil },
		"nil game":       func(x *Explorer) { x.New = func() Game { return nil } },
		"no inputs":      func(x *Explorer) { x.Inputs = nil },
		"no steps":       func(x *Explorer) { x.Steps = 0 },
		"no seeds":       func(x *Explorer) { x.Seeds = nil },
		"nameless area":  func(x *Explorer) { x.Areas = []Area{{}} },
		"negative trap":  func(x *Explorer) { x.Trap = -1 },
		"no start":       func(x *Explorer) { x.New = func() Game { return (*line)(nil) } },
		"start nowhere":  func(x *Explorer) { x.New = func() Game { return &nowhere{} } },
		"same area name": func(x *Explorer) { x.Areas = append(x.Areas, x.Areas[0]) },
	} {
		x := along(line{})
		change(&x)
		if _, err := x.Explore(context.Background()); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := along(line{}).Explore(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

type nowhere struct{ line }

func (nowhere) Position() Vec { return Vec{math.Inf(1)} }

func TestExplorerSuiteRefusesDamagedFindings(t *testing.T) {
	x := along(line{glue: 20})
	good := findings(t, x)[0]
	for name, change := range map[string]func(f *Finding){
		"":              func(*Finding) {},
		"kind":          func(f *Finding) { f.Kind = "odd" },
		"unknown input": func(f *Finding) { f.Inputs = []Hold{{"up", 1}} },
		"no ticks":      func(f *Finding) { f.Inputs = []Hold{{"left", 0}} },
		"endless":       func(f *Finding) { f.Inputs = []Hold{{"left", math.MaxInt}, {"left", math.MaxInt}} },
		"unknown area":  func(f *Finding) { f.Kind, f.Name, f.Steps = Unreached, "attic", 10 },
	} {
		f := good
		change(&f)
		data, err := json.Marshal(f)
		if err != nil {
			t.Fatal(err)
		}
		c, _, err := x.Suite().RunData(context.Background(), "finding", data)
		if err != nil {
			t.Fatal(err)
		}
		if name == "" {
			if !strings.HasPrefix(c.Failure, "stuck") || c.Hash != good.Hash || c.Tick != uint64(ticks(good.Inputs)) || c.Step != len(good.Inputs) {
				t.Errorf("a good finding: %s", c.Evidence())
			}
		} else if c.Failure != "invalid scenario file" {
			t.Errorf("%s: %s", name, c.Evidence())
		}
	}
}

type goalLine struct {
	line
	hit bool
}

func (g *goalLine) ReachedArea(name string) bool { return name == "right end" && g.hit }

func TestAreaCheckerUsesActualGoalContact(t *testing.T) {
	x := along(line{})
	x.Steps = 200
	x.Areas[0].Min, x.Areas[0].Max = Vec{}, Vec{}
	x.New = func() Game { return &goalLine{} }
	if got := findings(t, x); len(got) != 1 || got[0].Kind != Unreached {
		t.Fatal(got)
	}
	x.Areas[0].Min, x.Areas[0].Max = Vec{400}, Vec{410}
	x.New = func() Game { return &goalLine{hit: true} }
	if got := findings(t, x); len(got) != 0 {
		t.Fatal(got)
	}
}
