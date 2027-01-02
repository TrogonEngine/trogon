package server_test

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/netcode/replicate"
	"github.com/trogonengine/trogon/network/netcode/server"
	"github.com/trogonengine/trogon/network/netcode/services/voice"
)

var transformID = world.Transform{}.Schema().ID

func layoutOf(app *core.App) (*replicate.Layout, error) {
	return replicate.NewLayout(app.MustResource[*world.Types](), replicate.Component{Name: "world.transform"})
}

// walkers is a game in which every command of a player moves the player's body
// by one metre. A crate stands at 5.
type walkers struct {
	loaded  bool
	entered chan uint8
	left    chan error
}

func (g *walkers) build() (server.WorldGame, error) {
	app := core.NewApp(store.NewPlugin())
	if err := app.Start(); err != nil {
		return server.WorldGame{}, err
	}
	w, err := app.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay, StateHashInterval: -1})
	if err != nil {
		return server.WorldGame{}, err
	}
	layout, err := layoutOf(app)
	if err != nil {
		return server.WorldGame{}, err
	}
	store, _ := world.StoreOf(w)
	var shown *replicate.Server
	spawn := func(n uint64, x float32, o replicate.Options) (world.Entity, error) {
		id := world.DeriveID(1, n)
		e, ok := store.Lookup(id)
		if !ok {
			if e, err = store.Spawn(id); err != nil {
				return e, err
			}
			if _, err := store.Add(e, transformID); err != nil {
				return e, err
			}
			store.Get(e, transformID).(*world.Transform).Position[0] = x
		}
		return e, shown.Track(e, o)
	}
	return server.WorldGame{
		App: app, World: w, Layout: layout, Radius: 100,
		Start: func(s *replicate.Server, loaded bool) error {
			g.loaded, shown = loaded, s
			_, err := spawn(1, 5, replicate.Options{})
			return err
		},
		Join: func(p *server.Player) error {
			p.SetView(mgl32.Vec3{})
			e, err := spawn(100+uint64(p.Number), 0, replicate.Options{Owner: p.Client})
			p.Data = e
			g.entered <- p.Number
			return err
		},
		Leave: func(p *server.Player, reason error) { g.left <- reason },
		Command: func(p *server.Player, command []byte, ok bool) {
			if ok && len(command) == 1 {
				store.Get(p.Data.(world.Entity), transformID).(*world.Transform).Position[0]++
				store.Touch()
			}
		},
		Hears: func(listener, talker *server.Player) bool { return true },
	}, nil
}

// visitor is a player's program.
type visitor struct {
	*testing.T
	end   *netcode.Endpoint
	peer  *netcode.Peer
	store world.Store
	view  *replicate.View
	start time.Time
	heard []byte
}

func visit(t *testing.T, address netip.AddrPort, key netcode.PublicKey) *visitor {
	t.Helper()
	app := core.NewApp(store.NewPlugin())
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Shutdown() })
	layout, err := layoutOf(app)
	if err != nil {
		t.Fatal(err)
	}
	v := &visitor{T: t, store: store.NewStore(app.MustResource[*world.Types]()), start: time.Now()}
	if v.end, err = netcode.NewEndpoint(listen(t), netcode.Config{Key: netcode.GenerateKey(), Protocol: "walkers"}); err != nil {
		t.Fatal(err)
	}
	if v.peer, err = v.end.Dial(0, address, key); err != nil {
		t.Fatal(err)
	}
	if v.view, err = replicate.NewView(replicate.ViewConfig{Store: v.store, Layout: layout, Peer: v.peer}); err != nil {
		t.Fatal(err)
	}
	return v
}

func (v *visitor) turn() {
	now := time.Since(v.start)
	v.end.Poll(now)
	if err := v.view.Receive(); err != nil {
		v.Fatal(err)
	}
	for b, ok := v.peer.RecvVoice(); ok; b, ok = v.peer.RecvVoice() {
		v.heard = append(v.heard, voice.TalkerOf(b))
	}
	v.view.Step()
	v.view.Send()
	v.end.Flush(now)
}

func (v *visitor) at(n uint64) float32 {
	e, ok := v.store.Lookup(world.DeriveID(1, n))
	if !ok {
		return -1
	}
	return v.store.Get(e, transformID).(*world.Transform).Position[0]
}

func until(t *testing.T, what string, vs []*visitor, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		for _, v := range vs {
			v.turn()
		}
		if ok() {
			return
		}
	}
	t.Fatalf("not in 5 seconds: %s", what)
}

