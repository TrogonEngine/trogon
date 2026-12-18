package online_test

import (
	"errors"
	"math/rand/v2"
	"net/netip"
	"testing"
	"time"

	"github.com/trogonengine/core"
	"github.com/trogonengine/core/world"
	"github.com/trogonengine/trogon/netcode"
	"github.com/trogonengine/trogon/netcode/online"
	"github.com/trogonengine/trogon/netcode/rollback"
)

// toy is a simulation in which every command and its tick matter.
type toy struct {
	core.BasePlugin
	s   *rollback.Session
	sum uint64
}

func (*toy) ID() string { return "test.toy" }

func (p *toy) Build(app *core.App) error {
	return app.AddSystem(core.FixedUpdate, core.System{Name: "test.toy", Run: func(*core.SystemCtx) {
		if p.s == nil {
			return
		}
		for i := range 4 {
			for _, b := range p.s.Command(i) {
				p.sum = (p.sum^app.Clock().Tick())*131 + uint64(b) + uint64(i)
			}
		}
	}})
}

// player is one machine.
type player struct {
	app  *core.App
	s    *rollback.Session
	g    *online.Game
	end  *netcode.Endpoint
	toy  *toy
	skew time.Duration // of its frames
}

func (p *player) tick(now time.Duration, command []byte) error {
	if err := p.app.SetTickDriver(p.g.Driver(func() time.Duration { return now + p.skew }, func() []byte { return command })); err != nil {
		return err
	}
	p.app.Clock().RequestTicks(1)
	return p.app.FrameUpdate(0)
}

// table is a network and the keys of those who may play.
type table struct {
	t       *testing.T
	net     *netcode.Network
	keys    []netcode.PrivateKey
	public  []netcode.PublicKey
	players []*player
	now     time.Duration
	port    uint16
}

func newTable(t *testing.T, players int, link netcode.Link) *table {
	t.Helper()
	net, err := netcode.NewNetwork(7, link)
	if err != nil {
		t.Fatal(err)
	}
	b := &table{t: t, net: net, players: make([]*player, players), port: 100}
	for range players {
		k := netcode.GenerateKey()
		b.keys, b.public = append(b.keys, k), append(b.public, k.Public())
	}
	return b
}

func address(port uint16) netip.AddrPort { return netip.AddrPortFrom(netip.IPv4Unspecified(), port) }

// start starts a player's process with a new world.
func (b *table) start(i int) *player {
	b.t.Helper()
	p := &player{toy: &toy{}, skew: time.Duration(i) * 5 * time.Millisecond}
	app := core.NewApp(world.New(), p.toy)
	p.app = app
	if err := app.Start(); err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(func() {
		if err := app.Shutdown(); err != nil {
			b.t.Error(err)
		}
	})
	w, err := app.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay, StateHashInterval: -1})
	if err != nil {
		b.t.Fatal(err)
	}
	w.SetCheckpointResource(p.toy, func() (func() error, error) {
		was := p.toy.sum
		return func() error { p.toy.sum = was; return nil }, nil
	})
	if err := w.AddStateHashSource("toy", func(h *core.StateHasher) { h.Uint64(p.toy.sum) }); err != nil {
		b.t.Fatal(err)
	}
	if p.s, err = rollback.New(rollback.Config{App: app, World: w, Players: len(b.players), Local: i, Delay: 2}); err != nil {
		b.t.Fatal(err)
	}
	p.toy.s = p.s
	b.connect(i, p)
	b.players[i] = p
	return p
}

// connect gives a player a new socket.
func (b *table) connect(i int, p *player) {
	b.t.Helper()
	b.port++
	port := b.port
	if i == 0 {
		port = 1
	}
	cfg := netcode.Config{Key: b.keys[i], Protocol: "toy", Timeout: 2 * time.Second}
	if i == 0 {
		cfg.Authorize = func(netcode.PublicKey) bool { return true }
	}
	var err error
	if p.end, err = netcode.NewEndpoint(b.net.Port(address(port)), cfg); err != nil {
		b.t.Fatal(err)
	}
	if p.g, err = online.New(online.Config{Session: p.s, Endpoint: p.end, Keys: b.public, Local: i, Host: address(1)}); err != nil {
		b.t.Fatal(err)
	}
}

