package actors_test

import (
	"bytes"
	"maps"
	"math"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/content/mods/gameplay/actors"
	"github.com/trogonengine/trogon/content/mods/gameplay/quests"
	"github.com/trogonengine/trogon/content/mods/manager"
	"github.com/trogonengine/trogon/content/mods/records"
	nav "github.com/trogonengine/trogon/simulation/navigation"
)

func tower(t *testing.T) (manager.Options, actors.World) {
	t.Helper()
	o, lower := scene(t)
	upper := actors.Plane{Grid: lower.Grid, Origin: nav.Point{X: 10.25, Z: -4.25}, Y: 3}
	w := actors.World{Planes: []actors.Plane{lower, upper}}
	maps.Copy(o.Content.Schema, actors.Schema())
	b := o.Content.Base
	b[1].Fields["x"], b[1].Fields["y"], b[1].Fields["z"] = 18.25, 3, -.25
	o.Content.Base = []records.Record{b[0], b[1], b[3],
		{ID: "@game:in", Kind: "location", Fields: map[string]any{"name": "Lobby", "x": -2.25, "y": 0, "z": 0, "radius": .25}},
		{ID: "@game:out", Kind: "location", Fields: map[string]any{"name": "Balcony", "x": 11.5, "y": 3, "z": -.25, "radius": .25}},
		{ID: "@game:stair", Kind: "door", Fields: map[string]any{"from": "@game:in", "to": "@game:out"}},
	}
	o.ValidateContent = w.Validate
	return o, w
}

func worldSim(t *testing.T, o manager.Options, w actors.World) *actors.Simulation {
	t.Helper()
	m, err := manager.Open(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })
	s, err := w.New(m)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func restored(t *testing.T, o manager.Options, w actors.World, s *actors.Simulation) *actors.Simulation {
	t.Helper()
	data, err := s.Save()
	if err != nil {
		t.Fatal(err)
	}
	w.Planes = slices.Clone(w.Planes)
	slices.Reverse(w.Planes)
	result := worldSim(t, o, w)
	if err := result.Restore(data); err != nil || hash(s) != hash(result) {
		t.Fatalf("failed to restore: %v, %s", err, data)
	}
	return result
}

func TestMultiFloorRoundTrip(t *testing.T) {
	o, w := tower(t)
	s := worldSim(t, o, w)
	other := restored(t, o, w, s)
	start := s.At(0)
	crossings, arrivals := 0, 0
	for tick := range 1500 {
		events := step(t, s)
		if got := step(t, other); !slices.Equal(events, got) || hash(s) != hash(other) {
			t.Fatalf("diverged at tick %d", tick)
		}
		v := s.At(0)
		plane := w.Planes[0]
		if v.Y == 3 {
			plane = w.Planes[1]
		}
		if !plane.Grid.Open((nav.Point{X: v.X - plane.Origin.X, Z: v.Z - plane.Origin.Z}).Cell()) {
			t.Fatalf("walked through wall %+v", v)
		}
		if start.Y != v.Y {
			crossings++
			if len(events) != 0 || (v.Y == 3 && (v.X != 11.5 || v.Z != -.25)) || (v.Y == 0 && (v.X != -2.25 || v.Z != 0)) {
				t.Fatalf("bad crossing %+v %v", v, events)
			}
			other = restored(t, o, w, s)
		}
		start = v
		for _, e := range events {
			if e.Stop != arrivals || e.Location != []string{"@game:r", "@game:l"}[arrivals] || e.NPC != "@game:a" {
				t.Fatalf("unexpected arrival %+v", e)
			}
			arrivals++
		}
		if arrivals == 2 {
			break
		}
	}
	if crossings != 2 || arrivals != 2 {
		t.Fatal(crossings, arrivals, s.At(0))
	}
}

