package online_test

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/netip"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/netcode/online"
	"github.com/trogonengine/trogon/network/netcode/rollback"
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
		for i := range p.s.Players() {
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

// tableSeed draws the network of a table.
var tableSeed uint64 = 7

// table is a network and the keys of those who may play.
type table struct {
	t         *testing.T
	net       *netcode.Network
	keys      []netcode.PrivateKey
	public    []netcode.PublicKey
	players   []*player
	now       time.Duration
	port      uint16
	configure func(*player, *online.Config)
	command   func(player int, tick uint64) []byte // what a player does
	frame     time.Duration                        // between ticks

	open     bool                    // every endpoint authorizes everyone
	addrs    []netip.AddrPort        // of every player's endpoint
	cut      func(from, to int) bool // datagrams that are lost
	tolerant bool                    // a player whose tick fails drops out
	guest    bool                    // player 0 starts as a guest too
	failed   []error                 // why, by player
}

func newTable(t *testing.T, players int, link netcode.Link) *table {
	t.Helper()
	net, err := netcode.NewNetwork(tableSeed, link)
	if err != nil {
		t.Fatal(err)
	}
	b := &table{t: t, net: net, players: make([]*player, players), port: 100, frame: time.Second / 60,
		addrs: make([]netip.AddrPort, players), failed: make([]error, players)}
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
	app := core.NewApp(store.NewPlugin(), p.toy)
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
	if p.s, err = rollback.New(rollback.Config{App: app, World: w, Players: len(b.players), Local: i, Guest: b.guest, Delay: 2}); err != nil {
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
	cfg := netcode.Config{Key: b.keys[i], Protocol: "toy", Timeout: 2 * time.Second, MaxPeers: max(len(b.players), netcode.DefaultMaxPeers)}
	if i == 0 || b.open {
		cfg.Authorize = func(netcode.PublicKey) bool { return true }
	}
	b.addrs[i] = address(port)
	var err error
	if p.end, err = netcode.NewEndpoint(cutter{b.net.Port(address(port)), b, i}, cfg); err != nil {
		b.t.Fatal(err)
	}
	game := online.Config{Session: p.s, Endpoint: p.end, Keys: b.public, Local: i, Host: address(1)}
	if b.configure != nil {
		b.configure(p, &game)
	}
	if p.g, err = online.New(game); err != nil {
		b.t.Fatal(err)
	}
}

// run plays for some seconds. Players press another key now and then.
func (b *table) run(d time.Duration) error {
	for until := b.now + d; b.now < until; b.now += b.frame {
		for i, p := range b.players {
			if p == nil {
				continue
			}
			cmd := []byte{byte(i), byte(p.s.Tick() / uint64(13+i))}
			if b.command != nil {
				cmd = b.command(i, p.s.Tick())
			}
			if err := p.tick(b.now, cmd); err != nil && b.tolerant {
				b.failed[i], b.players[i] = err, nil
			} else if err != nil {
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

// A latecomer that has caught up plays on. Until its first command arrives,
// the host cannot tell whether it is late, and must not hurry it: the guest
// would run far ahead and then stand still.
func TestLatecomerKeepsMoving(t *testing.T) {
	for _, delay := range []time.Duration{0, 20 * time.Millisecond, 50 * time.Millisecond, 100 * time.Millisecond} {
		t.Run(delay.String(), func(t *testing.T) {
			b := newTable(t, 2, netcode.Link{Delay: delay})
			host := b.start(0)
			b.must(10 * time.Second)
			one := b.start(1)
			playing, still, most := false, 0, 0
			for range 600 {
				was := one.s.Tick()
				b.must(time.Second / 60)
				playing = playing || one.g.Connected(0) && one.g.Behind() == 0 && was > 0
				if still++; !playing || one.s.Tick() > was {
					still = 0
				}
				most = max(most, still)
			}
			if !playing || !host.g.Connected(1) {
				t.Fatal("the latecomer does not play")
			}
			t.Logf("stood still for %d frames; host %+v", most, host.s.Stats())
			if most > 6 {
				t.Errorf("the latecomer stood still for %d frames", most)
			}
		})
	}
}

// Games of other tick rates pace a latecomer as well: a round trip takes more
// ticks in a faster one.
func TestLatecomerTickRates(t *testing.T) {
	for _, rate := range []time.Duration{30, 128, 240} {
		for _, delay := range []time.Duration{20 * time.Millisecond, 50 * time.Millisecond, 100 * time.Millisecond} {
			t.Run(fmt.Sprint(int(rate), "Hz ", delay), func(t *testing.T) {
				b := newTable(t, 2, netcode.Link{Delay: delay})
				b.frame = time.Second / rate
				b.start(0)
				b.must(10 * time.Second)
				one := b.start(1)
				playing, still := false, 0
				for range 10 * int(rate) {
					was := one.s.Tick()
					b.must(b.frame)
					playing = playing || one.g.Connected(0) && one.g.Behind() == 0 && was > 0
					if playing && one.s.Tick() == was {
						still++
					}
				}
				if !playing {
					t.Fatal("the latecomer does not play")
				}
				if still > 0 {
					t.Errorf("the latecomer stood still in %d frames", still)
				}
			})
		}
	}
}

// A latecomer catches up at most CatchUp ticks a frame, however many ticks
// the frame has due.
func TestCatchUpPerFrame(t *testing.T) {
	b := newTable(t, 2, bad)
	b.configure = func(_ *player, cfg *online.Config) { cfg.CatchUp = 10 }
	host := b.start(0)
	b.must(10 * time.Second)
	one := b.start(1)
	most := uint64(0)
	for range 600 {
		b.now += time.Second / 60
		if err := host.tick(b.now, nil); err != nil {
			t.Fatal(err)
		}
		if err := one.app.SetTickDriver(one.g.Driver(func() time.Duration { return b.now + one.skew }, func() []byte { return nil })); err != nil {
			t.Fatal(err)
		}
		from := one.s.Tick()
		one.app.Clock().RequestTicks(4)
		if err := one.app.FrameUpdate(0); err != nil {
			t.Fatal(err)
		}
		if one.g.Behind() > 0 {
			most = max(most, one.s.Tick()-from)
		}
	}
	if most != 10 || one.g.Behind() != 0 {
		t.Fatalf("caught up at most %d ticks a frame, and lacks %d", most, one.g.Behind())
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
	// Only every HashEvery-th tick is hashed.
	var d *online.DivergedError
	if !errors.As(err, &d) || d.Tick <= at || d.Tick > at+120+rollback.DefaultHashEvery || d.Tick%rollback.DefaultHashEvery != 0 || d.Local == d.Remote {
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
	b.guest = true
	b.configure = func(_ *player, c *online.Config) { good = *c; c.Migrate = &online.Migration{Address: noAddress} }
	b.start(0)
	if _, err := online.New(good); err == nil {
		t.Error("player 0 is a guest of itself")
	}
	if err := p.tick(0, make([]byte, online.MaxCommand(2)+1)); err == nil {
		t.Error("a command that does not fit is fine")
	}
}

func noAddress(int) (netip.AddrPort, bool) { return netip.AddrPort{}, false }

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
	for _, n := range []int{-1, 0, 257} {
		if online.MaxCommand(n) != 0 {
			t.Errorf("%d players fit", n)
		}
	}
	// A tick: a byte for pacing, then each command after its length.
	tick := func(players, size int) int {
		if size < 128 {
			return 1 + players*(1+size)
		}
		return 1 + players*(2+size)
	}
	for n := 1; n <= 256; n++ {
		size := online.MaxCommand(n)
		if size < 1 || tick(n, size) > netcode.MaxCommand || tick(n, size+1) <= netcode.MaxCommand {
			t.Fatalf("incorrect limit of %d bytes for %d players", size, n)
		}
	}
	for players, want := range map[int]int{2: 525, 8: 129, 16: 64, 32: 31} {
		if got := online.MaxCommand(players); got != want {
			t.Errorf("%d players have %d bytes each, want %d", players, got, want)
		}
	}
}

// Every player sends the largest command it may, every tick, over a bad
// link. The commands differ by player and tick, so a lost or changed one
// shows as a divergence.
func TestLargestCommands(t *testing.T) {
	for _, n := range []int{2, 8, 16, 32} {
		t.Run(fmt.Sprint(n, " players"), func(t *testing.T) {
			b := newTable(t, n, bad)
			size := online.MaxCommand(n)
			b.command = func(player int, tick uint64) []byte {
				cmd := make([]byte, size)
				for i := range cmd {
					cmd[i] = byte(player) ^ byte(tick>>(i%3*8)) + byte(i)
				}
				return cmd
			}
			for i := range n {
				b.start(i)
			}
			host := b.players[0]
			b.must(3 * time.Second)
			was := host.s.Stats()
			b.must(3 * time.Second)
			for i, p := range b.players {
				if i > 0 && (!host.g.Connected(i) || !p.g.Connected(0) || p.g.Behind() != 0) {
					t.Fatalf("player %d does not play", i)
				}
				if p.toy.sum == 0 || p.s.Known() < 200 {
					t.Fatalf("player %d confirmed only %d ticks", i, p.s.Known())
				}
			}
			// Hashes were compared all along: Tick fails on a divergence.
			// Once all play, the commands come in time.
			if st := host.s.Stats(); st.Decided-was.Decided > uint64(n) {
				t.Errorf("the host decided %d commands of the last 3 seconds", st.Decided-was.Decided)
			} else {
				t.Logf("the host decided %d commands, %d came late", st.Decided-was.Decided, st.Late-was.Late)
			}
		})
	}
}

// Two guests need commands the host has overwritten several times. One
// starts from scratch. The other still has its predictions from before the
// outage. Use a payload larger than the read-ahead block.
func TestSnapshotJoinAndReturn(t *testing.T) {
	b := newTable(t, 3, bad)
	var restored [3][]uint64
	var hashes [3]rollback.Hash
	const size = 70 << 10
	scratch := make([]byte, size)
	b.configure = func(p *player, cfg *online.Config) {
		i := cfg.Local
		cfg.HistoryTicks = netcode.CommandWindow
		cfg.OnHash = func(h rollback.Hash) {
			if h.Tick == 1500 {
				hashes[i] = h
			}
		}
		if i == 0 {
			cfg.SaveSnapshot = func() ([]byte, error) {
				binary.BigEndian.PutUint64(scratch, p.toy.sum)
				return scratch, nil // reused on the next capture
			}
		} else {
			cfg.LoadSnapshot = func(data []byte) error {
				if len(data) != size {
					t.Fatalf("snapshot size %d", len(data))
				}
				p.toy.sum = binary.BigEndian.Uint64(data)
				restored[i] = append(restored[i], p.s.Tick())
				return nil
			}
		}
	}
	host, one := b.start(0), b.start(1)
	b.must(8 * time.Second)
	if !one.g.Connected(0) {
		t.Fatal("first guest failed to connect")
	}
	before := one.s.Tick()
	b.players[1] = nil
	b.must(8 * time.Second)
	b.players[1] = one
	b.start(2)
	b.must(14 * time.Second)
	for i := 1; i < 3; i++ {
		if len(restored[i]) != 1 || restored[i][0] < before+2*netcode.CommandWindow ||
			!host.g.Connected(i) || !b.players[i].g.Connected(0) || b.players[i].g.Behind() != 0 ||
			hashes[i].Tick != 1500 || hashes[i] != hashes[0] {
			t.Fatalf("guest %d restored %v, hashes %v", i, restored, hashes)
		}
	}
}

func TestHistoryExpired(t *testing.T) {
	for _, save := range []bool{false, true} {
		b := newTable(t, 2, netcode.Link{})
		b.configure = func(p *player, cfg *online.Config) {
			cfg.HistoryTicks = netcode.CommandWindow
			if save && cfg.Local == 0 {
				cfg.SaveSnapshot = func() ([]byte, error) { return []byte{1}, nil }
			}
		}
		b.start(0)
		b.must(10 * time.Second)
		b.start(1)
		if err := b.run(2 * time.Second); !errors.Is(err, online.ErrHistoryExpired) {
			t.Fatalf("save %v: %v", save, err)
		}
	}
}

func TestBadSnapshotRestoresGuest(t *testing.T) {
	for _, badHash := range []bool{false, true} {
		b := newTable(t, 2, netcode.Link{})
		var old uint64
		var loaded bool
		b.configure = func(p *player, cfg *online.Config) {
			cfg.HistoryTicks = netcode.CommandWindow
			cfg.SaveSnapshot = func() ([]byte, error) { return binary.BigEndian.AppendUint64(nil, p.toy.sum), nil }
			cfg.LoadSnapshot = func(data []byte) error {
				loaded, old = true, p.toy.sum
				p.toy.sum = binary.BigEndian.Uint64(data) + 1
				if !badHash {
					return errors.New("invalid snapshot")
				}
				return nil
			}
		}
		b.start(0)
		b.must(10 * time.Second)
		guest := b.start(1)
		err := b.run(2 * time.Second)
		if !loaded || err == nil || guest.toy.sum != old || guest.s.Tick() > rollback.DefaultMaxAhead+2 {
			t.Fatalf("bad hash %v: sum %d was %d, tick %d, %v", badHash, guest.toy.sum, old, guest.s.Tick(), err)
		}
	}
}

func TestMatchChecksBeforeJoining(t *testing.T) {
	for _, mismatch := range []online.Match{{Build: 2}, {Rules: 2}, {Content: 2}} {
		b := newTable(t, 2, netcode.Link{})
		b.configure = func(_ *player, cfg *online.Config) {
			if cfg.Local == 1 {
				cfg.Match = mismatch
			}
		}
		host, guest := b.start(0), b.start(1)
		if err := b.run(time.Second); !errors.Is(err, online.ErrMatchMismatch) {
			t.Fatalf("%+v: %v", mismatch, err)
		}
		if host.g.Connected(1) || guest.g.Connected(0) || guest.s.Tick() != 0 {
			t.Fatal("mismatched guest started")
		}
	}
}

func TestSlotRevokedBeforeReconnect(t *testing.T) {
	b := newTable(t, 2, netcode.Link{})
	allow := true
	b.configure = func(_ *player, cfg *online.Config) {
		cfg.Match = online.Match{Build: 7, Rules: 60, Content: 27}
		cfg.AllowJoin = func(player int) bool { return player == 1 && allow }
	}
	host, guest := b.start(0), b.start(1)
	b.must(time.Second)
	if !host.g.Connected(1) || !guest.g.Connected(0) {
		t.Fatal("guest not connected")
	}
	allow = false
	guest.end.Close()
	b.players[1] = nil
	b.must(3 * time.Second)
	b.start(1)
	if err := b.run(time.Second); !errors.Is(err, online.ErrJoinDenied) {
		t.Fatal(err)
	}
	if host.g.Connected(1) {
		t.Fatal("revoked guest joined")
	}
}

// cutter loses what the table's cut says.
type cutter struct {
	netcode.Transport
	b    *table
	from int
}

func (c cutter) Send(now time.Duration, to netip.AddrPort, b []byte) error {
	if c.b.cut != nil {
		for p, a := range c.b.addrs {
			if a == to && c.b.cut(c.from, p) {
				return nil
			}
		}
	}
	return c.Transport.Send(now, to, b)
}