// run plays for some seconds. Players press another key now and then.
func (b *table) run(d time.Duration) error {
	for until := b.now + d; b.now < until; b.now += time.Second / 60 {
		for i, p := range b.players {
			if p == nil {
				continue
			}
			cmd := []byte{byte(i), byte(p.s.Tick() / uint64(13+i))}
			if err := p.tick(b.now, cmd); err != nil {
				return err
			}
		}
	}
	return nil
}

func (b *table) must(d time.Duration) {
	b.t.Helper()
	if err := b.run(d); err != nil {
		b.t.Fatal(err)
	}
}

var bad = netcode.Link{Delay: 50 * time.Millisecond, Jitter: 5 * time.Millisecond, Loss: 0.05, Duplicate: 0.01, Reorder: 0.02, ReorderDelay: 30 * time.Millisecond}

// Two play at 100 ms and 5% loss. A third comes when they have played for a
// while, one leaves and comes back with his world, and one with a new one.
func TestJoinLeaveReturn(t *testing.T) {
	b := newTable(t, 3, bad)
	host := b.start(0)
	one := b.start(1)
	b.must(20 * time.Second)
	if !host.g.Connected(1) || !one.g.Connected(0) || host.g.Connected(2) || one.g.Behind() != 0 {
		t.Fatal("they do not play")
	}
	was := one.s.Stats()
	b.must(10 * time.Second)
	if st := one.s.Stats(); st.Waits != was.Waits {
		t.Errorf("the guest had to wait: %+v, then %+v", was, st)
	}
	late := host.s.Stats().Late

	two := b.start(2)
	b.must(700 * time.Millisecond)
	if two.g.Behind() == 0 || two.s.Tick() == 0 {
		t.Error("the latecomer is at tick", two.s.Tick(), "and lacks", two.g.Behind())
	}
	b.must(9 * time.Second)
	if two.g.Behind() != 0 || !host.g.Connected(2) {
		t.Fatalf("the latecomer did not catch up: at %d, behind %d", two.s.Tick(), two.g.Behind())
	}

	// One's cable is out, longer than the timeout. The others go on.
	b.players[1] = nil
	tick := host.s.Tick()
	b.must(10 * time.Second)
	if host.g.Connected(1) || host.s.Tick() < tick+590 || host.s.Confirmed()+30 < host.s.Tick() {
		t.Errorf("without one the host is at %d, confirmed %d, after %d", host.s.Tick(), host.s.Confirmed(), tick)
	}
	b.players[1] = one
	b.must(10 * time.Second)
	if !host.g.Connected(1) || one.g.Behind() != 0 || one.s.Tick()+60 < host.s.Tick() {
		t.Fatalf("one is not back: at %d of %d", one.s.Tick(), host.s.Tick())
	}

	// Two's machine starts again.
	two = b.start(2)
	b.must(10 * time.Second)
	if two.g.Behind() != 0 {
		t.Fatal("two is not back")
	}

	for i, p := range b.players {
		t.Logf("player %d at %d, confirmed %d: %+v", i, p.s.Tick(), p.s.Confirmed(), p.s.Stats())
	}
	if n := host.s.Stats().Late - late; n > 200 {
		t.Errorf("%d commands came too late", n)
	}
	// All end with the same state: nobody does anything any more.
	end := host.s.Tick() + 200
	for range 10000 {
		b.now += time.Second / 60
		done := 0
		for _, p := range b.players {
			if p.s.Confirmed() >= end {
				done++
			}
			if err := p.tick(b.now, nil); err != nil {
				t.Fatal(err)
			}
		}
		if done == 3 {
			break
		}
	}
	if host.toy.sum != one.toy.sum || host.toy.sum != two.toy.sum {
		t.Errorf("they end with %x, %x and %x", host.toy.sum, one.toy.sum, two.toy.sum)
	}
}

