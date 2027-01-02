package together_test

import (
	"fmt"
	"math"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/cmd/internal/together"
	"github.com/trogonengine/trogon/cmd/internal/tour"
	assetsplugin "github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/environment/worlds/terrain"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/exact/exacttest"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/scene/scenerender"
	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/netcode/online"
	"github.com/trogonengine/trogon/network/netcode/rollback"
	physicsplugin "github.com/trogonengine/trogon/simulation/physics"
)

const frame = time.Second / 60

// machine is one computer with a player at it.
type machine struct {
	app    *core.App
	game   *together.Plugin
	online *online.Game
	s      *rollback.Session
	hashes map[uint64]uint64
}

// party is a network with several of them.
type party struct {
	t    testing.TB
	seed uint64
	net  *netcode.Network
	priv []netcode.PrivateKey
	keys []netcode.PublicKey
	all  []*machine // nil for one that is off
	now  time.Duration
	port uint16

	walked []float64 // m, by player, as the host sees it
}

func newParty(t testing.TB, seed uint64, players int, link netcode.Link) *party {
	t.Helper()
	net, err := netcode.NewNetwork(seed, link)
	if err != nil {
		t.Fatal(err)
	}
	p := &party{t: t, seed: seed, net: net, all: make([]*machine, players), port: 100, walked: make([]float64, players)}
	for range players {
		k := netcode.GenerateKey()
		p.priv, p.keys = append(p.priv, k), append(p.keys, k.Public())
	}
	return p
}

func address(port uint16) netip.AddrPort { return netip.AddrPortFrom(netip.IPv4Unspecified(), port) }

// turnOn starts a player's machine, which knows nothing of the game so far.
func (p *party) turnOn(player int) *machine {
	p.t.Helper()
	src := assetsplugin.NewMemSource()
	for _, b := range tour.Assets() {
		if err := src.Put(b); err != nil {
			p.t.Fatal(err)
		}
	}
	m := &machine{game: together.NewPlugin(together.Config{Seed: p.seed, Players: len(p.all)}), hashes: map[uint64]uint64{}}
	m.app = core.NewApp(null.NewPlugin(null.Config{}), render.NewPlugin(render.Config{}),
		store.NewPlugin(), assetsplugin.NewPlugin(assetsplugin.Config{Source: src}),
		scenerender.NewPlugin(scenerender.Config{World: together.WorldName, Width: 64, Height: 36, Camera: together.Person(player).Camera}),
		physicsplugin.NewPlugin(), terrain.NewPlugin(together.Terrain()), m.game)
	if err := m.app.Start(); err != nil {
		p.t.Fatal(err)
	}
	p.t.Cleanup(func() { _ = m.app.Shutdown() }) // again, for one that was turned off
	p.port++
	port, cfg := p.port, netcode.Config{Key: p.priv[player], Protocol: "together test", Timeout: 2 * time.Second}
	if player == 0 {
		port, cfg.Authorize = 1, func(k netcode.PublicKey) bool { return slices.Contains(p.keys[1:], k) }
	}
	end, err := netcode.NewEndpoint(p.net.Port(address(port)), cfg)
	if err != nil {
		p.t.Fatal(err)
	}
	if err := m.game.Join(together.Seat{Endpoint: end, Keys: p.keys, Local: player, Host: address(1),
		Now: func() time.Duration { return p.now }, Command: m.game.Guide(player).Command,
		OnHash: func(h rollback.Hash) { m.hashes[h.Tick] = h.Hash }}); err != nil {
		p.t.Fatal(err)
	}
	g, _ := m.game.Game()
	m.online, m.s = g.Online, g.Session
	p.all[player] = m
	return m
}

// turnOff pulls the plug.
func (p *party) turnOff(player int) {
	p.t.Helper()
	if err := p.all[player].app.Shutdown(); err != nil {
		p.t.Error(err)
	}
	p.all[player] = nil
}

// feet returns where everyone stands, as the host knows.
func (p *party) feet() (at []mgl32.Vec3) {
	for i := range p.all {
		at = append(at, p.all[0].game.Feet(i))
	}
	return at
}

// play lets some time pass.
func (p *party) play(d time.Duration) {
	p.t.Helper()
	for until := p.now + d; p.now < until; p.now += frame {
		was := p.feet()
		for i, m := range p.all {
			if m == nil {
				continue
			}
			if err := m.app.Frame(frame); err != nil {
				p.t.Fatalf("player %d after %v: %v", i, p.now, err)
			}
		}
		for i, at := range p.feet() {
			p.walked[i] += math.Hypot(float64(at[0]-was[i][0]), float64(at[2]-was[i][2]))
		}
	}
}

