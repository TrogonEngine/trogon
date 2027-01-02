package rollback_test

import (
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/network/netcode/rollback"
)

// toy is a simulation in which every command, its order and its tick matter,
// and half of the state crosses ticks as an event.
type toy struct {
	core.BasePlugin
	s      *rollback.Session
	w      *core.World
	state  *state
	fresh  int
	onTick func()
}

type state struct{ sum, count uint64 }

type carried struct{ v uint64 }

func (*toy) ID() string { return "test.toy" }

func (p *toy) Build(app *core.App) error {
	return app.AddSystem(core.FixedUpdate, core.System{Name: "test.toy", Run: func(*core.SystemCtx) {
		if p.s == nil {
			return
		}
		if p.onTick != nil {
			p.onTick()
		}
		if !p.s.Replaying() {
			p.fresh++
		}
		for _, e := range app.Events().Read[carried]() {
			p.state.sum = p.state.sum*31 + e.v
		}
		for i := range 4 { // the most players in these tests
			for _, b := range p.s.Command(i) {
				p.state.sum = p.state.sum*131 + uint64(b) + uint64(i)
			}
		}
		p.state.count++
		app.Events().Emit(carried{p.state.sum ^ app.Clock().Tick()})
	}})
}

func newToy(t testing.TB) (*core.App, *toy) {
	t.Helper()
	p := &toy{state: &state{}}
	app := core.NewApp(store.NewPlugin(), p)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	})
	w, err := app.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay, StateHashInterval: -1})
	if err != nil {
		t.Fatal(err)
	}
	p.w = w
	w.SetCheckpointResource(p.state, func() (func() error, error) {
		was := *p.state
		return func() error { *p.state = was; return nil }, nil
	})
	if err := w.AddStateHashSource("toy", func(h *core.StateHasher) { h.Uint64(p.state.sum); h.Uint64(p.state.count) }); err != nil {
		t.Fatal(err)
	}
	return app, p
}

// session calls a session as the driver of its App's ticks.
type session struct {
	*rollback.Session
	app *core.App
}

func (s session) drive(f func(ticks core.Ticks) error) error {
	var err error
	_ = s.app.SetTickDriver(func(_ int, ticks core.Ticks) error { err = f(ticks); return nil })
	return errors.Join(s.app.FrameUpdate(0), err)
}

func (s session) Step(local []byte) (tick uint64, ok bool, err error) {
	err = s.drive(func(t core.Ticks) (err error) { tick, ok, err = s.Session.Step(t, local); return err })
	return tick, ok, err
}

func (s session) Follow(max int) (done bool, err error) {
	err = s.drive(func(t core.Ticks) (err error) { done, err = s.Session.Follow(t, max); return err })
	return done, err
}

func (s session) Settle() error { return s.drive(s.Session.Settle) }

func join(t testing.TB, cfg rollback.Config) (session, *toy) {
	t.Helper()
	app, p := newToy(t)
	cfg.App, cfg.World = app, p.w
	s, err := rollback.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	p.s = s
	return session{s, app}, p
}

