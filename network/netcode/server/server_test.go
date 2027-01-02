package server_test

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/netcode/online"
	"github.com/trogonengine/trogon/network/netcode/rollback"
	"github.com/trogonengine/trogon/network/netcode/server"
)

// toy sums every command with its tick and player.
type toy struct {
	core.BasePlugin
	s   *rollback.Session
	sum uint64
	// Optional diagnostic counts only confirmed inputs, never predictions.
	confirmed func(player int, tick uint64)
}

func (*toy) ID() string { return "test.toy" }

func (p *toy) Build(app *core.App) error {
	return app.AddSystem(core.FixedUpdate, core.System{Name: "test.toy", Run: func(*core.SystemCtx) {
		for i := range p.s.Players() {
			cmd := p.s.Command(i)
			if p.confirmed != nil && len(cmd) != 0 {
				tick := app.Clock().Tick()
				p.s.OnConfirmed(func() { p.confirmed(i, tick) })
			}
			for _, b := range cmd {
				p.sum = (p.sum^app.Clock().Tick())*131 + uint64(b) + uint64(i)
			}
		}
	}})
}

// newGame is the game of every slot, the server's too.
func newGame(slots, local int) (*core.App, *rollback.Session, *toy, error) {
	p := &toy{}
	app := core.NewApp(store.NewPlugin(), p)
	if err := app.Start(); err != nil {
		return nil, nil, nil, err
	}
	w, err := app.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay, StateHashInterval: -1})
	if err != nil {
		return nil, nil, nil, err
	}
	w.SetCheckpointResource(p, func() (func() error, error) {
		was := p.sum
		return func() error { p.sum = was; return nil }, nil
	})
	if err := w.AddStateHashSource("toy", func(h *core.StateHasher) { h.Uint64(p.sum) }); err != nil {
		return nil, nil, nil, err
	}
	p.s, err = rollback.New(rollback.Config{App: app, World: w, Players: slots, Local: local, Delay: 2, HashEvery: 8})
	return app, p.s, p, err
}

// client is a player on its own socket, driven in real time.
type client struct {
	app    *core.App
	s      *rollback.Session
	g      *online.Game
	toy    *toy
	udp    *netcode.UDP
	hashes map[uint64]uint64
}

func listen(t *testing.T) *netcode.UDP {
	t.Helper()
	u, err := netcode.ListenUDP("127.0.0.1:0")
	if err != nil {
		if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) {
			t.Skipf("no loopback UDP here: %v", err)
		}
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = u.Close() })
	return u
}