// The exit test of M10, but for the second processor: two players walk the
// world of M8 over a link with 100 ms of delay and 5% loss. One leaves and comes
// back, and both end with the same state hash.
func TestTogether(t *testing.T) {
	link := netcode.Link{Delay: 100 * time.Millisecond, Jitter: 10 * time.Millisecond, Loss: 0.05, Duplicate: 0.01, Reorder: 0.01, ReorderDelay: 20 * time.Millisecond}
	seeds := []uint64{42, 1, 7}
	if testing.Short() {
		seeds = seeds[:1]
	}
	for _, seed := range seeds {
		t.Run(fmt.Sprint("seed ", seed), func(t *testing.T) {
			t.Parallel()
			p := newParty(t, seed, 2, link)
			host := p.turnOn(0)
			p.play(5 * time.Second)
			guest := p.turnOn(1)
			p.play(25 * time.Second)
			if guest.online.Behind() != 0 || !host.online.Connected(1) {
				t.Fatalf("the guest is %d ticks behind", guest.online.Behind())
			}

			p.turnOff(1)
			p.play(10 * time.Second)
			if host.online.Connected(1) {
				t.Fatal("the host did not notice that the guest is gone")
			}
			p.play(5 * time.Second)

			guest = p.turnOn(1)
			p.play(30 * time.Second)
			if guest.online.Behind() != 0 || !host.online.Connected(1) {
				t.Fatalf("the guest is not back, %d ticks behind", guest.online.Behind())
			}
			if p.walked[0] < 300 || p.walked[1] < 200 {
				t.Errorf("the players walked %.0f m", p.walked)
			}

			end := min(host.s.Confirmed(), guest.s.Confirmed()) / rollback.DefaultHashEvery * rollback.DefaultHashEvery
			if h := host.hashes[end]; h == 0 || h != guest.hashes[end] {
				t.Errorf("tick %d: hash %016x at the host, %016x at the guest", end, h, guest.hashes[end])
			}
			t.Logf("walked %.0f m, tick %d: hash %016x; host %+v, guest %+v", p.walked, end, host.hashes[end], host.s.Stats(), guest.s.Stats())
		})
	}
}

// A friend who comes late in a long game, with a program that knows nothing of
// it, is let in and ends with the same state.
func TestTogetherLate(t *testing.T) {
	if testing.Short() {
		t.Skip("plays for more than two minutes of the game's time")
	}
	t.Parallel()
	p := newParty(t, 42, 2, netcode.Link{Delay: 20 * time.Millisecond})
	host := p.turnOn(0)
	p.play((online.DefaultHistoryTicks + 60) * frame)
	guest := p.turnOn(1)
	p.play(10 * time.Second)
	if guest.online.Behind() != 0 || !host.online.Connected(1) {
		t.Fatalf("the guest is %d ticks behind", guest.online.Behind())
	}
	end := min(host.s.Confirmed(), guest.s.Confirmed()) / rollback.DefaultHashEvery * rollback.DefaultHashEvery
	if h := host.hashes[end]; h == 0 || h != guest.hashes[end] {
		t.Errorf("tick %d: hash %016x at the host, %016x at the guest", end, h, guest.hashes[end])
	}
}

// What it costs to take back a prediction: put back a checkpoint and simulate
// so many ticks again, with new checkpoints on the way, taken into the old
// ones, and state hashes as often as a session takes them.
func BenchmarkRollback(b *testing.B) {
	for _, n := range []int{1, 8, 33} {
		b.Run(fmt.Sprint(n, " ticks"), func(b *testing.B) {
			p := newParty(b, 42, 2, netcode.Link{})
			m := p.turnOn(0)
			p.play(5 * time.Second)
			w, _ := m.app.World(together.WorldName)
			if err := m.app.SetTickDriver(func(_ int, ticks core.Ticks) error {
				saved, err := w.CheckpointResources()
				if err != nil {
					return err
				}
				at := m.app.Clock().Tick()
				spare := make([]*core.ResourceCheckpoint, n/rollback.DefaultEvery+1)
				for b.Loop() {
					if err := w.RestoreResources(saved); err != nil {
						return err
					}
					ticks.Rewind(at)
					for i := range n {
						if err := ticks.Run(1); err != nil {
							return err
						}
						if i%rollback.DefaultEvery == 0 {
							k := i / rollback.DefaultEvery
							if spare[k], err = w.CheckpointResourcesInto(spare[k]); err != nil {
								return err
							}
							if m.app.Clock().Tick()%rollback.DefaultHashEvery == 0 {
								w.StateHash()
							}
						}
					}
				}
				return nil
			}); err != nil {
				b.Fatal(err)
			}
			if err := m.app.FrameUpdate(0); err != nil {
				b.Fatal(err)
			}
		})
	}
}

// Everyone ends with the same state hash, whatever the processor. What makes
// the commands may differ, as people do.
func TestSameOnEveryProcessor(t *testing.T) {
	const pkg = "github.com/trogonengine/trogon/cmd/internal/together."
	exacttest.Check(t, []string{"."}, pkg+"(*Guide).Command", pkg+"(*Guide).find", pkg+"(*Plugin).Keyboard.func1", pkg+"turn")
}
