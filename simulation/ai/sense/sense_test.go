package sense_test

import (
	"errors"
	"math"
	"slices"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/exact/exacttest"
	"github.com/trogonengine/trogon/simulation/ai/sense"
)

// wall is an endless wall at x = at with a gap where |z| < gap. It counts the
// rays.
type wall struct {
	at, gap float32
	rays    int
}

func (w *wall) RayCast(o, d mgl32.Vec3, far float32, mask uint32) (physics.Hit, bool) {
	w.rays++
	if mask != 2 || d[0] == 0 {
		return physics.Hit{}, false
	}
	k := (w.at - o[0]) / d[0]
	z := o[2] + float32(d[2]*k)
	return physics.Hit{}, k > 0 && k < 1 && (z <= -w.gap || z >= w.gap)
}

var (
	me   = uuid.UUID{1}
	foe  = uuid.UUID{2}
	eyes = sense.Eyes{Range: 20, Angle: math.Pi / 2, Near: 1.5, Notice: 3, Forget: 5, Walls: 2}
)

func see(t testing.TB, eyes sense.Eyes) *sense.Sight {
	t.Helper()
	s, err := sense.NewSight(eyes)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestCone(t *testing.T) {
	for _, tt := range []struct {
		name string
		at   mgl32.Vec3
		want bool
	}{
		{"ahead", mgl32.Vec3{0, 0, -10}, true},
		{"too far", mgl32.Vec3{0, 0, -21}, false},
		{"at 40 degrees", mgl32.Vec3{6.4, 0, -7.7}, true},
		{"at 50 degrees", mgl32.Vec3{7.7, 0, -6.4}, false},
		{"high up", mgl32.Vec3{0, 9, -5}, false},
		{"behind", mgl32.Vec3{0, 0, 5}, false},
		{"close behind", mgl32.Vec3{0, 0, 1}, true},
	} {
		s := see(t, eyes)
		w := []sense.Watcher{{ID: me, Forward: mgl32.Vec3{0, 0, -3}}}
		if err := s.Step(1, &wall{at: 50}, w, []sense.Target{{me, mgl32.Vec3{}}, {foe, tt.at}}); err != nil {
			t.Fatal(err)
		}
		if got := len(w[0].Seen) == 1; got != tt.want {
			t.Errorf("%s: seen %t", tt.name, got)
		}
	}
	all := eyes
	all.Angle = 2 * math.Pi
	s := see(t, all)
	for i := range 360 {
		w := []sense.Watcher{{ID: me, Forward: mgl32.Vec3{.3, .1, -.7}}}
		a := float64(i) * math.Pi / 180
		if s.Step(1, &wall{at: 50}, w, []sense.Target{{foe, mgl32.Vec3{float32(9 * math.Cos(a)), 0, float32(9 * math.Sin(a))}}}); len(w[0].Seen) != 1 {
			t.Errorf("a full circle has a blind spot at %d degrees", i)
		}
	}
}

// A target walks past a gap in a wall: it is noticed after a while, then
// remembered where it was seen last, then forgotten.
func TestNoticeLoseForget(t *testing.T) {
	s, space := see(t, eyes), &wall{at: 5, gap: 2}
	w := []sense.Watcher{{ID: me, Forward: mgl32.Vec3{1, 0, 0}}}
	noticed, lost, gone := 0, 0, 0
	var last sense.Sighting
	for now := range 40 {
		z := float32(now) - 10 // in sight for |z| < 4, at 10 m
		if err := s.Step(uint64(now), space, w, []sense.Target{{foe, mgl32.Vec3{10, 0, z}}}); err != nil {
			t.Fatal(err)
		}
		m, ok := w[0].Noticed()
		switch {
		case ok && noticed == 0:
			noticed = now
		case ok && !m.Visible && lost == 0:
			lost, last = now, m
		case !ok && lost != 0 && gone == 0:
			gone = now
		}
	}
	// In sight from tick 7 to 13.
	if noticed != 10 || lost != 14 || gone != 19 || last.Last != 13 || last.Since != 7 || last.At != (mgl32.Vec3{10, 0, 3}) {
		t.Errorf("noticed at %d, lost at %d, gone at %d, last %+v", noticed, lost, gone, last)
	}
	// A glimpse leaves nothing.
	w[0].Seen = nil
	s.Step(100, space, w, []sense.Target{{foe, mgl32.Vec3{10, 0, 0}}})
	s.Step(101, space, w, []sense.Target{{foe, mgl32.Vec3{10, 0, 9}}})
	if len(w[0].Seen) != 0 {
		t.Errorf("a glimpse was remembered: %+v", w[0].Seen)
	}
	// So does a target that is not there any more.
	for now := range uint64(4) {
		s.Step(200+now, space, w, []sense.Target{{foe, mgl32.Vec3{10, 0, 0}}})
	}
	s.Step(204, space, w, nil)
	if m, ok := w[0].Noticed(); !ok || m.Visible {
		t.Errorf("a target that vanished: %+v, %t", m, ok)
	}
}

func TestNoticedPrefers(t *testing.T) {
	w := sense.Watcher{Seen: []sense.Sighting{
		{Target: uuid.UUID{1}, Noticed: true, Last: 5, At: mgl32.Vec3{1}},
		{Target: uuid.UUID{2}, Noticed: true, Visible: true, Last: 9, At: mgl32.Vec3{8}},
		{Target: uuid.UUID{3}, Noticed: true, Visible: true, Last: 9, At: mgl32.Vec3{4}},
		{Target: uuid.UUID{4}, Visible: true, Last: 9, At: mgl32.Vec3{2}},
	}}
	if m, _ := w.Noticed(); m.Target != (uuid.UUID{3}) {
		t.Errorf("got target %v", m.Target)
	}
}

func crowd(n int) []sense.Watcher {
	w := make([]sense.Watcher, n)
	for i := range w {
		w[i] = sense.Watcher{ID: uuid.UUID{9, byte(i >> 8), byte(i)}, Eye: mgl32.Vec3{0, 0, float32(i%7) - 3}, Forward: mgl32.Vec3{1, 0, 0}}
	}
	return w
}

// A few rays a tick reach every watcher in turn, and no tick casts more.
func TestSightBudget(t *testing.T) {
	s, space, w := see(t, eyes), &wall{at: 50}, crowd(100)
	s.Rays = 8
	for now := range uint64(13) {
		before := space.rays
		if err := s.Step(now, space, w, []sense.Target{{foe, mgl32.Vec3{10, 0, 0}}}); err != nil {
			t.Fatal(err)
		}
		if n := space.rays - before; n != 8 {
			t.Fatalf("tick %d cast %d rays", now, n)
		}
	}
	for i := range w {
		if len(w[i].Seen) != 1 || !w[i].Seen[0].Visible {
			t.Fatalf("watcher %d saw nothing after a full round", i)
		}
	}
	// A wall that closes is found out within a round too.
	space.at = 5
	for now := range uint64(13) {
		s.Step(13+now, space, w, []sense.Target{{foe, mgl32.Vec3{10, 0, 0}}})
	}
	for i := range w {
		if m, _ := w[i].Noticed(); m.Visible {
			t.Fatalf("watcher %d still sees through the wall", i)
		}
	}
}

func TestOrderIsChecked(t *testing.T) {
	s, w := see(t, eyes), crowd(3)
	slices.Reverse(w)
	if err := s.Step(1, &wall{}, w, nil); err == nil {
		t.Error("watchers out of order were accepted")
	}
	if _, err := sense.NewSight(sense.Eyes{Angle: 7}); err == nil {
		t.Error("an angle above a full turn was accepted")
	}
	if _, err := sense.NewHearing(sense.Ears{Through: 2}); err == nil {
		t.Error("walls that amplify were accepted")
	}
}

func ears(t testing.TB) *sense.Hearing {
	t.Helper()
	h, err := sense.NewHearing(sense.Ears{Walls: 2, Through: .5})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestHearing(t *testing.T) {
	at := func(x float32) mgl32.Vec3 { return mgl32.Vec3{x} }
	for _, tt := range []struct {
		name   string
		sounds []sense.Sound
		want   float64 // strength
		tick   uint64
	}{
		{"in the open", []sense.Sound{{foe, at(-5), 20, 1}}, .75, 1},
		{"out of range", []sense.Sound{{foe, at(-20), 20, 1}}, 0, 0},
		{"through a wall", []sense.Sound{{foe, at(6), 24, 1}}, .5, 1},
		{"lost in a wall", []sense.Sound{{foe, at(8), 16, 1}}, 0, 0},
		{"its own", []sense.Sound{{me, at(0), 20, 1}}, 0, 0},
		{"the strongest of a tick", []sense.Sound{{foe, at(-5), 20, 1}, {foe, at(-10), 20, 1}}, .75, 1},
		{"the last one", []sense.Sound{{foe, at(-5), 20, 1}, {foe, at(-10), 20, 2}}, .5, 2},
	} {
		h, l := ears(t), []sense.Listener{{ID: me}}
		for _, s := range tt.sounds {
			if !h.Emit(s) {
				t.Fatal("not queued")
			}
		}
		if err := h.Step(&wall{at: 5}, l); err != nil {
			t.Fatal(err)
		}
		if n := l[0].Heard; n.Strength != tt.want || n.Tick != tt.tick || len(h.Queue) != 0 {
			t.Errorf("%s: heard %+v", tt.name, n)
		}
	}
	h := ears(t)
	for range sense.MaxSounds {
		h.Emit(sense.Sound{Carry: 1})
	}
	if h.Emit(sense.Sound{Carry: 1}) || ears(t).Emit(sense.Sound{}) {
		t.Error("queued a sound too many, or a silent one")
	}
}

// ground is a floor at height 0. With a hatch there is only that instead: a
// collider that every ray meets half a metre before it ends.
type ground struct{ hatch uuid.UUID }

func (g ground) RayCast(o, d mgl32.Vec3, far float32, _ uint32) (physics.Hit, bool) {
	if g.hatch != (uuid.UUID{}) {
		return physics.Hit{Entity: g.hatch, Normal: d.Normalize().Mul(-1), Distance: far - .5}, true
	}
	k := -o[1] / d[1] // rays that end on the floor meet it, give or take rounding
	return physics.Hit{Entity: uuid.UUID{8}, Normal: mgl32.Vec3{0, 1, 0}, Distance: far * min(k, 1)}, k > 0 && k <= 1.001
}

// The floor under a thing does not hide it, and nor does its own collider.
func TestThingsAreNoWalls(t *testing.T) {
	for _, tt := range []struct {
		name  string
		space ground
		at    mgl32.Vec3
		open  bool
	}{
		{"on the floor", ground{}, mgl32.Vec3{3, 0, 1}, true},
		{"a hair under it", ground{}, mgl32.Vec3{3, -.004, 1}, true},
		{"below it", ground{}, mgl32.Vec3{3, -.5, 1}, false},
		{"in its own collider", ground{foe}, mgl32.Vec3{3, 0, 1}, true},
		{"in another collider", ground{uuid.UUID{8}}, mgl32.Vec3{3, 0, 1}, false},
	} {
		h, s := ears(t), see(t, eyes)
		eye := mgl32.Vec3{0, 1.6, 0}
		h.Emit(sense.Sound{foe, tt.at, 20, 1})
		l, w := []sense.Listener{{ID: me, At: eye}}, []sense.Watcher{{ID: me, Eye: eye, Forward: mgl32.Vec3{1}}}
		if err := errors.Join(h.Step(tt.space, l), s.Step(1, tt.space, w, []sense.Target{{foe, tt.at}})); err != nil {
			t.Fatal(err)
		}
		if clear := l[0].Heard.Strength > .8; clear != tt.open {
			t.Errorf("%s: heard at %v", tt.name, l[0].Heard.Strength)
		}
		if seen := len(w[0].Seen) == 1; seen != tt.open {
			t.Errorf("%s: seen %t", tt.name, seen)
		}
	}
}

// Two sounds and 50 listeners take 100 rays: 13 ticks at 8 rays.
func TestHearingBudget(t *testing.T) {
	h, space := ears(t), &wall{at: 50}
	h.Rays = 8
	l := make([]sense.Listener, 50)
	for i := range l {
		l[i].ID = uuid.UUID{9, byte(i)}
	}
	h.Emit(sense.Sound{foe, mgl32.Vec3{5}, 20, 1})
	h.Emit(sense.Sound{foe, mgl32.Vec3{10}, 20, 2})
	ticks := 0
	for ; len(h.Queue) > 0 && ticks < 99; ticks++ {
		before := space.rays
		h.Step(space, l)
		if space.rays-before > 8 {
			t.Fatalf("tick %d cast %d rays", ticks, space.rays-before)
		}
	}
	if ticks != 13 {
		t.Errorf("took %d ticks", ticks)
	}
	for i := range l {
		if l[i].Heard.Tick != 2 {
			t.Fatalf("listener %d missed the second sound", i)
		}
	}
}

func TestSoundOf(t *testing.T) {
	c := audio.Command{Tick: 7, Kind: audio.Play, Sound: audio.Sound{Entity: foe, Spatial: true, Gain: .5, Far: 30, Pose: audio.Pose{Position: [3]float32{1, 2, 3}}}}
	if s, ok := sense.SoundOf(c); !ok || s != (sense.Sound{foe, mgl32.Vec3{1, 2, 3}, 15, 7}) {
		t.Errorf("got %+v, %t", s, ok)
	}
	c.Sound.Spatial = false
	if _, ok := sense.SoundOf(c); ok {
		t.Error("music was heard")
	}
}

func hash(w []sense.Watcher, s *sense.Sight) uint64 {
	h := core.NewStateHasher(uint64(s.Next))
	for i := range w {
		w[i].Hash(&h)
	}
	return h.Sum64()
}

// A copy of the watchers and Next is a checkpoint.
func TestRollback(t *testing.T) {
	s, space, w := see(t, eyes), &wall{at: 5, gap: 1}, crowd(40)
	s.Rays = 7
	targets := []sense.Target{{foe, mgl32.Vec3{}}, {uuid.UUID{3}, mgl32.Vec3{}}}
	step := func(now uint64) {
		targets[0].At, targets[1].At = mgl32.Vec3{10, 0, float32(now%20) - 10}, mgl32.Vec3{8, 0, 6 - float32(now%13)}
		if err := s.Step(now, space, w, targets); err != nil {
			t.Fatal(err)
		}
	}
	for now := range uint64(50) {
		step(now)
	}
	saved, next := make([]sense.Watcher, len(w)), s.Next
	for i := range w {
		saved[i].CopyFrom(&w[i])
	}
	for now := range uint64(30) {
		step(50 + now)
	}
	want := hash(w, s)
	for i := range w {
		w[i].CopyFrom(&saved[i])
	}
	s.Next = next
	for now := range uint64(30) {
		step(50 + now)
	}
	if hash(w, s) != want {
		t.Error("the same ticks from a checkpoint ended differently")
	}
}

func TestAllocatesNothing(t *testing.T) {
	s, h, space, w := see(t, eyes), ears(t), &wall{at: 5, gap: 1}, crowd(40)
	l := []sense.Listener{{ID: me}}
	targets := []sense.Target{{foe, mgl32.Vec3{}}}
	now := uint64(0)
	step := func() {
		targets[0].At = mgl32.Vec3{10, 0, float32(now%20) - 10}
		s.Step(now, space, w, targets)
		h.Emit(sense.Sound{Source: foe, At: targets[0].At, Carry: 30, Tick: now})
		h.Step(space, l)
		now++
	}
	for range 60 {
		step()
	}
	if n := testing.AllocsPerRun(100, step); n != 0 {
		t.Errorf("a tick allocates %v times", n)
	}
}

func TestSameOnEveryProcessor(t *testing.T) { exacttest.Check(t, []string{"."}) }

// Start at the last pair and run out of rays just after wrapping. Other
// pairs still track motion, loss and disappearance in the same tick.
func TestSightRefreshAcrossWrap(t *testing.T) {
	cfg := eyes
	cfg.Notice, cfg.Forget = 0, 1
	s, w, space := see(t, cfg), crowd(200), &wall{at: 50}
	targets := make([]sense.Target, 5)
	for i := range targets {
		targets[i] = sense.Target{ID: uuid.UUID{2, byte(i)}, At: mgl32.Vec3{10}}
	}
	s.Rays = len(w) * len(targets)
	if err := s.Step(1, space, w, targets); err != nil {
		t.Fatal(err)
	}

	space.at, space.rays = 5, 0
	s.Next, s.Rays = s.Rays-1, 2
	targets[1].ID[2] = 1   // replace a target
	targets[2].At[0] = -10 // leave the cone
	targets[3].At[0] = 12  // move in the cone
	if err := s.Step(2, space, w, targets); err != nil {
		t.Fatal(err)
	}
	if space.rays != 2 || s.Next != 1 {
		t.Fatalf("got %d rays, next pair %d", space.rays, s.Next)
	}
	for i := range w {
		if len(w[i].Seen) != 5 {
			t.Fatalf("watcher %d: %+v", i, w[i].Seen)
		}
		for j, m := range w[i].Seen {
			visible := j == 0 && i != 0 || j == 3 || j == 4 && i != len(w)-1
			last, at := uint64(1), mgl32.Vec3{10}
			if visible {
				last, at = 2, targets[j].At
			}
			if m.Target != (uuid.UUID{2, byte(j)}) || m.Visible != visible || m.Last != last || m.At != at {
				t.Fatalf("watcher %d target %d: %+v", i, j, m)
			}
		}
	}

	// Coming back into range alone cannot restore a lost target. A fresh
	// ray is required. Old memories expire without disturbing ID order.
	targets[2].At[0] = 10
	if err := s.Step(3, space, w, targets); err != nil {
		t.Fatal(err)
	}
	seen := w[100].Seen
	if len(seen) != 3 || seen[0].Target != targets[0].ID || seen[1].Target != targets[3].ID || seen[2].Target != targets[4].ID {
		t.Fatalf("unexpected memories: %+v", seen)
	}
}

func TestHearingRejectsInvalidCursor(t *testing.T) {
	h, l := ears(t), []sense.Listener{{ID: me}}
	h.Next = 1
	if err := h.Step(&wall{}, l); err == nil || h.Next != 1 {
		t.Fatalf("a turn without a sound: err=%v, next=%d", err, h.Next)
	}
	h.Emit(sense.Sound{Source: foe, At: mgl32.Vec3{5}, Carry: 20})
	h.Next = -1
	if err := h.Step(&wall{}, l); err == nil || len(h.Queue) != 1 || h.Next != -1 || l[0].Heard.Strength != 0 {
		t.Fatalf("err=%v, queue=%v, next=%d, heard=%v", err, h.Queue, h.Next, l[0].Heard)
	}
}

// Agents that die while a sound waits for rays do not make the others deaf.
func TestHearingAfterListenersLeave(t *testing.T) {
	for _, left := range []int{6, 5, 1, 0} {
		h, space := ears(t), &wall{at: 50}
		h.Rays = 6
		l := make([]sense.Listener, 10)
		for i := range l {
			l[i].ID = uuid.UUID{9, byte(i)}
		}
		step := func(l []sense.Listener) {
			t.Helper()
			before := space.rays
			if err := h.Step(space, l); err != nil {
				t.Fatalf("%d left: %v", left, err)
			}
			if space.rays-before > h.Rays {
				t.Fatalf("%d left: cast %d rays", left, space.rays-before)
			}
		}
		h.Emit(sense.Sound{foe, mgl32.Vec3{5}, 20, 1})
		step(l)
		if h.Next != 6 {
			t.Fatalf("next is %d", h.Next)
		}
		l = l[len(l)-left:] // the first ones die, and the last ones have heard nothing
		h.Emit(sense.Sound{foe, mgl32.Vec3{10}, 20, 2})
		for range 4 {
			step(l)
		}
		if len(h.Queue) != 0 || h.Next != 0 {
			t.Errorf("%d left: queue %v, next %d", left, h.Queue, h.Next)
		}
		for i := range l {
			if l[i].Heard.Tick != 2 || l[i].Heard.Strength != .5 {
				t.Errorf("%d left: listener %d heard %+v", left, i, l[i].Heard)
			}
		}
	}
}