// Players with any delays on the way to the host and back, and any settings
// of their own, get the state of one who comes late and only follows.
func TestSameForEveryone(t *testing.T) {
	var all rollback.Stats
	for seed := range uint64(60) {
		rng := rand.New(rand.NewPCG(seed, 1))
		players, delay, every := 1+rng.IntN(4), uint64(rng.IntN(4)), uint64(1+rng.IntN(9))
		// Hashes come at multiples of Every; HashEvery is rounded down.
		hashEvery := every * uint64(1+rng.IntN(4))
		roundsTo := hashEvery + uint64(rng.IntN(int(every)))
		const ticks = 300
		type packet struct {
			at       int
			tick     uint64
			commands [][]byte
		}
		post := func(q *[]packet, frame int, p packet) {
			if p.at = frame + rng.IntN(14); len(*q) > 0 {
				p.at = max(p.at, (*q)[len(*q)-1].at) // in order
			}
			*q = append(*q, p)
		}
		up, down := make([][]packet, players), make([][]packet, players)
		sessions, toys := make([]session, players), make([]*toy, players)
		hashes := make([]map[uint64]uint64, players)
		last := make([][]byte, players)
		var log []packet
		for i := range sessions {
			sessions[i], toys[i] = join(t, rollback.Config{Players: players, Local: i, Delay: delay, MaxAhead: uint64(1 + rng.IntN(40)), Every: every, HashEvery: roundsTo})
			hashes[i] = map[uint64]uint64{}
		}
		for frame, done := 0, 0; done < players; frame++ {
			if frame > 100*ticks {
				t.Fatalf("seed %d: stuck", seed)
			}
			done = 0
			for i, s := range sessions {
				for p := range players {
					for q := &up[p]; i == 0 && len(*q) > 0 && (*q)[0].at <= frame; *q = (*q)[1:] {
						if err := s.Receive(p, (*q)[0].tick, (*q)[0].commands[0]); err != nil {
							t.Fatal(err)
						}
					}
				}
				for q := &down[i]; len(*q) > 0 && (*q)[0].at <= frame; *q = (*q)[1:] {
					if err := s.Confirm((*q)[0].tick, (*q)[0].commands); err != nil {
						t.Fatal(err)
					}
				}
				if s.Tick() == ticks {
					if err := s.Settle(); err != nil {
						t.Fatal(err)
					}
					if s.Confirmed() == ticks {
						done++
					}
				} else {
					// Mostly the same command again, as from a held key.
					if rng.IntN(4) == 0 {
						last[i] = make([]byte, rng.IntN(3))
						for k := range last[i] {
							last[i][k] = byte(rng.IntN(3))
						}
					}
					tick, ok, err := s.Step(last[i])
					if err != nil {
						t.Fatal(err)
					}
					if ok && i > 0 {
						post(&up[i], frame, packet{tick: tick, commands: [][]byte{last[i]}})
					}
				}
				for tick, commands, ok := s.NextTick(nil); ok; tick, commands, ok = s.NextTick(nil) {
					for k, c := range commands {
						commands[k] = slices.Clone(c)
					}
					log = append(log, packet{tick: tick, commands: commands})
					for to := 1; to < players; to++ {
						post(&down[to], frame, packet{tick: tick, commands: commands})
					}
				}
				for h, ok := s.NextHash(); ok; h, ok = s.NextHash() {
					hashes[i][h.Tick] = h.Hash
				}
			}
		}

		late, p := join(t, rollback.Config{Players: players, Local: players - 1, Delay: delay, Every: every, HashEvery: roundsTo})
		if players > 1 {
			want := map[uint64]uint64{}
			for late.Tick() < ticks {
				for len(log) > 0 {
					err := late.Confirm(log[0].tick, log[0].commands)
					if errors.Is(err, rollback.ErrAhead) {
						break
					}
					if err != nil {
						t.Fatal(err)
					}
					log = log[1:]
				}
				if _, err := late.Follow(1 + rng.IntN(60)); err != nil {
					t.Fatal(err)
				}
				for h, ok := late.NextHash(); ok; h, ok = late.NextHash() {
					want[h.Tick] = h.Hash
				}
			}
			if r := late.Stats().Rollbacks; r != 0 {
				t.Fatalf("seed %d: the late one rolled back %d times", seed, r)
			}
			for i, s := range sessions {
				if *toys[i].state != *p.state {
					t.Errorf("seed %d: player %d ends with %+v, want %+v (%+v)", seed, i, *toys[i].state, *p.state, s.Stats())
				}
				if len(hashes[i]) != ticks/int(hashEvery) || !maps.Equal(hashes[i], want) {
					t.Fatalf("seed %d: the %d hashes of player %d are not the %d wanted", seed, len(hashes[i]), i, len(want))
				}
			}
		}
		for i, s := range sessions {
			if toys[i].fresh != ticks {
				t.Errorf("seed %d: %d ticks were new to player %d", seed, toys[i].fresh, i)
			}
			st := s.Stats()
			all.Rollbacks, all.Waits, all.Late, all.Decided = all.Rollbacks+st.Rollbacks, all.Waits+st.Waits, all.Late+st.Late, all.Decided+st.Decided
		}
	}
	if t.Logf("%+v", all); min(all.Rollbacks, all.Waits, all.Late, all.Decided) == 0 {
		t.Errorf("something never happened: %+v", all)
	}
}