func TestRun(t *testing.T) {
	if testing.Short() {
		t.Skip("real-time UDP session")
	}
	serverKey := netcode.GenerateKey()
	players := []netcode.PrivateKey{netcode.GenerateKey(), netcode.GenerateKey()}
	keys := []netcode.PublicKey{serverKey.Public(), players[0].Public(), players[1].Public()}
	sockets := []*netcode.UDP{listen(t), listen(t)}
	addresses := map[int]netip.AddrPort{1: sockets[0].Addr(), 2: sockets[1].Addr()}

	ctx, stop := context.WithCancel(context.Background())
	ready := make(chan netip.AddrPort, 1)
	var logged []string
	var mu sync.Mutex
	result := make(chan error, 1)
	go func() {
		result <- server.Run(ctx, server.Config{
			Listen: "127.0.0.1:0", Key: serverKey, Protocol: "toy", Timeout: 2 * time.Second,
			Players: keys[1:],
			Game: func(slots int) (*core.App, *rollback.Session, error) {
				app, s, _, err := newGame(slots, 0)
				return app, s, err
			},
			Online: func(c *online.Config) { c.Match = online.Match{Build: 1} },
			Ready:  func(a netip.AddrPort) { ready <- a },
			Logf: func(f string, _ ...any) {
				mu.Lock()
				logged = append(logged, f)
				mu.Unlock()
			},
		})
	}()
	var host netip.AddrPort
	select {
	case host = <-ready:
	case err := <-result:
		t.Fatal(err)
	}
	addresses[0] = host

	clients := make([]*client, 2)
	for i := range clients {
		app, s, p, err := newGame(3, i+1)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = app.Shutdown() })
		end, err := netcode.NewEndpoint(sockets[i], netcode.Config{
			Key: players[i], Protocol: "toy", Timeout: 2 * time.Second,
			Authorize: func(k netcode.PublicKey) bool { return k == keys[1] || k == keys[2] },
		})
		if err != nil {
			t.Fatal(err)
		}
		c := &client{app: app, s: s, toy: p, udp: sockets[i], hashes: map[uint64]uint64{}}
		c.g, err = online.New(online.Config{
			Session: s, Endpoint: end, Keys: keys, Local: i + 1, Host: host, Match: online.Match{Build: 1},
			OnHash: func(h rollback.Hash) { c.hashes[h.Tick] = h.Hash },
			// When the server goes, the players go on without it.
			Migrate: &online.Migration{Address: func(p int) (netip.AddrPort, bool) { a, ok := addresses[p]; return a, ok }},
		})
		if err != nil {
			t.Fatal(err)
		}
		clients[i] = c
	}
	start := time.Now()
	play := func(d time.Duration, until func() bool) {
		t.Helper()
		frame := time.NewTicker(time.Second / 60)
		defer frame.Stop()
		for end := time.Now().Add(d); time.Now().Before(end) && !until(); <-frame.C {
			for i, c := range clients {
				now := time.Since(start)
				cmd := []byte{byte(i), byte(c.s.Tick() / 7)}
				if err := c.app.SetTickDriver(c.g.Driver(func() time.Duration { return now }, func() []byte { return cmd })); err != nil {
					t.Fatal(err)
				}
				c.app.Clock().RequestTicks(1)
				if err := c.app.FrameUpdate(0); err != nil {
					t.Fatal(i, err)
				}
			}
		}
	}
	both := func(f func(*client) bool) func() bool { return func() bool { return f(clients[0]) && f(clients[1]) } }
	play(5*time.Second, both(func(c *client) bool { return c.g.Connected(0) && c.s.Confirmed() > 120 }))
	if !clients[0].g.Connected(0) || !clients[1].g.Connected(0) {
		t.Fatal("the players did not join the server")
	}
	stop()
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	gone := time.Now()
	play(time.Second, both(func(c *client) bool { return !c.g.Connected(0) }))
	if clients[0].g.Connected(0) || clients[1].g.Connected(0) || time.Since(gone) > 500*time.Millisecond {
		t.Fatal("the players did not hear that the server left")
	}
	play(10*time.Second, func() bool {
		return clients[0].s.Leads() && clients[1].g.Connected(1) && clients[1].s.Confirmed() > clients[0].s.Known()-10
	})
	if !clients[0].s.Leads() || !clients[1].g.Connected(1) {
		t.Fatal("player 1 did not take over")
	}
	t.Logf("player 1 took over %v after the server left", time.Since(gone))
	play(time.Second, func() bool { return false })
	common := 0
	for tick, h := range clients[0].hashes {
		if other, ok := clients[1].hashes[tick]; ok {
			if other != h {
				t.Fatalf("the players differ after tick %d", tick)
			}
			common++
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if common < 20 || !strings.Contains(strings.Join(logged, "\n"), "connected") {
		t.Errorf("%d hashes in common; log %q", common, logged)
	}
}

// stalls is a system that stops the server once, and counts the ticks it runs
// in the 250 ms after.
type stalls struct {
	core.BasePlugin
	resumed time.Time
	burst   int
	stop    func()
}

func (*stalls) ID() string { return "test.stalls" }

func (p *stalls) Build(app *core.App) error {
	return app.AddSystem(core.FixedUpdate, core.System{Name: "test.stalls", Run: func(*core.SystemCtx) {
		switch tick := app.Clock().Tick(); {
		case p.resumed.IsZero():
			if tick >= 10 {
				time.Sleep(time.Second)
				p.resumed = time.Now()
			}
		case time.Since(p.resumed) < 250*time.Millisecond:
			p.burst++
		default:
			p.stop()
		}
	}})
}

// After a stall the server makes up for a moment only. The players waited for
// it, so in more ticks it would hear none of their commands.
func TestStall(t *testing.T) {
	listen(t) // skips where there is no UDP
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Second)
	defer stop()
	p := &stalls{stop: stop}
	err := server.Run(ctx, server.Config{
		Listen: "127.0.0.1:0", Key: netcode.GenerateKey(), Protocol: "toy",
		Players: []netcode.PublicKey{netcode.GenerateKey().Public()},
		Game: func(slots int) (*core.App, *rollback.Session, error) {
			app := core.NewApp(store.NewPlugin(), p)
			if err := app.Start(); err != nil {
				return nil, nil, err
			}
			w, err := app.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay, StateHashInterval: -1})
			if err != nil {
				return nil, nil, err
			}
			s, err := rollback.New(rollback.Config{App: app, World: w, Players: slots})
			return app, s, err
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if p.resumed.IsZero() || p.burst > 35 {
		t.Fatalf("%d ticks in the 250 ms after a stall of 1 s, want about 21", p.burst)
	}
}

func TestRunRefuses(t *testing.T) {
	game := func(int) (*core.App, *rollback.Session, error) { return nil, nil, errors.New("no") }
	k := netcode.GenerateKey()
	for _, c := range []server.Config{
		{Key: k, Players: []netcode.PublicKey{k.Public()}},
		{Key: k, Game: game},
		{Key: k, Game: game, Players: []netcode.PublicKey{k.Public()}, TickRate: -1},
		{Key: k, Game: game, Players: []netcode.PublicKey{k.Public()}, MaxPlayers: 2},
		{Key: k, Game: game, Players: []netcode.PublicKey{k.Public()}, Listen: "127.0.0.1:0"},
	} {
		if err := server.Run(context.Background(), c); err == nil {
			t.Errorf("%+v ran", c)
		}
	}
}
