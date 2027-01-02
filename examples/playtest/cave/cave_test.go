package cave_test

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/examples/playtest/cave"
	"github.com/trogonengine/trogon/testing/playtest"
)

var keep = flag.Bool("keep", false, "write the findings of the broken level to testdata/findings")

func parse(t testing.TB, text string) cave.Level {
	t.Helper()
	l, err := cave.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func explore(t testing.TB, x playtest.Explorer) playtest.Exploration {
	t.Helper()
	r, err := x.Explore(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// walker hides the snapshots of a game, so that the explorer has to walk
// back to every place.
type walker struct{ playtest.Game }

// With other seeds and without snapshots too, the broken level gives its
// three faults, one finding each, and the mended one gives none.
func TestExplorerFindsTheFaults(t *testing.T) {
	for base := range uint64(8) {
		for _, snapshots := range []bool{true, false} {
			if !snapshots && base > 0 {
				continue // slow
			}
			play := func(text string) (playtest.Explorer, []playtest.Finding) {
				l := parse(t, text)
				x := cave.Explorer(l)
				for i := range x.Seeds {
					x.Seeds[i] = base*100 + uint64(i)
				}
				if !snapshots {
					x.New = func() playtest.Game { return walker{cave.New(l)} }
					x.Steps *= 10
				}
				return x, explore(t, x).Findings
			}
			if _, got := play(cave.Mended); len(got) != 0 {
				t.Errorf("seeds from %d, snapshots %v: the mended level has %+v", base*100, snapshots, got)
			}
			x, got := play(cave.Broken)
			if len(got) != 3 || got[0].Kind != playtest.Fell || got[1].Kind != playtest.NoWayOut || got[2].Kind != playtest.Unreached {
				t.Fatalf("seeds from %d, snapshots %v: %+v", base*100, snapshots, got)
			}
			hole, pit, room := got[0], got[1], got[2]
			if hole.Place[0] < 30 || hole.Place[0] > 32 || hole.Count < 2 {
				t.Errorf("the hole: %+v", hole)
			}
			if pit.Place[0] < 16 || pit.Place[0] > 19 || pit.Place[1] > 6 {
				t.Errorf("the pit: %+v", pit)
			}
			if room.Name != "treasure room" {
				t.Errorf("the room: %+v", room)
			}
			for _, f := range got {
				if again, err := x.Reproduce(context.Background(), f); !again || err != nil || f.Unstable {
					t.Errorf("%s does not happen again: %v %v", f.Kind, again, err)
				}
			}
		}
	}
}

func TestExplorerRepeatsItself(t *testing.T) {
	x := cave.Explorer(parse(t, cave.Broken))
	want := explore(t, x)
	if want.Steps != x.Steps*len(x.Seeds) {
		t.Errorf("played %d ticks", want.Steps)
	}
	for workers := range 5 {
		x.Workers = workers + 1
		if got := explore(t, x); !reflect.DeepEqual(got, want) {
			t.Fatalf("%d workers: %+v, want %+v", x.Workers, got, want)
		}
	}
}

// random holds random inputs and starts over after a fall, at the exit and,
// unless it is 0, after so many ticks. It adds the cells it sees to seen.
func random(l cave.Level, exit playtest.Area, seed uint64, steps, restart int, seen map[string]bool) {
	r := rand.New(rand.NewPCG(seed, 0))
	g := cave.New(l)
	inputs := cave.Inputs()
	for age := 0; steps > 0; {
		input := inputs[r.IntN(len(inputs))]
		for range min(steps, 1+r.IntN(30)) {
			if err := g.Step(input); err != nil {
				panic(err)
			}
			steps--
			age++
			seen[g.Key()] = true
			p := g.Position()
			if p[1] < -3 || p[0] >= exit.Min[0] && p[1] <= exit.Max[1] && p[1] >= exit.Min[1] || restart > 0 && age >= restart {
				g.Reset()
				age = 0
			}
		}
	}
}

// Four seeds see more together than random play with the same seeds and
// ticks, whether that starts over now and then or not.
func TestExplorerCoversMoreThanRandomPlay(t *testing.T) {
	for _, text := range []string{cave.Broken, cave.Mended} {
		l := parse(t, text)
		x := cave.Explorer(l)
		x.Steps = 20_000
		ours, theirs := 0, 0
		const rounds = 10
		for round := range uint64(rounds) {
			for i := range x.Seeds {
				x.Seeds[i] = round*10 + uint64(i)
			}
			got, most := explore(t, x).Cells, 0
			for _, restart := range []int{0, 500, 2000} {
				seen := map[string]bool{}
				for _, seed := range x.Seeds {
					random(l, x.Areas[2], seed, x.Steps, restart, seen)
				}
				most = max(most, len(seen))
			}
			if got <= most {
				t.Errorf("round %d: %d cells, random play %d", round, got, most)
			}
			ours, theirs = ours+got, theirs+most
		}
		t.Logf("%d cells on average, random play %d", ours/rounds, theirs/rounds)
	}
}

// The findings kept from the broken level still fail there and pass on the
// mended one. Run with -keep after a change to either.
func TestKeptFindings(t *testing.T) {
	dir := filepath.Join("testdata", "findings")
	if *keep {
		for _, f := range explore(t, cave.Explorer(parse(t, cave.Broken))).Findings {
			data, err := json.MarshalIndent(f, "", "\t")
			if err != nil {
				t.Fatal(err)
			}
			name := strings.ReplaceAll(string(f.Kind), " ", "-") + ".json"
			if err := os.WriteFile(filepath.Join(dir, name), append(data, '\n'), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	names, err := playtest.Files(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(names, []string{"fell", "no-way-out", "unreached"}) {
		t.Fatalf("kept %v", names)
	}
	for text, fails := range map[string]bool{cave.Broken: true, cave.Mended: false} {
		err := cave.Explorer(parse(t, text)).Suite().Run(context.Background(), dir, names, func(c playtest.Case, _ *playtest.Fault) {
			if (c.Failure != "") != fails {
				t.Errorf("broken level %v: %s", fails, c.Evidence())
			}
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func Example() {
	level, err := cave.Parse(cave.Broken)
	if err != nil {
		log.Fatal(err)
	}
	report, err := cave.Explorer(level).Explore(context.Background())
	if err != nil {
		log.Fatal(err)
	}
	for _, f := range report.Findings {
		fmt.Printf("%s at %d, %d\n", f.Kind, int(f.Place[0]), int(f.Place[1]))
	}
	// Output:
	// fell at 30, 6
	// no way out at 18, 1
	// unreached at 24, 16
}