func TestFollowReusesConfirmedCheckpoints(t *testing.T) {
	const ticks = 200
	s, p := join(t, rollback.Config{Players: 2, Local: 1, Every: 1, HashEvery: 5})
	if err := s.EnableSnapshots(15, func() ([]byte, error) {
		return []byte{byte(s.Tick())}, nil
	}); err != nil {
		t.Fatal(err)
	}
	for tick := uint64(1); tick <= ticks; tick++ {
		if err := s.Confirm(tick, [][]byte{{byte(tick)}, nil}); err != nil {
			t.Fatal(err)
		}
	}
	if done, err := s.Follow(10); err != nil || done {
		t.Fatal(done, err)
	}
	var got []rollback.Hash
	peak := 0
	p.onTick = func() {
		peak = max(peak, s.CheckpointCount())
		if s.Tick() == 16 { // Read one of the two hashes from the first batch.
			h, _ := s.NextHash()
			got = append(got, h)
		}
	}
	if done, err := s.Follow(ticks); err != nil || !done || s.Tick() != ticks {
		t.Fatal(done, err, s.Tick())
	}
	// Only the latest confirmed checkpoint and its replacement are needed.
	if retained := s.CheckpointCount(); peak > 2 || retained > 2 {
		t.Errorf("checkpoint count peaked at %d and retained %d, want at most 2", peak, retained)
	}
	got = append(got, hashes(s)...)
	if len(got) != ticks/5 {
		t.Fatalf("got %d hashes, want %d", len(got), ticks/5)
	}
	for i, h := range got {
		if h.Tick != uint64(i+1)*5 {
			t.Fatalf("hash %d is for tick %d", i, h.Tick)
		}
	}
	if h, data := s.Snapshot(); h != got[len(got)-2] || !slices.Equal(data, []byte{195}) {
		t.Errorf("snapshot at tick %d with data %v, want tick 195", h.Tick, data)
	}
}

func TestFailedFollowKeepsPublishedState(t *testing.T) {
	s, p := join(t, rollback.Config{Players: 2, Local: 1, Every: 1, HashEvery: 1})
	fail := errors.New("failed capture")
	if err := s.EnableSnapshots(1, func() ([]byte, error) {
		if s.Tick() == 5 {
			return nil, fail
		}
		return []byte{byte(s.Tick())}, nil
	}); err != nil {
		t.Fatal(err)
	}
	for tick := uint64(1); tick <= 5; tick++ {
		if err := s.Confirm(tick, [][]byte{nil, nil}); err != nil {
			t.Fatal(err)
		}
	}
	if done, err := s.Follow(1); err != nil || done {
		t.Fatal(done, err)
	}
	first, ok := s.NextHash()
	if !ok || first.Tick != 1 {
		t.Fatal(first, ok)
	}
	effects := 0
	check := func() {
		if h, ok := s.NextHash(); ok {
			t.Errorf("published hash %v from incomplete batch", h)
		}
		if h, data := s.Snapshot(); h != first || !slices.Equal(data, []byte{1}) {
			t.Errorf("snapshot changed during failed batch to %v, %v", h, data)
		}
	}
	p.onTick = func() {
		check()
		s.OnConfirmed(func() { effects++ })
	}
	if done, err := s.Follow(4); done || !errors.Is(err, fail) {
		t.Fatal(done, err)
	}
	check()
	if effects != 0 {
		t.Errorf("published %d effects from failed batch", effects)
	}
}

