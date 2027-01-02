package core_test

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	"uuid"
)

func draws(r core.Rand, n int) []uint64 {
	out := make([]uint64, n)
	for i := range out {
		out[i] = r.Uint64()
	}
	return out
}

func equal(a, b []uint64) bool {
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return len(a) == len(b)
}

// TestRandKeys: the same key gives the same numbers, and changing any part
// of the key gives different ones.
func TestRandKeys(t *testing.T) {
	e := uuid.UUID{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	base := draws(core.NewRand(42, 7, core.SystemKey("ai.think"), e), 8)
	if !equal(base, draws(core.NewRand(42, 7, core.SystemKey("ai.think"), e), 8)) {
		t.Fatal("the same key gave different numbers")
	}
	e2 := e
	e2[15] ^= 1
	e3 := e
	e3[0] ^= 1
	for name, r := range map[string]core.Rand{
		"seed":        core.NewRand(43, 7, core.SystemKey("ai.think"), e),
		"tick":        core.NewRand(42, 8, core.SystemKey("ai.think"), e),
		"system":      core.NewRand(42, 7, core.SystemKey("ai.move"), e),
		"entity low":  core.NewRand(42, 7, core.SystemKey("ai.think"), e2),
		"entity high": core.NewRand(42, 7, core.SystemKey("ai.think"), e3),
		"no entity":   core.NewRand(42, 7, core.SystemKey("ai.think"), uuid.UUID{}),
	} {
		got := draws(r, 8)
		same := 0
		for i := range got {
			if got[i] == base[i] {
				same++
			}
		}
		if same > 0 {
			t.Errorf("changing the %s left %d of 8 numbers equal", name, same)
		}
	}
}

// TestRandStream pins the first numbers of one key, so a change to the
// derivation, which would change every recorded run, fails a test.
func TestRandStream(t *testing.T) {
	r := core.NewRand(1, 2, core.SystemKey("test.system"), uuid.UUID{0xff})
	got := draws(r, 3)
	want := []uint64{0x6add0941fec08fe9, 0x21f970aaccb11600, 0x4ef8fbd9131c87a0}
	if !equal(got, want) {
		t.Errorf("stream %#x, want %#x", got, want)
	}
}

func TestRandRanges(t *testing.T) {
	r := core.NewRand(9, 9, 9, uuid.UUID{})
	counts := make([]int, 6)
	for range 60_000 {
		n := r.IntN(6)
		if n < 0 || n >= 6 {
			t.Fatalf("IntN(6) = %d", n)
		}
		counts[n]++
		if f := r.Float64(); f < 0 || f >= 1 {
			t.Fatalf("Float64 = %v", f)
		}
		if f := r.Float32(); f < 0 || f >= 1 {
			t.Fatalf("Float32 = %v", f)
		}
		if v := r.Range(-2, 3); v < -2 || v >= 3 {
			t.Fatalf("Range = %v", v)
		}
	}
	for i, c := range counts {
		if c < 9_000 || c > 11_000 {
			t.Errorf("face %d came up %d times in 60000", i, c)
		}
	}
}

func TestRandDoesNotAllocate(t *testing.T) {
	e := uuid.UUID{7}
	if n := testing.AllocsPerRun(1000, func() {
		r := core.NewRand(1, 2, 3, e)
		_ = r.IntN(10) + int(r.Float64())
	}); n != 0 {
		t.Errorf("NewRand and draws allocate %v times", n)
	}
}

// TestWorldRandFollowsTheSystemName: the generator a system gets depends on
// its name and the tick, not on where the schedule puts it.
func TestWorldRandFollowsTheSystemName(t *testing.T) {
	run := func(names ...string) map[string]uint64 {
		got := map[string]uint64{}
		var regs []reg
		var app *core.App
		var w *core.World
		for _, n := range names {
			regs = append(regs, in(core.FixedUpdate, n, run(func(c *core.SystemCtx) {
				if c.Key() != core.SystemKey(c.System()) {
					t.Errorf("%s: Key %x, want SystemKey of its name", c.System(), c.Key())
				}
				r := w.Rand(c, uuid.UUID{1})
				got[c.System()] = r.Uint64()
			})))
		}
		app = start(t, regs)
		var err error
		if w, err = app.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay, Seed: 5}); err != nil {
			t.Fatal(err)
		}
		app.Clock().RequestTicks(1)
		if err := app.Frame(0); err != nil {
			t.Fatal(err)
		}
		return got
	}
	a := run("z.last", "a.first", "m.mid")
	b := run("a.first", "m.mid")
	if a["a.first"] != b["a.first"] || a["m.mid"] != b["m.mid"] || a["a.first"] == a["m.mid"] {
		t.Errorf("draws %v and %v: want each system's number independent of the others", a, b)
	}
}