// A guest whose simulation goes another way is told, with the first tick.
func TestDiverges(t *testing.T) {
	b := newTable(t, 2, bad)
	b.start(0)
	one := b.start(1)
	b.must(10 * time.Second)
	at := one.s.Confirmed()
	one.toy.sum++
	// A rollback would undo that, so it goes into every checkpoint to come.
	err := error(nil)
	for range 100 {
		one.toy.sum++
		if err = b.run(100 * time.Millisecond); err != nil {
			break
		}
	}
	var d *online.DivergedError
	if !errors.As(err, &d) || d.Tick <= at || d.Tick > at+120 || d.Local == d.Remote {
		t.Errorf("%v, changed after tick %d", err, at)
	}
}

// The host has started again, so the guest's world is of another game.
func TestOtherGame(t *testing.T) {
	b := newTable(t, 2, bad)
	b.start(0)
	one := b.start(1)
	b.must(5 * time.Second)
	b.start(0)
	if err := b.run(20 * time.Second); !errors.Is(err, online.ErrOtherGame) {
		t.Fatal(err)
	}
	b.players[1] = nil
	one = b.start(1)
	b.must(10 * time.Second)
	if !one.g.Connected(0) || one.g.Behind() != 0 {
		t.Error("a new world does not help")
	}
}

// Any link that carries something at all gives everyone the same state.
func TestManyLinks(t *testing.T) {
	for seed := range uint64(30) {
		rng := rand.New(rand.NewPCG(seed, 9))
		ms := func(most int) time.Duration { return time.Duration(rng.IntN(most)) * time.Millisecond }
		link := netcode.Link{Delay: ms(160), Jitter: ms(30), Loss: rng.Float64() * .2, Duplicate: rng.Float64() * .1, Corrupt: rng.Float64() * .05, Reorder: rng.Float64() * .1, ReorderDelay: ms(80)}
		b := newTable(t, 2+rng.IntN(3), link)
		for i := range b.players {
			b.start(i)
			b.must(ms(1000))
		}
		b.must(15 * time.Second)
		end, done := b.players[0].s.Tick()+60, 0
		for range 2000 {
			b.now += time.Second / 60
			done = 0
			for _, p := range b.players {
				if p.s.Confirmed() >= end {
					done++
				}
				if err := p.tick(b.now, nil); err != nil {
					t.Fatalf("seed %d, %+v: %v", seed, link, err)
				}
			}
			if done == len(b.players) {
				break
			}
		}
		for i, p := range b.players {
			if done != len(b.players) || p.toy.sum != b.players[0].toy.sum || p.toy.sum == 0 {
				t.Errorf("seed %d, %+v: player %d confirmed %d of %d, state %x: %+v", seed, link, i, p.s.Confirmed(), end, p.toy.sum, p.s.Stats())
			}
		}
		t.Logf("delay %v, loss %.0f%%: host %+v, guest %+v", link.Delay, link.Loss*100, b.players[0].s.Stats(), b.players[1].s.Stats())
	}
}

