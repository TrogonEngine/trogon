package map2d

import "testing"

func TestComparison(t *testing.T) {
	st := build(t, player, floor)
	base := Route{{6, 0}}
	for _, bad := range []Route{nil, {{MaxTicks + 1, 0}}, {{1, Left | Right}}} {
		if _, err := NewComparison(st, base, bad, 1); err == nil {
			t.Fatal("invalid route accepted", bad)
		}
	}
	check := func(edit Route, interval uint64) *Comparison {
		c, err := NewComparison(st, base, edit, interval)
		if err != nil {
			t.Fatal(err)
		}
		edit[0].Input = Left
		for !c.Done() {
			if err := c.Step(); err != nil {
				t.Fatal(err)
			}
		}
		count := len(c.Frames)
		if err := c.Step(); err != nil || len(c.Frames) != count || c.worlds[0] != nil || c.worlds[1] != nil {
			t.Fatal("retained live comparison")
		}
		return c
	}
	same := check(Route{{6, 0}}, 2)
	if same.First != 0 || len(same.Frames) != 3 || same.Frames[1].Tick != 4 {
		t.Fatal(same)
	}
	// Jump on the first tick, before any floor contact, has no effect.
	ignored := check(Route{{1, Jump}, {5, 0}}, 0)
	if ignored.First != 1 || ignored.FirstState != 0 || len(ignored.Frames) != 2 {
		t.Fatal(ignored)
	}
	end := check(Route{{4, 0}}, 1)
	if end.First != 4 || end.Frames[3].InputChanged || !end.Frames[4].Edited.Ended || end.FirstBody != 0 {
		t.Fatal(end)
	}
	sparse := check(Route{{3, 0}, {3, Left}}, 0)
	if sparse.First != 4 || sparse.FirstState != 4 || len(sparse.Frames) != 2 || sparse.Frames[0].Tick != 4 {
		t.Fatal(sparse)
	}
	invalid, err := NewComparison(build(t, floor), base, base, 0)
	if err != nil || invalid.Step() == nil || !invalid.Done() {
		t.Fatal("invalid map", err)
	}
}