func TestDoorOccupancyAndExchange(t *testing.T) {
	o, w := tower(t)
	a := o.Content.Base[2]
	a.Fields["home"], a.Fields["patrol"] = "@game:in", []string{"@game:out"}
	b := a
	b.Fields = maps.Clone(a.Fields)
	b.ID, b.Fields["home"], b.Fields["patrol"] = "@game:b", "@game:out", []string{"@game:in"}
	o.Content.Base = append(o.Content.Base, b)
	s := worldSim(t, o, w)
	if err := s.Hold("@game:b", true); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		step(t, s)
	}
	if v := s.At(0); v.Y != 0 || !v.Stuck {
		t.Fatalf("landed on a held NPC %+v", v)
	}
	s = restored(t, o, w, s)
	if err := s.Hold("@game:b", false); err != nil {
		t.Fatal(err)
	}
	if got := step(t, s); len(got) != 0 || s.At(0).Y != 3 || s.At(1).Y != 0 {
		t.Fatalf("failed exchange %+v %+v %v", s.At(0), s.At(1), got)
	}
	if got := step(t, s); len(got) != 2 || got[0].NPC != "@game:a" || got[1].NPC != "@game:b" {
		t.Fatalf("arrivals after exchange %v", got)
	}
}

// openFloors starts a crowd on two empty floors joined by one door.
func openFloors(t *testing.T, base ...records.Record) *actors.Simulation {
	t.Helper()
	grid, err := nav.Bake(32, 32, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	origin := nav.Point{X: -16, Z: -16}
	w := actors.World{Planes: []actors.Plane{{Grid: grid, Origin: origin}, {Grid: grid, Origin: origin, Y: 3}}}
	schema := quests.Schema()
	maps.Copy(schema["npc"], actors.Fields())
	maps.Copy(schema, actors.Schema())
	base = append(base, place("@game:in", 1, 0, 2), place("@game:out", 1, 3, 2),
		records.Record{ID: "@game:stair", Kind: "door", Fields: map[string]any{"from": "@game:in", "to": "@game:out"}})
	return worldSim(t, manager.Options{
		Dir: t.TempDir(), Content: &records.Definition{Schema: schema, Base: base}, ValidateContent: w.Validate,
	}, w)
}

func place(id string, x, y, z float64) records.Record {
	return records.Record{ID: id, Kind: "location", Fields: map[string]any{"name": "Place", "x": x, "y": y, "z": z, "radius": .5}}
}

func walker(id, home, stop string, extra map[string]any) records.Record {
	f := map[string]any{"name": id, "greeting": "Hi", "thanks": "Bye", "home": home, "patrol": []string{stop}}
	maps.Copy(f, extra)
	return records.Record{ID: id, Kind: "npc", Fields: f}
}

// Queues on both sides of a door must not lock it, whatever their sizes.
func TestDoorQueuesKeepMoving(t *testing.T) {
	for _, radius := range []float64{.2, .3, .4, .6} {
		for run := range 4 {
			const count = 8
			var base []records.Record
			for i := range count {
				n, x := string(rune('a'+i)), float64(2*i-4)
				from, to, r := "@game:down"+n, "@game:up"+n, .2
				base = append(base, place(from, x, 0, 8), place(to, x, 3, -4))
				if i%2 == 1 {
					from, to, r = to, from, radius
				}
				base = append(base, walker("@game:"+n, from, to, map[string]any{
					"walk_radius": r, "walk_speed": 1 + .25*float64((i*3+run)%8), "pause": .2 * float64((i*5+run*3)%9),
				}))
			}
			s := openFloors(t, base...)
			const ticks = 60 * 240
			last := map[string]int{}
			for tick := range ticks {
				for _, e := range step(t, s) {
					last[e.NPC] = tick
				}
			}
			for i := range count {
				if v := s.At(i); last[v.ID] < ticks/2 {
					t.Errorf("radius %g, run %d: last arrival at tick %d, now %+v", radius, run, last[v.ID], v)
				}
			}
		}
	}
}

// The next guard takes over a post although the last one still stands there.
func TestOccupiedStopCountsAsArrival(t *testing.T) {
	for name, extra := range map[string]map[string]any{
		"off duty": {"shift_start": 0, "shift_end": 720}, "held": {}, "pausing": {"pause": 3600},
	} {
		t.Run(name, func(t *testing.T) {
			s := openFloors(t, place("@game:h1", 0, 0, 0), place("@game:h2", 0, 0, 6), place("@game:post", 8, 0, 3),
				walker("@game:first", "@game:h1", "@game:post", extra), walker("@game:second", "@game:h2", "@game:post", nil))
			if err := s.Hold("@game:second", true); err != nil {
				t.Fatal(err)
			}
			for range 1000 {
				if len(step(t, s)) > 0 {
					break
				}
			}
			if name == "held" {
				if err := s.Hold("@game:first", true); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.SetMinute(720); err != nil {
				t.Fatal(err)
			}
			if err := s.Hold("@game:second", false); err != nil {
				t.Fatal(err)
			}
			first, _ := s.Lookup("@game:first")
			stops := 0
			for range 60 * 60 {
				for _, e := range step(t, s) {
					stops++
					if v, _ := s.Lookup(e.NPC); e.Location == "@game:post" && math.Hypot(v.X-8, v.Z-3) > .5 {
						t.Fatalf("arrived too far away: %+v", v)
					}
				}
			}
			after, _ := s.Lookup("@game:first")
			if stops < 5 || after.X != first.X || after.Z != first.Z {
				t.Fatalf("%d arrivals, first %+v", stops, after)
			}
		})
	}
}

func TestInvalidDoorsAndWindows(t *testing.T) {
	for name, edit := range map[string]func([]records.Record){
		"one way without return": func(b []records.Record) { b[5].Fields["one_way"] = true },
		"closed":                 func(b []records.Record) { b[5].Fields["disabled"] = true },
		"wall":                   func(b []records.Record) { b[3].Fields["x"] = 0 },
		"same floor":             func(b []records.Record) { b[5].Fields["to"] = "@game:l" },
		"no plane":               func(b []records.Record) { b[4].Fields["y"] = 4 },
		"half shift":             func(b []records.Record) { b[2].Fields["shift_end"] = 10 },
		"fraction":               func(b []records.Record) { b[2].Fields["shift_start"], b[2].Fields["shift_end"] = 10.5, 15 },
	} {
		t.Run(name, func(t *testing.T) {
			o, _ := tower(t)
			edit(o.Content.Base)
			if _, err := manager.Base(o); err == nil {
				t.Fatal("accepted invalid configuration")
			}
		})
	}
	o, w := tower(t)
	w.Planes[1].Y = 0
	o.ValidateContent = w.Validate
	if _, err := manager.Base(o); err == nil {
		t.Fatal("duplicate planes")
	}
}

func TestDailyPatrolAndHold(t *testing.T) {
	o, w := tower(t)
	o.Content.Base[2].Fields["shift_start"], o.Content.Base[2].Fields["shift_end"] = 1320, 360
	s := worldSim(t, o, w)
	if s.Minute() != 0 || !s.At(0).OnDuty {
		t.Fatal("overnight shift absent")
	}
	for _, v := range []struct {
		minute int
		active bool
	}{{359, true}, {360, false}, {1319, false}, {1320, true}, {1439, true}, {0, true}} {
		if err := s.SetMinute(v.minute); err != nil || s.At(0).OnDuty != v.active {
			t.Fatal(v.minute, err)
		}
	}
	before := hash(s)
	if s.SetMinute(1440) == nil || s.SetMinute(-1) == nil || hash(s) != before {
		t.Fatal("invalid time accepted")
	}
	if err := s.SetMinute(360); err != nil {
		t.Fatal(err)
	}
	if hash(s) == before {
		t.Fatal("clock missing from hash")
	}
	for range 100 {
		step(t, s)
	}
	if s.At(0).X != -4 || s.At(0).Held {
		t.Fatal(s.At(0))
	}
	if err := s.Hold("@game:a", true); err != nil {
		t.Fatal(err)
	}
	if err := s.SetMinute(1320); err != nil {
		t.Fatal(err)
	}
	for range 20 {
		step(t, s)
	}
	s = restored(t, o, w, s)
	if s.Minute() != 1320 || !s.At(0).OnDuty || !s.At(0).Held || s.At(0).X != -4 {
		t.Fatal(s.At(0))
	}
	if err := s.Hold("@game:a", false); err != nil {
		t.Fatal(err)
	}
	for range 700 {
		if len(step(t, s)) != 0 {
			break
		}
	}
	if s.At(0).Wait == 0 {
		t.Fatal("never arrived", s.At(0))
	}
	if err := s.SetMinute(361); err != nil {
		t.Fatal(err)
	}
	before = hash(s)
	for range 20 {
		step(t, s)
	}
	if hash(s) != before {
		t.Fatal("off-duty clock consumed pause")
	}
}

func TestPursuitInterruptionAndReplay(t *testing.T) {
	o, w := tower(t)
	o.Content.Base[2].Fields["shift_start"], o.Content.Base[2].Fields["shift_end"] = 60, 120
	s := worldSim(t, o, w)
	if err := s.SetMinute(60); err != nil {
		t.Fatal(err)
	}
	for range 25 {
		step(t, s)
	}
	v := s.At(0)
	before := hash(s)
	if s.Pursue(v.ID, 0, 0, 0) == nil || s.Pursue(v.ID, 11.5, 3, -.25) == nil || s.Pursue(v.ID, math.NaN(), 0, 0) == nil || hash(s) != before {
		t.Fatal("invalid target accepted")
	}
	if err := s.Pursue(v.ID, 4, 0, 0); err != nil {
		t.Fatal(err)
	}
	for range 70 {
		if len(step(t, s)) != 0 {
			t.Fatal("arrival on detour")
		}
	}
	if err := s.SetMinute(120); err != nil {
		t.Fatal(err)
	}
	before = hash(s)
	for range 20 {
		step(t, s)
	}
	if hash(s) != before || s.At(0).OnDuty || !s.At(0).Pursuing {
		t.Fatal("shift ignored")
	}
	if err := s.SetMinute(119); err != nil {
		t.Fatal(err)
	}
	other := restored(t, o, w, s)
	for tick := range 600 {
		if err := s.Pursue(v.ID, 4, 0, 0); err != nil {
			t.Fatal(err)
		}
		if len(step(t, s))+len(step(t, other)) > 0 || hash(s) != hash(other) {
			t.Fatal("chase replay", tick)
		}
	}
	if s.At(0).X < 3.9 || s.At(0).Y != 0 {
		t.Fatal("did not reach target", s.At(0))
	}
	s = restored(t, o, w, s)
	if err := s.ResumePatrol(v.ID); err != nil {
		t.Fatal(err)
	}
	for range 80 {
		step(t, s)
	}
	if !s.At(0).Returning || s.At(0).Pursuing {
		t.Fatal("missing return")
	}
	other = restored(t, o, w, s)
	for tick := range 1500 {
		if err := s.ResumePatrol(v.ID); err != nil {
			t.Fatal(err)
		}
		ev := step(t, s)
		if !slices.Equal(ev, step(t, other)) || hash(s) != hash(other) {
			t.Fatal("return replay", tick)
		}
		if len(ev) > 0 {
			if ev[0].Location != "@game:r" || s.At(0).Returning || s.At(0).Y != 3 {
				t.Fatal(ev)
			}
			return
		}
	}
	t.Fatal("never rejoined", s.At(0))
}

func TestRejectBadTravelSnapshot(t *testing.T) {
	o, w := tower(t)
	s := worldSim(t, o, w)
	if err := s.Pursue("@game:a", 4, 0, 0); err != nil {
		t.Fatal(err)
	}
	data, err := s.Save()
	if err != nil {
		t.Fatal(err)
	}
	for range 10 {
		step(t, s)
	}
	before := hash(s)
	for k, v := range map[string]string{
		`"Minute":0`: `"Minute":1440`, `"Y":0`: `"Y":3`, `"Segment":0`: `"Segment":10`,
		`"Mode":"pursuit"`: `"Mode":"return"`, `"ResumeNext":0`: `"ResumeNext":99`,
		`"Target":{"X":9`: `"Target":{"X":5`,
	} {
		bad := bytes.Replace(data, []byte(k), []byte(v), 1)
		if bytes.Equal(bad, data) || s.Restore(bad) == nil || hash(s) != before {
			t.Fatalf("bad restore %s", bad)
		}
	}
}
