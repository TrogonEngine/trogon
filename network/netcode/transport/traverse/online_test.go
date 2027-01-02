package traverse_test

import (
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/netcode/online"
	"github.com/trogonengine/trogon/network/netcode/rollback"
	"github.com/trogonengine/trogon/network/netcode/transport/traverse"
)

type toy struct {
	core.BasePlugin
	s   *rollback.Session
	sum uint64
}

func (*toy) ID() string { return "test.toy" }

func (p *toy) Build(app *core.App) error {
	return app.AddSystem(core.FixedUpdate, core.System{Name: "test.toy", Run: func(*core.SystemCtx) {
		for i := range p.s.Players() {
			for _, b := range p.s.Command(i) {
				p.sum = (p.sum^app.Clock().Tick())*131 + uint64(b) + uint64(i)
			}
		}
	}})
}

type player struct {
	*peer
	app    *core.App
	s      *rollback.Session
	g      *online.Game
	hashes map[uint64]uint64
}

// A host and two guests, each behind a NAT, play through an introducer. The
// guest behind a symmetric NAT reaches the host through the relay, the other
// directly. The sessions do not know.
func TestOnlineThroughNATs(t *testing.T) {
	l := newLab(t, true)
	tok := l.token(roomA)
	keys := []netcode.PrivateKey{netcode.GenerateKey(), netcode.GenerateKey(), netcode.GenerateKey()}
	var public []netcode.PublicKey
	players := make([]*player, 3)
	for i, symmetric := range []bool{false, false, true} {
		c, err := traverse.NewClient(l.nat(symmetric).Host(), traverse.ClientConfig{Server: serverAddr, Token: tok, Key: keys[i].Public()})
		if err != nil {
			t.Fatal(err)
		}
		players[i] = &player{peer: &peer{c: c, key: keys[i].Public()}, hashes: map[uint64]uint64{}}
		public = append(public, keys[i].Public())
	}
	l.run(time.Second, players[0].peer, players[1].peer, players[2].peer)
	host, ok := players[1].c.Peer(public[0])
	if !ok {
		t.Fatal("the guests do not know the host")
	}
	for i, p := range players {
		toy := &toy{}
		p.app = core.NewApp(store.NewPlugin(), toy)
		if err := p.app.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = p.app.Shutdown() })
		w, err := p.app.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay, StateHashInterval: -1})
		if err != nil {
			t.Fatal(err)
		}
		w.SetCheckpointResource(toy, func() (func() error, error) {
			was := toy.sum
			return func() error { toy.sum = was; return nil }, nil
		})
		if err := w.AddStateHashSource("toy", func(h *core.StateHasher) { h.Uint64(toy.sum) }); err != nil {
			t.Fatal(err)
		}
		if p.s, err = rollback.New(rollback.Config{App: p.app, World: w, Players: 3, Local: i, Delay: 2, HashEvery: 8}); err != nil {
			t.Fatal(err)
		}
		toy.s = p.s
		cfg := netcode.Config{Key: keys[i], Protocol: "toy", Timeout: 2 * time.Second}
		if i == 0 {
			cfg.Authorize = func(netcode.PublicKey) bool { return true }
		}
		end, err := netcode.NewEndpoint(p.c, cfg)
		if err != nil {
			t.Fatal(err)
		}
		hashes := p.hashes
		if p.g, err = online.New(online.Config{Session: p.s, Endpoint: end, Keys: public, Local: i, Host: host,
			OnHash: func(h rollback.Hash) { hashes[h.Tick] = h.Hash }}); err != nil {
			t.Fatal(err)
		}
	}
	for frame := range 600 {
		l.now += time.Second / 60
		if _, _, ok := l.server.Receive(l.now, make([]byte, netcode.MaxDatagram)); ok {
			t.Fatal("the introducer passed a datagram on")
		}
		for i, p := range players {
			now, cmd := l.now, []byte{byte(i), byte(frame / 10)}
			if err := p.app.SetTickDriver(p.g.Driver(func() time.Duration { return now }, func() []byte { return cmd })); err != nil {
				t.Fatal(err)
			}
			p.app.Clock().RequestTicks(1)
			if err := p.app.FrameUpdate(0); err != nil {
				t.Fatal(i, err)
			}
		}
	}
	for i := 1; i < 3; i++ {
		if !players[i].g.Connected(0) || !players[0].g.Connected(i) {
			t.Fatalf("guest %d does not play", i)
		}
	}
	if r := players[1].c.Route(host); r != traverse.Direct {
		t.Errorf("guest 1 goes %v", r)
	}
	if r := players[2].c.Route(host); r != traverse.Relayed {
		t.Errorf("guest 2 goes %v", r)
	}
	common := 0
	for tick, h := range players[0].hashes {
		for _, g := range players[1:] {
			if other, ok := g.hashes[tick]; ok {
				if other != h {
					t.Fatalf("they differ after tick %d", tick)
				}
				common++
			}
		}
	}
	if common < 100 {
		t.Errorf("%d hashes compared", common)
	}
	t.Logf("relayed %d datagrams; %+v", l.server.Stats().Relayed, l.server.Stats())
}