func TestGuestWaits(t *testing.T) {
	s, p := join(t, rollback.Config{Players: 2, Local: 1, MaxAhead: 5, Delay: 1})
	for range 9 {
		if _, _, err := s.Step([]byte{1}); err != nil {
			t.Fatal(err)
		}
	}
	// The first tick needs no command, five more are predicted.
	if s.Tick() != 6 || s.Confirmed() != 1 || s.Stats().Waits != 3 || p.state.count != 6 {
		t.Errorf("at tick %d, confirmed %d, %+v", s.Tick(), s.Confirmed(), s.Stats())
	}
	if err := s.Confirm(2, [][]byte{nil, {1}}); err != nil {
		t.Fatal(err)
	}
	if tick, ok, err := s.Step(nil); !ok || tick != 8 || err != nil {
		t.Error(tick, ok, err)
	}
	if s.Stats().Rollbacks != 0 {
		t.Error("the commands were predicted, and were these")
	}
	// The host did not get the next one.
	if err := errors.Join(s.Confirm(3, [][]byte{nil, nil}), s.Settle()); err != nil || s.Stats().Rollbacks != 1 {
		t.Error(err, s.Stats())
	}
}

// A guest that is gone, or whose commands come too late, stops nobody.
func TestHostDecides(t *testing.T) {
	s, _ := join(t, rollback.Config{Players: 2, MaxAhead: 3})
	if err := s.Receive(1, 1, []byte{9}); err != nil {
		t.Fatal(err)
	}
	for range 10 {
		if _, ok, err := s.Step(nil); !ok || err != nil {
			t.Fatal(ok, err)
		}
	}
	if s.Confirmed() != 7 || s.Stats().Decided != 6 || s.Stats().Rollbacks == 0 {
		t.Errorf("confirmed %d, %+v", s.Confirmed(), s.Stats())
	}
	if err := s.Receive(1, 7, []byte{1}); err != nil || s.Stats().Late != 1 {
		t.Error(err, s.Stats())
	}
	// It is back, with a gap.
	if err := s.Receive(1, 10, []byte{2}); err != nil || s.Confirmed() != 10 {
		t.Error(err, s.Confirmed())
	}
	want := []string{"[[] [9]]", "[[] []]", "[[] []]", "[[] []]", "[[] []]", "[[] []]", "[[] []]", "[[] []]", "[[] []]", "[[] [2]]"}
	for i := range want {
		if tick, c, ok := s.NextTick(nil); !ok || tick != uint64(i+1) || fmt.Sprint(c) != want[i] {
			t.Errorf("tick %d: %v, %v", tick, c, ok)
		}
	}
	if _, _, ok := s.NextTick(nil); ok {
		t.Error("a tick that is not there yet")
	}
}