// Two players meet on a server over real UDP, walk, talk and leave. The server
// stops, and the next one goes on with its world.
func TestRunWorld(t *testing.T) {
	listen(t) // skips without UDP
	file := filepath.Join(t.TempDir(), "world.save")
	key := netcode.GenerateKey()
	run := func(g *walkers) (netip.AddrPort, func() error) {
		ctx, stop := context.WithCancel(context.Background())
		ready, result := make(chan netip.AddrPort, 1), make(chan error, 1)
		g.entered, g.left = make(chan uint8, 8), make(chan error, 8)
		go func() {
			result <- server.RunWorld(ctx, server.WorldConfig{
				Listen: "127.0.0.1:0", MaxPlayers: 4, Key: key, Protocol: "walkers", Game: g.build, SaveFile: file,
				Authorize: func(netcode.PublicKey) bool { return true }, Ready: func(a netip.AddrPort) { ready <- a },
			})
		}()
		select {
		case a := <-ready:
			return a, func() error { stop(); return <-result }
		case err := <-result:
			stop()
			t.Fatal(err)
		}
		return netip.AddrPort{}, nil
	}

	g := &walkers{}
	address, stop := run(g)
	a := visit(t, address, key.Public())
	until(t, "the first player sees the crate", []*visitor{a}, func() bool { return a.at(1) == 5 && a.at(101) == 0 })
	b := visit(t, address, key.Public())
	both := []*visitor{a, b}
	until(t, "the players see each other", both, func() bool { return a.at(102) == 0 && b.at(101) == 0 })
	if g.loaded {
		t.Error("a new world counts as loaded")
	}

	tick, spoken := uint64(0), 0
	encoder := &voice.Encoder{Gate: -1}
	until(t, "the second player sees and hears the first", both, func() bool {
		if tick < 7 {
			tick++
			if err := a.peer.SendCommand(tick, []byte{1}); err != nil {
				t.Fatal(err)
			}
		}
		if spoken < 40 {
			spoken++
			encoder.Push(make([]float32, voice.Frame), func(p []byte) { _ = a.peer.SendVoice(p) })
		}
		return b.at(101) == 7 && len(b.heard) >= 10
	})
	if b.heard[0] != 1 || len(a.heard) != 0 {
		t.Errorf("the second hears player %d, and the first hears %d pieces of itself", b.heard[0], len(a.heard))
	}

	b.end.Close()
	select {
	case err := <-g.left:
		if !errors.Is(err, netcode.ErrPeerLeft) {
			t.Errorf("the player left with %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the server did not see the player leave")
	}
	if err := stop(); err != nil {
		t.Fatal(err)
	}
	until(t, "the player hears that the server stopped", []*visitor{a}, func() bool { return errors.Is(a.peer.Err(), netcode.ErrPeerLeft) })

	g = &walkers{}
	address, stop = run(g)
	c := visit(t, address, key.Public())
	until(t, "the world goes on where it was", []*visitor{c}, func() bool { return c.at(101) == 7 && c.at(1) == 5 })
	if !g.loaded {
		t.Error("the save was not loaded")
	}
	if err := stop(); err != nil {
		t.Fatal(err)
	}

	// A damaged save is not overwritten.
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func([]byte) []byte{
		"damaged":            func(b []byte) []byte { b[len(b)-1] ^= 1; return b },
		"cut off":            func(b []byte) []byte { return b[:12] },
		"no save":            func(b []byte) []byte { return []byte("hello") },
		"different protocol": func(b []byte) []byte { b[12]++; return b },
	} {
		bad := change(append([]byte(nil), data...))
		if err := os.WriteFile(file, bad, 0o600); err != nil {
			t.Fatal(err)
		}
		err := server.RunWorld(t.Context(), server.WorldConfig{
			Listen: "127.0.0.1:0", MaxPlayers: 1, Key: key, Protocol: "walkers", Game: (&walkers{}).build, SaveFile: file,
			Authorize: func(netcode.PublicKey) bool { return true },
		})
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
		if now, _ := os.ReadFile(file); string(now) != string(bad) {
			t.Errorf("%s: the file was changed", name)
		}
	}
}

func TestWorldConfig(t *testing.T) {
	good := server.WorldConfig{
		MaxPlayers: 1, Key: netcode.GenerateKey(), Authorize: func(netcode.PublicKey) bool { return true }, Game: (&walkers{}).build,
	}
	for name, change := range map[string]func(*server.WorldConfig){
		"no Game":      func(c *server.WorldConfig) { c.Game = nil },
		"no Authorize": func(c *server.WorldConfig) { c.Authorize = nil },
		"TickRate":     func(c *server.WorldConfig) { c.TickRate = -1 },
		"SendEvery":    func(c *server.WorldConfig) { c.SendEvery = 61 },
		"MaxPlayers":   func(c *server.WorldConfig) { c.MaxPlayers = 256 },
		"SaveEvery":    func(c *server.WorldConfig) { c.SaveEvery = -1 },
	} {
		c := good
		change(&c)
		if err := server.RunWorld(t.Context(), c); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