// A stranger with a key that is authorized but at no place of the table, and
// guests who send nonsense, do not disturb the host.
func TestHostileGuest(t *testing.T) {
	b := newTable(t, 2, netcode.Link{Delay: 10 * time.Millisecond})
	host := b.start(0)
	for name, play := range map[string]func(p *netcode.Peer, n int){
		"silent":       func(*netcode.Peer, int) {},
		"old hello":    func(p *netcode.Peer, n int) { p.SendBulk(make([]byte, 24)) },
		"future hello": func(p *netcode.Peer, n int) { p.SendBulk([]byte("0123456789abcdef\xff\xff\xff\xff\xff\xff\xff\xff")) },
		"no hello":     func(p *netcode.Peer, n int) { _ = p.SendCommand(uint64(n+1), make([]byte, 255)) },
		"future ticks": func(p *netcode.Peer, n int) { p.SendBulk(make([]byte, 24)); _ = p.SendCommand(1<<63+uint64(n), nil) },
		"long commands": func(p *netcode.Peer, n int) {
			p.SendBulk(make([]byte, 24))
			_ = p.SendCommand(uint64(n+1), make([]byte, 255))
		},
	} {
		for _, key := range []netcode.PrivateKey{b.keys[1], netcode.GenerateKey()} {
			b.port++
			end, err := netcode.NewEndpoint(b.net.Port(address(b.port)), netcode.Config{Key: key, Protocol: "toy"})
			if err != nil {
				t.Fatal(err)
			}
			peer, err := end.Dial(b.now, address(1), b.public[0])
			if err != nil {
				t.Fatal(err)
			}
			tick := host.s.Tick()
			for n := range 120 {
				end.Poll(b.now)
				if peer.Connected() {
					play(peer, n)
				}
				end.Flush(b.now)
				b.must(time.Second / 60)
			}
			if host.s.Tick() != tick+120 {
				t.Errorf("%s: the host made %d ticks", name, host.s.Tick()-tick)
			}
			end.Close()
		}
	}
	one := b.start(1)
	b.must(10 * time.Second)
	if !host.g.Connected(1) || one.g.Behind() != 0 {
		t.Error("no place for a real guest any more")
	}
}

func TestNewRefuses(t *testing.T) {
	b := newTable(t, 2, netcode.Link{})
	p := b.start(1)
	good := online.Config{Session: p.s, Endpoint: p.end, Keys: b.public, Local: 1, Host: address(1)}
	for i, change := range []func(*online.Config){
		func(c *online.Config) { c.Session = nil },
		func(c *online.Config) { c.Endpoint = nil },
		func(c *online.Config) { c.Keys = nil },
		func(c *online.Config) { c.Keys = make([]netcode.PublicKey, 200) },
		func(c *online.Config) { c.Local = 2 },
		func(c *online.Config) { c.Host = netip.AddrPort{} },
	} {
		c := good
		change(&c)
		if _, err := online.New(c); err == nil {
			t.Error("case", i, "is fine")
		}
	}
	if err := p.tick(0, make([]byte, online.MaxCommand(2)+1)); err == nil {
		t.Error("a command that does not fit is fine")
	}
}

func TestRoster(t *testing.T) {
	b := newTable(t, 2, bad)
	host, guest := b.start(0), b.start(1)
	cfg := online.Config{Session: guest.s, Endpoint: guest.end, Local: 1, Host: address(1)}
	for _, keys := range [][]netcode.PublicKey{
		{b.public[0], b.public[1], netcode.GenerateKey().Public()},
		{b.public[1], b.public[0]},
		{b.public[1], b.public[1]},
		{{}, b.public[1]},
	} {
		cfg.Keys = keys
		if _, err := online.New(cfg); err == nil {
			t.Error("accepted invalid roster")
		}
	}
	cfg.Keys = b.public
	cfg.Session = host.s
	if _, err := online.New(cfg); err == nil {
		t.Error("a guest may not drive the host's session")
	}
	cfg.Session, cfg.Host = guest.s, address(0)
	if _, err := online.New(cfg); err == nil {
		t.Error("guest accepted a host with no port")
	}
	// The caller reuses the identity list after New. The game must still
	// dial the right host and identify the guest when the first packet arrives.
	clear(b.public)
	b.must(3 * time.Second)
	if !host.g.Connected(1) || !guest.g.Connected(0) {
		t.Fatal("modifying the caller's slice changed the game")
	}
}

func TestMaxCommand(t *testing.T) {
	for _, n := range []int{-1, 0, 128, 256} {
		if online.MaxCommand(n) != 0 {
			t.Errorf("%d players fit", n)
		}
	}
	for n := 1; n <= 127; n++ {
		size := online.MaxCommand(n)
		if size < 1 || 1+n*(size+1) > netcode.MaxCommand || 1+n*(size+2) <= netcode.MaxCommand {
			t.Fatalf("incorrect limit of %d bytes for %d players", size, n)
		}
	}
}