func TestPredict(t *testing.T) {
	s, _ := join(t, rollback.Config{Players: 2, Predict: func(player int, last []byte) []byte { return []byte{byte(player + len(last))} }})
	for range 3 {
		if _, _, err := s.Step(nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(s.Receive(1, 1, []byte{1}), s.Settle()); err != nil || s.Stats().Rollbacks != 0 {
		t.Error(err, s.Stats())
	}
	if err := errors.Join(s.Receive(1, 2, []byte{7, 7}), s.Settle()); err != nil || s.Stats().Rollbacks != 1 || s.Stats().Replayed != 3 {
		t.Error(err, s.Stats())
	}
	if c := s.Command(1); len(c) != 1 || c[0] != 3 {
		t.Errorf("predicted %v", c)
	}
	if s.Command(-1) != nil || s.Command(2) != nil {
		t.Error("a command of nobody")
	}
}

func TestRefuses(t *testing.T) {
	host, _ := join(t, rollback.Config{Players: 3})
	guest, _ := join(t, rollback.Config{Players: 3, Local: 1})
	three := make([][]byte, 3)
	for i, tt := range []struct{ got, want error }{
		{host.Receive(0, 1, nil), nil}, {host.Receive(3, 1, nil), nil}, {host.Receive(-1, 1, nil), nil}, {guest.Receive(2, 1, nil), nil},
		{host.Receive(1, 1<<40, nil), rollback.ErrAhead}, {host.Confirm(1, three), nil}, {guest.Confirm(1, three[:2]), nil},
		{guest.Confirm(2, three), rollback.ErrOrder}, {guest.Confirm(0, three), rollback.ErrOrder},
	} {
		if tt.got == nil || tt.want != nil && !errors.Is(tt.got, tt.want) {
			t.Errorf("case %d: %v", i, tt.got)
		}
	}
	if _, _, ok := guest.NextTick(nil); ok {
		t.Error("a guest decided something")
	}
	tick, err := uint64(0), error(nil)
	for err == nil {
		tick++
		err = guest.Confirm(tick, three)
	}
	if !errors.Is(err, rollback.ErrAhead) || tick < 200 || guest.Known() != tick-1 {
		t.Error(tick, err)
	}
	if done, err := guest.Follow(100); done || err != nil || guest.Confirm(tick, three) != nil {
		t.Error("no room after a hundred ticks", done, err)
	}
}

func TestNewRefuses(t *testing.T) {
	app, p := newToy(t)
	edit, err := app.CreateWorld(core.WorldConfig{Name: "edit", Mode: core.WorldEdit})
	if err != nil {
		t.Fatal(err)
	}
	good := rollback.Config{App: app, World: p.w, Players: 2}
	if _, err := rollback.New(good); err != nil {
		t.Fatal(err)
	}
	for i, change := range []func(*rollback.Config){
		func(c *rollback.Config) { c.App = nil },
		func(c *rollback.Config) { c.World = edit },
		func(c *rollback.Config) { c.Players = 0 },
		func(c *rollback.Config) { c.Local = 2 },
		func(c *rollback.Config) { c.MaxAhead = 121 },
		func(c *rollback.Config) { c.Delay = 1 << 60 },
	} {
		c := good
		change(&c)
		if _, err := rollback.New(c); err == nil {
			t.Error("case", i, "is fine")
		}
	}
	if _, err := app.CreateWorld(core.WorldConfig{Name: "other", Mode: core.WorldPlay}); err != nil {
		t.Fatal(err)
	}
	if _, err := rollback.New(good); err == nil {
		t.Error("two worlds on one clock are fine")
	}
}

// An App that cannot go on ends the session.
func TestFails(t *testing.T) {
	s, p := join(t, rollback.Config{Players: 1, Every: 2})
	p.w.SetResource(new(int)) // nobody can save it
	_, _, err := s.Step(nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.Step(nil); err == nil {
		t.Fatal("saved a world with an unknown resource")
	}
	if _, _, again := s.Step(nil); again == nil || fmt.Sprint(again) != fmt.Sprint(err) {
		t.Error(again)
	}
}

func TestSessionOwnership(t *testing.T) {
	_, p := newToy(t)
	app := core.NewApp(store.NewPlugin())
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	if _, err := rollback.New(rollback.Config{App: app, World: p.w, Players: 1}); err == nil {
		t.Fatal("accepted the world of a different app")
	}
	guest, _ := join(t, rollback.Config{Players: 2, Local: 1})
	if err := guest.Confirm(1, [][]byte{{1}, nil}); err != nil {
		t.Fatal(err)
	}
	if _, err := guest.Follow(-1); err == nil || guest.Tick() != 0 {
		t.Fatal("a negative catch-up budget ran the simulation")
	}
}

// Correct tick two from a checkpoint before tick one. Replay must neither
// duplicate the confirmed first event nor publish the incorrect prediction.
func TestConfirmedEffects(t *testing.T) {
	s, toy := join(t, rollback.Config{Local: 1, Players: 2, Every: 4})
	var got []string
	if s.OnConfirmed(func() {}) {
		t.Fatal("accepted outside a tick")
	}
	toy.onTick = func() {
		tick := s.Tick()
		command := string(s.Command(0))
		s.OnConfirmed(func() { got = append(got, fmt.Sprintf("%d:%s", tick, command)) })
	}
	for range 3 {
		if _, ok, err := s.Step(nil); err != nil || !ok {
			t.Fatal(err)
		}
	}
	if len(got) != 0 {
		t.Fatal(got)
	}
	for i, c := range []string{"", "score", "stop"} {
		if err := s.Confirm(uint64(i+1), [][]byte{[]byte(c), nil}); err != nil {
			t.Fatal(err)
		}
		if err := s.Settle(); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Settle(); err != nil {
		t.Fatal(err)
	}
	if s.Stats().Rollbacks < 1 || !slices.Equal(got, []string{"1:", "2:score", "3:stop"}) {
		t.Fatal(got, s.Stats())
	}
}

// The host leaves. One guest knows more confirmed ticks than the other, hands
// them over, and the other is promoted. Both go on in the same state.
func TestPromote(t *testing.T) {
	cfg := rollback.Config{Players: 3, Delay: 1, Every: 2, HashEvery: 2}
	host, _ := join(t, cfg)
	cfg.Local = 1
	a, pa := join(t, cfg)
	cfg.Local = 2
	b, pb := join(t, cfg)
	guests := []session{a, b}
	// The host's ticks reach a guest after a frame, b's first.
	sent := make([][][]byte, 2) // by tick, from 2
	step := func(s session, cmd byte) {
		t.Helper()
		if tick, ok, err := s.Step([]byte{cmd}); err != nil {
			t.Fatal(err)
		} else if ok && s.Local() > 0 && host.Session != nil {
			if err := host.Receive(s.Local(), tick, []byte{cmd}); err != nil {
				t.Fatal(err)
			}
		}
	}
	for frame := range 40 {
		for _, g := range guests {
			step(g, byte(frame*g.Local()))
		}
		step(host, byte(frame))
		for tick, c, ok := host.NextTick(nil); ok; tick, c, ok = host.NextTick(nil) {
			sent = append(sent, slices.Clone(c))
			if err := b.Confirm(tick, c); err != nil {
				t.Fatal(err)
			}
		}
		for a.Known()+4 < uint64(len(sent)) {
			if err := a.Confirm(a.Known()+1, sent[a.Known()+1]); err != nil {
				t.Fatal(err)
			}
		}
	}
	host.Session = nil
	if a.Known() >= b.Known() {
		t.Fatalf("a knows %d, b %d", a.Known(), b.Known())
	}
	// b hands over what a lacks.
	for a.Known() < b.Known() {
		if err := a.Confirm(a.Known()+1, sent[a.Known()+1]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.Follow(100); err != nil {
		t.Fatal(err)
	}
	if err := a.Promote(0); err != nil || !a.Leads() || b.Leads() {
		t.Fatal(err)
	}
	if a.Promote(0) == nil || b.Receive(1, 1, nil) == nil {
		t.Error("a host was promoted, or a guest received")
	}
	late, _ := join(t, cfg)
	for tick := uint64(2); tick < 6; tick++ {
		if err := late.Confirm(tick, sent[tick]); err != nil {
			t.Fatal(err)
		}
	}
	if err := late.Promote(0); !errors.Is(err, rollback.ErrBehind) {
		t.Error("a guest that is behind was promoted:", err)
	}
	for frame := 40; frame < 100; frame++ {
		if tick, ok, err := b.Step([]byte{byte(frame)}); err != nil {
			t.Fatal(err)
		} else if ok && frame%7 != 0 { // some come too late
			if err := a.Receive(2, tick, []byte{byte(frame)}); err != nil {
				t.Fatal(err)
			}
		}
		if _, ok, err := a.Step([]byte{byte(frame)}); !ok || err != nil {
			t.Fatal(ok, err)
		}
		for tick, c, ok := a.NextTick(nil); ok; tick, c, ok = a.NextTick(nil) {
			if tick <= b.Known() {
				t.Fatalf("tick %d again, b knows %d", tick, b.Known())
			}
			if err := b.Confirm(tick, c); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := b.Follow(1000); err != nil {
		t.Fatal(err)
	}
	ha, hb := map[uint64]uint64{}, hashes(b)
	for _, h := range hashes(a) {
		ha[h.Tick] = h.Hash
	}
	if len(hb) == 0 || hb[len(hb)-1].Tick < 80 || ha[hb[len(hb)-1].Tick] != hb[len(hb)-1].Hash {
		t.Fatalf("a %v, b %v", ha, hb)
	}
	for _, h := range hb {
		if want, ok := ha[h.Tick]; ok && want != h.Hash {
			t.Errorf("tick %d: %x and %x", h.Tick, want, h.Hash)
		}
	}
	if a.Known() < 90 || pa.state.count < 90 || pb.state.count < 90 {
		t.Errorf("a knows %d", a.Known())
	}
}

func hashes(s session) (all []rollback.Hash) {
	for h, ok := s.NextHash(); ok; h, ok = s.NextHash() {
		all = append(all, h)
	}
	return all
}
