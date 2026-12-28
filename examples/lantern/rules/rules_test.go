package rules

import (
	"slices"
	"strings"
	"testing"
)

func level(t *testing.T, rows ...string) *Game {
	t.Helper()
	g, err := New(Level{Name: "test", Rows: rows})
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// bot plays without looking through walls more than a careful player with a
// good memory would: it knows the map, and keeps away from the shades.
type bot struct {
	cost []int
	open []cell
}

func (b *bot) input(g *Game) Input {
	from := g.Keeper.cell()
	// The way to every cell, where cells near a shade cost more.
	danger := func(c cell) int {
		n := 1
		for _, s := range g.Shades {
			if at := s.At.cell(); abs(at.x-c.x)+abs(at.y-c.y) <= 4 {
				n += 12 * (5 - abs(at.x-c.x) - abs(at.y-c.y))
			}
		}
		return n
	}
	b.cost = slices.Repeat([]int{1 << 30}, len(g.walls))
	previous := map[cell]cell{}
	b.cost[g.index(from)] = 0
	b.open = append(b.open[:0], from)
	for len(b.open) > 0 {
		c := b.open[0]
		b.open = b.open[1:]
		for _, n := range []cell{{c.x + 1, c.y}, {c.x - 1, c.y}, {c.x, c.y + 1}, {c.x, c.y - 1}} {
			if !g.solid(n) {
				if v := b.cost[g.index(c)] + danger(n); v < b.cost[g.index(n)] {
					b.cost[g.index(n)], previous[n] = v, c
					b.open = append(b.open, n)
				}
			}
		}
	}
	goals := []cell{g.Gate.cell()}
	if len(g.Flies) > 0 {
		goals = goals[:0]
		for _, f := range g.Flies {
			goals = append(goals, f.cell())
		}
	}
	goal := slices.MinFunc(goals, func(x, y cell) int { return b.cost[g.index(x)] - b.cost[g.index(y)] })
	for goal != from && previous[goal] != from {
		goal = previous[goal]
	}
	in := Input{}
	for _, s := range g.Shades {
		in.Hood = in.Hood || s.At.near(g.Keeper, 9*Unit) && s.Mood != Hunting
	}
	to := goal.middle()
	x, y := to.X-g.Keeper.X, to.Y-g.Keeper.Y
	in.X, in.Y = float32(x)/walk, float32(y)/walk
	return in
}

// Every level can be won, by a player that is neither lucky nor fast.
func TestLevels(t *testing.T) {
	names := map[string]bool{}
	for _, l := range Levels() {
		g, err := New(l)
		if err != nil {
			t.Error(err)
			continue
		}
		if names[l.Name] {
			t.Errorf("two levels are called %q", l.Name)
		}
		names[l.Name] = true
		g.field(g.Keeper.cell())
		for _, p := range append(slices.Clone(g.Flies), g.Flasks...) {
			if g.reached[g.index(p.cell())] < 0 {
				t.Errorf("%s: nobody can reach cell %v", l.Name, p.cell())
			}
		}
		b := &bot{}
		for g.Ticks < 6*60*TickRate && !g.Won {
			g.Step(b.input(g))
			for i, s := range g.Shades {
				if g.solid(s.At.cell()) {
					t.Fatalf("%s: shade %d is in a wall", l.Name, i)
				}
			}
			if !g.free(g.Keeper) {
				t.Fatalf("%s: the keeper is in a wall", l.Name)
			}
		}
		t.Logf("%-16s won %v after %3d s and %d falls", l.Name, g.Won, g.Ticks/TickRate, g.Falls)
		if !g.Won || g.Falls > 8 {
			t.Errorf("%s: not won, or only after %d falls", l.Name, g.Falls)
		}
	}
}

func TestBadLevels(t *testing.T) {
	for want, rows := range map[string][]string{
		"empty":     {},
		"cells":     {"####", "#@#"},
		"open":      {"#####", "#@oD#", "#...#", "##.##"},
		"unknown":   {"####", "#@?#", "####"},
		"0 gates":   {"####", "#@o#", "####"},
		"0 firefli": {"####", "#@.D", "####"},
	} {
		if _, err := New(Level{Rows: rows}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

func TestGate(t *testing.T) {
	g := level(t, "######", "#@.oD#", "######")
	if !g.Wall(4, 1) {
		t.Error("the gate is open from the start")
	}
	var seen []Event
	for range 200 {
		g.Step(Input{X: 1})
		seen = append(seen, g.Events...)
	}
	if !slices.Equal(seen, []Event{Firefly, Open, Won}) || !g.Won {
		t.Errorf("events %v", seen)
	}
}

func TestLantern(t *testing.T) {
	g := level(t, "########", "#@.*..o#", "######D#")
	for range FullOil {
		g.Step(Input{})
	}
	if g.Oil != 0 || g.Lit() || !slices.Equal(g.Events, []Event{Dark}) {
		t.Errorf("oil %d, events %v", g.Oil, g.Events)
	}
	for len(g.Flasks) > 0 && g.Ticks < 2*FullOil {
		g.Step(Input{X: 1})
	}
	if g.Oil != flask || !g.Lit() {
		t.Errorf("oil %d after a flask", g.Oil)
	}
	g.Step(Input{Hood: true})
	if g.Oil != flask || g.Lit() {
		t.Errorf("a covered lantern burns: %d", g.Oil)
	}
}

// A shade notices light from afar, and nothing through a wall.
func TestSight(t *testing.T) {
	for name, c := range map[string]struct {
		row  string
		hood bool
		want bool
	}{
		"light":            {"#@....S.oD#", false, true},
		"a covered light":  {"#@....S.oD#", true, false},
		"near in the dark": {"#@.S....oD#", true, true},
		"a wall":           {"#@..#S..oD#", false, false},
		"far away":         {"#@.........S.oD#", false, false},
	} {
		g := level(t, strings.Repeat("#", len(c.row)), c.row, strings.Repeat("#", len(c.row)))
		g.Step(Input{Hood: c.hood})
		if got := g.Shades[0].Mood == Hunting; got != c.want {
			t.Errorf("%s: noticed %v", name, got)
		}
	}
	g := level(t, "############", "#@....S...oD", "############")
	for g.Down == 0 && g.Ticks < 600 {
		g.Step(Input{})
	}
	if g.Falls != 1 || !slices.Contains(g.Events, Caught) {
		t.Fatalf("the shade did not come: %+v", g.Shades)
	}
	for range caught {
		g.Step(Input{X: 1})
	}
	if g.Keeper != g.start || g.Down != 0 || g.Oil != FullOil {
		t.Errorf("the level did not start again: %v", g.Keeper)
	}
}

func TestFieldGateAndClone(t *testing.T) {
	g := level(t, "######", "#@.oD#", "######")
	start, gate := g.Keeper.cell(), g.index(g.Gate.cell())
	g.field(start)
	if g.reached[gate] != -1 {
		t.Fatal("gate should block the route")
	}
	clone := g.Clone()
	clone.Flies = nil
	clone.field(start)
	if clone.reached[gate] != 3 || g.reached[gate] != -1 {
		t.Fatal("clone changed original field")
	}
	g.Flies = nil
	g.field(start)
	if g.reached[gate] != 3 {
		t.Fatal("stale field after last pickup")
	}
	g.reset()
	g.field(start)
	if g.reached[gate] != -1 || clone.reached[gate] != 3 {
		t.Fatal("gate did not close independently")
	}
}
