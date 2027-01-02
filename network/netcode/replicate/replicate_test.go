package replicate_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"net/netip"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/netcode/replicate"
)

const (
	tickTime  = time.Second / 60
	sendEvery = 3
)

var (
	transformID = world.Transform{}.Schema().ID
	nameID      = world.Name{}.Schema().ID
	hostAddress = netip.MustParseAddrPort("10.0.0.1:1000")
)

// bench is a server and its players on a simulated link, in virtual time.
type bench struct {
	testing.TB
	now     time.Duration
	tick    uint64
	types   *world.Types
	layout  *replicate.Layout
	net     *netcode.Network
	end     *netcode.Endpoint
	store   world.Store
	server  *replicate.Server
	players []*player
	next    uint64
}

type player struct {
	end    *netcode.Endpoint
	peer   *netcode.Peer
	client *replicate.Client
	store  world.Store
	view   *replicate.View
	each   func() // in every tick, after Receive
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func newBench(t testing.TB, link netcode.Link, players int, config func(*replicate.ServerConfig)) *bench {
	b := &bench{TB: t, types: world.NewTypes(), net: must(netcode.NewNetwork(7, link))}
	for _, ct := range world.EngineTypes() {
		if err := b.types.Add(ct); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.types.Add(world.Define(worldtest.NewArrays())); err != nil {
		t.Fatal(err)
	}
	b.layout = must(replicate.NewLayout(b.types, replicate.Component{Name: "world.transform"},
		replicate.Component{Name: "world.parent"}, replicate.Component{Name: "world.name", OwnerOnly: true}, replicate.Component{Name: "worldtest.arrays"}))
	b.store = store.NewStore(b.types)
	c := replicate.ServerConfig{Store: b.store, Layout: b.layout, Radius: 50}
	if config != nil {
		config(&c)
	}
	b.server = must(replicate.NewServer(c))
	b.end = must(netcode.NewEndpoint(b.net.Port(hostAddress), netcode.Config{
		Key: netcode.GenerateKey(), MaxPeers: max(players, 4), Authorize: func(netcode.PublicKey) bool { return true },
	}))
	for i := range players {
		b.join(i)
	}
	return b
}

func (b *bench) join(i int) *player {
	b.Helper()
	p := &player{store: store.NewStore(b.types)}
	address := netip.AddrPortFrom(netip.MustParseAddr("10.0.1.1"), uint16(2000+i))
	p.end = must(netcode.NewEndpoint(b.net.Port(address), netcode.Config{Key: netcode.GenerateKey()}))
	p.peer = must(p.end.Dial(b.now, hostAddress, b.end.PublicKey()))
	p.view = must(replicate.NewView(replicate.ViewConfig{Store: p.store, Layout: b.layout, Peer: p.peer}))
	b.players = append(b.players, p)
	for range 600 {
		b.step(nil)
		for e, ok := b.end.NextEvent(); ok; e, ok = b.end.NextEvent() {
			if e.Kind == netcode.EventConnected {
				p.client = b.server.Add(e.Peer)
			}
		}
		if p.client != nil && p.peer.Connected() {
			return p
		}
	}
	b.Fatal("no connection")
	return nil
}

func (b *bench) step(work func()) {
	b.Helper()
	b.now += tickTime
	b.tick++
	b.end.Poll(b.now)
	b.server.Receive()
	if work != nil {
		work()
	}
	b.store.Propagate()
	if b.tick%sendEvery == 0 {
		if err := b.server.Send(b.tick); err != nil {
			b.Fatal(err)
		}
	}
	b.end.Flush(b.now)
	for _, p := range b.players {
		p.end.Poll(b.now)
		if err := p.view.Receive(); err != nil {
			b.Fatal(err)
		}
		if p.each != nil {
			p.each()
		}
		p.view.Step()
		p.view.Send()
		p.end.Flush(b.now)
	}
}

func (b *bench) run(ticks int) {
	b.Helper()
	for range ticks {
		b.step(nil)
	}
}

func (b *bench) spawn(at mgl32.Vec3, o replicate.Options) world.Entity {
	b.Helper()
	b.next++
	e := must(b.store.Spawn(world.DeriveID(9, b.next)))
	must(b.store.Add(e, transformID))
	b.place(e, at)
	if err := b.server.Track(e, o); err != nil {
		b.Fatal(err)
	}
	return e
}

func (b *bench) place(e world.Entity, at mgl32.Vec3) {
	b.store.Get(e, transformID).(*world.Transform).Position = at
	b.store.Touch()
}

func (b *bench) name(e world.Entity, s string) {
	n := b.store.Get(e, nameID)
	if n == nil {
		n = must(b.store.Add(e, nameID))
	}
	*n.(*world.Name) = world.Name{Text: core.MustText(s)}
}

func (b *bench) at(p *player, e world.Entity) (mgl32.Vec3, bool) {
	x, ok := p.store.Lookup(b.store.ID(e))
	if !ok {
		return mgl32.Vec3{}, false
	}
	t, _ := p.store.Get(x, transformID).(*world.Transform)
	if t == nil {
		return mgl32.Vec3{}, false
	}
	return t.Position, true
}

func state(s world.Store, id uuid.UUID, c core.ComponentID, types *world.Types) string {
	e, ok := s.Lookup(id)
	if !ok {
		return "no entity"
	}
	p := s.Get(e, c)
	if p == nil {
		return "none"
	}
	ct, _ := types.ByID(c)
	return fmt.Sprintf("%x", ct.AppendState(p, nil, core.SnapshotPersist))
}

// Whatever changes, moves, comes and goes on a bad link, every player ends up
// with exactly what the player may see.
func TestConverges(t *testing.T) {
	for seed := range uint64(6) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			link := netcode.Link{Delay: 60 * time.Millisecond, Jitter: 30 * time.Millisecond, Loss: .2, Duplicate: .05}
			b := newBench(t, link, 3, func(c *replicate.ServerConfig) { c.BytesPerSend = 1500 })
			rng := rand.New(rand.NewPCG(seed, 1))
			var all []world.Entity
			somewhere := func() mgl32.Vec3 { return mgl32.Vec3{rng.Float32()*200 - 100, 0, rng.Float32()*200 - 100} }
			someone := func() *replicate.Client {
				if i := rng.IntN(6); i < 3 {
					return b.players[i].client
				}
				return nil
			}
			for range 600 {
				b.step(func() {
					for range 4 {
						if len(all) < 60 {
							all = append(all, b.spawn(somewhere(), replicate.Options{Owner: someone()}))
							continue
						}
						i := rng.IntN(len(all))
						e := all[i]
						switch rng.IntN(8) {
						case 0:
							if err := b.store.Destroy(e); err != nil {
								t.Fatal(err)
							}
							all = append(all[:i], all[i+1:]...)
						case 1:
							if err := b.server.Track(e, replicate.Options{Owner: someone()}); err != nil {
								t.Fatal(err)
							}
						case 2:
							b.name(e, fmt.Sprint(rng.IntN(100)))
						case 3:
							if b.store.Has(e, nameID) {
								if err := b.store.Remove(e, nameID); err != nil {
									t.Fatal(err)
								}
							}
						case 4:
							b.players[rng.IntN(3)].client.SetView(somewhere())
						case 5:
							b.server.Untrack(e)
							if err := b.server.Track(e, replicate.Options{Owner: someone()}); err != nil {
								t.Fatal(err)
							}
						default:
							b.place(e, somewhere())
						}
					}
				})
			}
			owner := map[world.Entity]int{}
			for i, e := range all {
				o := replicate.Options{}
				owner[e] = i%4 - 1
				if i%4 > 0 {
					o.Owner = b.players[i%4-1].client
				}
				if err := b.server.Track(e, o); err != nil {
					t.Fatal(err)
				}
				// Clear of the band in which it depends on the past.
				if i%2 == 0 {
					b.place(e, mgl32.Vec3{float32(i), 0, 0})
				} else {
					b.place(e, mgl32.Vec3{300, 0, float32(i)})
				}
			}
			for _, p := range b.players {
				p.client.SetView(mgl32.Vec3{})
			}
			b.run(400)
			for i, p := range b.players {
				seen := 0
				for j, e := range all {
					id := b.store.ID(e)
					if j%2 == 1 && owner[e] != i || j%2 == 0 && j > 50 && owner[e] != i {
						if _, ok := p.store.Lookup(id); ok && j%2 == 1 {
							t.Errorf("player %d still sees entity %d", i, j)
						}
						if j%2 == 0 {
							if _, ok := p.store.Lookup(id); ok {
								seen++
							}
						}
						continue
					}
					seen++
					if got, want := state(p.store, id, transformID, b.types), state(b.store, id, transformID, b.types); got != want {
						t.Errorf("player %d, entity %d: transform %s, want %s", i, j, got, want)
					}
					want := "none"
					if owner[e] == i {
						want = state(b.store, id, nameID, b.types)
					}
					if got := state(p.store, id, nameID, b.types); got != want {
						t.Errorf("player %d, entity %d of %d: name %s, want %s", i, j, owner[e], got, want)
					}
				}
				if p.store.Len() != seen || p.view.Len() != seen {
					t.Errorf("player %d has %d entities and sees %d, want %d", i, p.store.Len(), p.view.Len(), seen)
				}
			}
		})
	}
}

// Players get nothing about what they may not see.
func TestInterest(t *testing.T) {
	hidden := map[world.Entity]bool{}
	b := newBench(t, netcode.Link{}, 1, func(c *replicate.ServerConfig) {
		c.Visible = func(_ *replicate.Client, e world.Entity) bool { return !hidden[e] }
	})
	p := b.players[0]
	near, far := b.spawn(mgl32.Vec3{10, 0, 0}, replicate.Options{}), b.spawn(mgl32.Vec3{60, 0, 0}, replicate.Options{})
	always := b.spawn(mgl32.Vec3{900, 0, 0}, replicate.Options{Always: true})
	wall := b.spawn(mgl32.Vec3{5, 0, 0}, replicate.Options{})
	hidden[wall] = true
	secret := must(b.store.Spawn(world.DeriveID(1, 1))) // never tracked
	b.name(near, "secret")
	see := func(want ...world.Entity) {
		t.Helper()
		b.run(12)
		for _, e := range want {
			if _, ok := p.store.Lookup(b.store.ID(e)); !ok {
				t.Errorf("entity %v is not shown", e)
			}
		}
		if p.store.Len() != len(want) {
			t.Errorf("the player has %d entities, want %d", p.store.Len(), len(want))
		}
		if _, ok := p.store.Lookup(b.store.ID(secret)); ok {
			t.Error("an entity that is not tracked was sent")
		}
	}
	see(always)
	p.client.SetView(mgl32.Vec3{})
	see(always, near)
	if got := state(p.store, b.store.ID(near), nameID, b.types); got != "none" {
		t.Errorf("the owner's component went to someone else: %s", got)
	}
	p.client.SetView(mgl32.Vec3{20, 0, 0})
	see(always, near, far)
	p.client.SetView(mgl32.Vec3{0, 0, 0}) // 60 away, less than 1.25 times 50
	see(always, near, far)
	p.client.SetView(mgl32.Vec3{-5, 0, 0})
	see(always, near)
	hidden[wall], hidden[near] = false, true
	see(always, wall)
	b.server.Untrack(always)
	see(wall)
}

// The players have the scene themselves. What was destroyed in it before they
// came or out of their sight is gone for them too.
func TestScene(t *testing.T) {
	b := newBench(t, netcode.Link{}, 0, nil)
	door := b.spawn(mgl32.Vec3{10, 0, 0}, replicate.Options{Scene: true})
	wall := b.spawn(mgl32.Vec3{400, 0, 0}, replicate.Options{Scene: true})
	id, wallID := b.store.ID(door), b.store.ID(wall)
	join := func(i int) *player {
		p := b.join(i)
		must(p.store.Spawn(id))
		must(p.store.Spawn(wallID))
		p.client.SetView(mgl32.Vec3{})
		return p
	}
	has := func(p *player, id uuid.UUID) bool { _, ok := p.store.Lookup(id); return ok }
	first := join(0)
	b.run(12)
	if got, ok := b.at(first, door); !ok || got != (mgl32.Vec3{10, 0, 0}) {
		t.Errorf("the door is at %v, %v", got, ok)
	}
	first.client.SetView(mgl32.Vec3{0, 0, 900})
	b.run(12)
	if !has(first, id) || first.view.Len() != 0 {
		t.Error("an entity of the scene must stay when it is out of sight")
	}
	if err := b.store.Destroy(wall); err != nil {
		t.Fatal(err)
	}
	second := join(1)
	b.run(12)
	if has(first, wallID) || has(second, wallID) || !has(second, id) {
		t.Error("the players do not know which part of the scene is gone")
	}
}

// Something of the scene is destroyed while the news that it is out of sight
// are still under way.
func TestSceneHiddenThenGone(t *testing.T) {
	b := newBench(t, netcode.Link{Delay: 100 * time.Millisecond}, 1, nil)
	p := b.players[0]
	e := b.spawn(mgl32.Vec3{}, replicate.Options{Scene: true})
	id := b.store.ID(e)
	must(p.store.Spawn(id))
	p.client.SetView(mgl32.Vec3{})
	b.run(60)
	p.client.SetView(mgl32.Vec3{900, 0, 0})
	b.run(sendEvery)
	if err := b.store.Destroy(e); err != nil {
		t.Fatal(err)
	}
	b.run(60)
	if _, ok := p.store.Lookup(id); ok {
		t.Error("the player still has it")
	}
}

// Something of the scene is destroyed after the player confirmed that it is out
// of sight, before the next Send or later.
func TestSceneGoneAfterHidden(t *testing.T) {
	for ticks := range 24 {
		b := newBench(t, netcode.Link{Delay: 20 * time.Millisecond}, 1, nil)
		p := b.players[0]
		e := b.spawn(mgl32.Vec3{}, replicate.Options{Scene: true})
		id := b.store.ID(e)
		must(p.store.Spawn(id))
		p.client.SetView(mgl32.Vec3{})
		b.run(60)
		p.client.SetView(mgl32.Vec3{900, 0, 0})
		b.run(ticks)
		if err := b.store.Destroy(e); err != nil {
			t.Fatal(err)
		}
		b.run(60)
		if _, ok := p.store.Lookup(id); ok {
			t.Errorf("destroyed %d ticks after it went out of sight, the player still has it", ticks)
		}
	}
}

// Someone who enters or leaves a vehicle is never shown at a place that is
// relative to the wrong one of the two.
func TestParentChange(t *testing.T) {
	b := newBench(t, netcode.Link{Delay: 40 * time.Millisecond}, 1, nil)
	p := b.players[0]
	p.client.SetView(mgl32.Vec3{})
	car := b.spawn(mgl32.Vec3{8, 0, 0}, replicate.Options{})
	walker := b.spawn(mgl32.Vec3{4, 0, 0}, replicate.Options{})
	seat := mgl32.Vec3{0, 1, 0}
	parentID := world.Parent{}.Schema().ID
	x, inside := float32(4), false
	check := func() {
		t.Helper()
		e, ok := p.store.Lookup(b.store.ID(walker))
		if !ok {
			t.Fatal("the walker is gone")
		}
		at, _ := b.at(p, walker)
		riding := false
		if q, _ := p.store.Get(e, parentID).(*world.Parent); q != nil {
			riding = q.Entity == b.store.ID(car)
		}
		if riding && at != seat {
			t.Errorf("tick %d: in the car at %v, want %v", b.tick, at, seat)
		}
		if !riding && (at[1] != 0 || at[0] < 4 || at[0] > 12) {
			t.Errorf("tick %d: on foot at %v", b.tick, at)
		}
		inside = riding
	}
	walk := func(ticks int) {
		for range ticks {
			b.step(func() { x += .02; b.place(walker, mgl32.Vec3{x, 0, 0}) })
			check()
		}
	}
	b.run(30)
	for range 3 {
		walk(30)
		b.step(func() {
			must(b.store.Add(walker, parentID)).(*world.Parent).Entity = b.store.ID(car)
			b.store.HierarchyChanged()
			b.place(walker, seat)
		})
		check()
		for range 30 {
			b.step(nil)
			check()
		}
		if !inside {
			t.Fatal("the walker is not in the car")
		}
		b.step(func() {
			if err := b.store.Remove(walker, parentID); err != nil {
				t.Fatal(err)
			}
			x += 1
			b.place(walker, mgl32.Vec3{x, 0, 0})
		})
		check()
		walk(30)
		if inside {
			t.Fatal("the walker is still in the car")
		}
	}
}

// world returns where a player's program shows an entity, in the world.
func (b *bench) world(p *player, e world.Entity) (mgl32.Vec3, bool) {
	p.store.Propagate()
	x, ok := p.store.Lookup(b.store.ID(e))
	if !ok {
		return mgl32.Vec3{}, false
	}
	g, _ := p.store.Get(x, world.GlobalTransform{}.Schema().ID).(*world.GlobalTransform)
	if g == nil {
		return mgl32.Vec3{}, false
	}
	return g.Position, true
}

func (b *bench) board(e, parent world.Entity) {
	b.Helper()
	p, _ := b.store.Get(e, world.ParentComponentID).(*world.Parent)
	if p == nil {
		p = must(b.store.Add(e, world.ParentComponentID)).(*world.Parent)
	}
	p.Entity = b.store.ID(parent)
	b.store.HierarchyChanged()
}

// A player who sees something also has what it is on, even out of reach. What
// is on something hidden is hidden too, unless it is the player's own.
func TestParentOutOfSight(t *testing.T) {
	hidden := map[world.Entity]bool{}
	b := newBench(t, netcode.Link{Delay: 30 * time.Millisecond}, 1, func(c *replicate.ServerConfig) {
		c.Visible = func(_ *replicate.Client, e world.Entity) bool { return !hidden[e] }
	})
	p := b.players[0]
	fleet := b.spawn(mgl32.Vec3{600, 0, 0}, replicate.Options{})
	ship := b.spawn(mgl32.Vec3{-30, 0, 0}, replicate.Options{})
	sailor := b.spawn(mgl32.Vec3{-30, 2, 0}, replicate.Options{})
	b.board(sailor, ship)
	b.board(ship, fleet)
	for i := range 300 { // nearer, so they would come first
		b.spawn(mgl32.Vec3{500 + float32(i)*.1, 0, 0}, replicate.Options{})
	}
	p.client.SetView(mgl32.Vec3{500, 0, 0})
	see := func(want bool) {
		t.Helper()
		for range 90 {
			b.step(nil)
			if at, ok := b.world(p, sailor); ok && at != (mgl32.Vec3{540, 2, 0}) {
				t.Fatalf("tick %d: the sailor is at %v", b.tick, at)
			}
		}
		for _, e := range []world.Entity{fleet, ship, sailor} {
			if _, ok := b.world(p, e); ok != want {
				t.Fatalf("shown is %v, want %v", ok, want)
			}
		}
	}
	see(true)
	hidden[ship] = true
	see(false)
	hidden[ship] = false
	see(true)
	p.client.SetView(mgl32.Vec3{400, 0, 0})
	see(false)
	hidden[ship] = true
	must(0, b.server.Track(sailor, replicate.Options{Owner: p.client}))
	see(true)
}

// Crews change ships, and ships come, go and sink on a bad link. Nobody is
// ever shown on a ship that the player does not have, or at a place that belongs
// to another ship.
func TestParentsConverge(t *testing.T) {
	for seed := range uint64(12) {
		link := netcode.Link{Delay: 60 * time.Millisecond, Jitter: 30 * time.Millisecond, Loss: .2, Duplicate: .05}
		hidden := map[world.Entity]bool{}
		b := newBench(t, link, 2, func(c *replicate.ServerConfig) {
			c.BytesPerSend = 1200 + int(seed%3)*400
			c.Visible = func(_ *replicate.Client, e world.Entity) bool { return !hidden[e] }
		})
		rng := rand.New(rand.NewPCG(seed, 2))
		// The scale travels with the place, and says on which ship that is.
		place := func(e world.Entity, ship int) {
			b.place(e, mgl32.Vec3{rng.Float32() * 5, 0, rng.Float32() * 5})
			b.store.Get(e, transformID).(*world.Transform).Scale[0] = float32(ship + 1)
		}
		var ships, crew []world.Entity
		number := map[uuid.UUID]int{}
		launch := func() world.Entity {
			e := b.spawn(mgl32.Vec3{rng.Float32()*160 - 80, 0, 0}, replicate.Options{})
			number[b.store.ID(e)] = len(number) + 1
			return e
		}
		for range 6 {
			ships = append(ships, launch())
		}
		on := func(e world.Entity) int {
			q, _ := b.store.Get(e, world.ParentComponentID).(*world.Parent)
			if q == nil {
				return 0
			}
			return number[q.Entity]
		}
		move := func(e world.Entity) {
			if i := rng.IntN(len(ships) + 1); i < len(ships) {
				b.board(e, ships[i])
			} else if b.store.Has(e, world.ParentComponentID) {
				must(0, b.store.Remove(e, world.ParentComponentID))
			}
			place(e, on(e))
		}
		for range 30 {
			e := b.spawn(mgl32.Vec3{}, replicate.Options{})
			move(e)
			crew = append(crew, e)
		}
		act := func() {
			switch rng.IntN(8) {
			case 0, 1:
				b.players[rng.IntN(2)].client.SetView(mgl32.Vec3{rng.Float32()*160 - 80, 0, 0})
			case 2:
				hidden[ships[rng.IntN(len(ships))]] = rng.IntN(3) == 0
			case 3:
				i := rng.IntN(len(ships))
				old := b.store.ID(ships[i])
				must(0, b.store.Destroy(ships[i]))
				ships[i] = launch()
				for j, e := range crew {
					if on(e) != number[old] {
						continue
					}
					if rng.IntN(2) == 0 { // it goes down with the ship
						must(0, b.store.Destroy(e))
						crew[j] = b.spawn(mgl32.Vec3{}, replicate.Options{})
						e = crew[j]
					}
					move(e)
				}
			default:
				move(crew[rng.IntN(len(crew))])
			}
		}
		check := func() {
			for i, p := range b.players {
				for j := range p.store.Len() {
					e := p.store.At(j)
					ship := 0
					if q, _ := p.store.Get(e, world.ParentComponentID).(*world.Parent); q != nil {
						ship = number[q.Entity]
						if _, ok := p.store.Lookup(q.Entity); !ok {
							t.Fatalf("seed %d, tick %d: player %d sees someone on ship %d without the ship", seed, b.tick, i, ship)
						}
					}
					at := p.store.Get(e, transformID).(*world.Transform).Scale[0] - 1
					if number[p.store.ID(e)] == 0 && at != float32(ship) {
						t.Fatalf("seed %d, tick %d: player %d sees someone of ship %g on ship %d", seed, b.tick, i, at, ship)
					}
				}
			}
		}
		for i := range 900 {
			b.step(func() {
				for _, e := range crew {
					if rng.IntN(4) == 0 {
						place(e, on(e))
					}
				}
				if i%4 == 0 {
					act()
				}
			})
			check()
		}
		for _, e := range ships {
			hidden[e] = false
		}
		for _, p := range b.players {
			p.client.SetView(mgl32.Vec3{900, 0, 0})
		}
		b.run(200)
		for i, p := range b.players {
			if p.store.Len() != 0 {
				t.Errorf("seed %d: player %d still sees %d entities", seed, i, p.store.Len())
			}
			p.client.SetView(mgl32.Vec3{})
		}
		for i, e := range ships {
			b.place(e, mgl32.Vec3{float32(i), 0, 0})
		}
		for _, e := range crew {
			b.store.Get(e, transformID).(*world.Transform).Position[0] = 0
		}
		b.run(200)
		for i, p := range b.players {
			if want := len(ships) + len(crew); p.store.Len() != want {
				t.Errorf("seed %d: player %d sees %d entities, want %d", seed, i, p.store.Len(), want)
			}
			for _, e := range append(crew, ships...) {
				id := b.store.ID(e)
				for _, c := range []core.ComponentID{transformID, world.ParentComponentID} {
					if got, want := state(p.store, id, c, b.types), state(b.store, id, c, b.types); got != want {
						t.Fatalf("seed %d: player %d has component %d as %s, want %s", seed, i, c, got, want)
					}
				}
			}
		}
	}
}

// A lost state does not separate the place of someone who boards or leaves a
// vehicle from the parent it is relative to.
func TestParentChangeLost(t *testing.T) {
	for _, delay := range []time.Duration{0, 80 * time.Millisecond, 120 * time.Millisecond} {
		link := netcode.Link{Delay: delay}
		b := newBench(t, link, 1, nil)
		p := b.players[0]
		p.client.SetView(mgl32.Vec3{500, 0, 0})
		ship := b.spawn(mgl32.Vec3{505, 0, 0}, replicate.Options{})
		walker := b.spawn(mgl32.Vec3{500, 0, 0}, replicate.Options{})
		b.run(60)
		x, start := float32(0), float32(500)
		walk := func(ticks int) {
			t.Helper()
			for range ticks {
				b.step(func() { x += .02; b.place(walker, mgl32.Vec3{start + x, 0, 0}) })
				e, _ := p.store.Lookup(b.store.ID(walker))
				at, _ := b.at(p, walker)
				if p.store.Has(e, world.ParentComponentID) {
					at[0] += 505
				}
				if at[0] < 499 || at[0] > 510 {
					t.Fatalf("delay %v, tick %d: the walker is at %g", delay, b.tick, at[0])
				}
			}
		}
		walk(sendEvery - 1)
		for _, board := range []bool{true, false} {
			for b.tick%sendEvery != sendEvery-1 {
				walk(1)
			}
			if board {
				b.board(walker, ship)
				start = -5
			} else {
				must(0, b.store.Remove(walker, world.ParentComponentID))
				start = 500
			}
			must(0, b.net.SetLink(netcode.Link{Loss: 1}))
			walk(1)
			must(0, b.net.SetLink(link))
			walk(60)
			e, _ := p.store.Lookup(b.store.ID(walker))
			if p.store.Has(e, world.ParentComponentID) != board {
				t.Errorf("delay %v: the change of parent never came", delay)
			}
		}
	}
}

// Movement is even, though it comes 20 times a second over a link that loses
// states, and it is not blended over a jump.
func TestMovement(t *testing.T) {
	b := newBench(t, netcode.Link{Delay: 40 * time.Millisecond, Loss: .03}, 1, nil)
	p := b.players[0]
	p.client.SetView(mgl32.Vec3{})
	e := b.spawn(mgl32.Vec3{-10, 0, 0}, replicate.Options{})
	b.run(60)
	x := float32(-10)
	last, worst := float32(-10), float32(0)
	for i := range 240 {
		b.step(func() { x += .1; b.place(e, mgl32.Vec3{x, 0, 0}) })
		at, ok := b.at(p, e)
		if !ok {
			t.Fatal("it is gone")
		}
		if at[0] < last-1e-4 {
			t.Errorf("tick %d: it went back from %g to %g", i, last, at[0])
		}
		worst = max(worst, at[0]-last)
		last = at[0]
	}
	if worst > .25 {
		t.Errorf("it moved by %g in a tick, and by 0.1 on the server", worst)
	}
	if behind := x - last; behind < .5 || behind > 2.5 {
		t.Errorf("it is %g behind", behind)
	}
	b.run(60)
	if at, _ := b.at(p, e); at[0] != x {
		t.Errorf("it came to rest at %g and not %g", at[0], x)
	}
	b.step(func() { b.place(e, mgl32.Vec3{x - 30, 0, 0}) })
	for range 60 {
		b.step(nil)
		if at, _ := b.at(p, e); at[0] != x && at[0] != x-30 {
			t.Fatalf("a jump shows it at %g", at[0])
		}
	}
	if at, _ := b.at(p, e); at[0] != x-30 {
		t.Error("it did not jump")
	}
}

// However rare the Sends are, and though some are left out, what moves evenly
// never goes back.
func TestRareSends(t *testing.T) {
	for _, every := range []uint64{3, 20, 40, 60} {
		for _, skip := range []uint64{0, 10} {
			b := newBench(t, netcode.Link{Delay: 30 * time.Millisecond}, 1, nil)
			p := b.players[0]
			p.client.SetView(mgl32.Vec3{})
			e := b.spawn(mgl32.Vec3{}, replicate.Options{})
			x, last, most := float32(0), float32(0), float32(0)
			for i := range 1800 {
				b.now += tickTime
				b.tick++
				b.end.Poll(b.now)
				b.server.Receive()
				x += .02
				b.place(e, mgl32.Vec3{x, 0, 0})
				b.store.Propagate()
				if n := b.tick / every; b.tick%every == 0 && (skip == 0 || n%skip != 0) {
					must(0, b.server.Send(b.tick))
				}
				b.end.Flush(b.now)
				p.end.Poll(b.now)
				must(0, p.view.Receive())
				p.view.Step()
				p.view.Send()
				p.end.Flush(b.now)
				at, _ := b.at(p, e)
				if i > 600 {
					if at[0] < last-1e-4 {
						t.Fatalf("every %d ticks, skip %d: it went back from %g to %g", every, skip, last, at[0])
					}
					most = max(most, at[0]-last)
				}
				last = at[0]
			}
			if most > .05 || x-last > float32(every)*.02*4 {
				t.Errorf("every %d ticks, skip %d: it moves by up to %g in a tick, and by 0.02 on the server; it is %g behind", every, skip, most, x-last)
			}
		}
	}
}

// After the server was silent for long the clock finds its way back.
func TestClockAfterSilence(t *testing.T) {
	b := newBench(t, netcode.Link{}, 1, nil)
	p := b.players[0]
	p.client.SetView(mgl32.Vec3{})
	e := b.spawn(mgl32.Vec3{}, replicate.Options{})
	x := float32(0)
	move := func() { x += .02; b.place(e, mgl32.Vec3{x, 0, 0}) }
	for range 60 {
		b.step(move)
	}
	for range 200 { // the server's program hangs
		p.view.Step()
	}
	for range 60 {
		b.step(move)
	}
	moved := 0
	for range 30 {
		was, _ := b.at(p, e)
		b.step(move)
		if at, _ := b.at(p, e); at[0]-was[0] > .015 && at[0]-was[0] < .025 {
			moved++
		}
	}
	if moved < 28 {
		t.Errorf("it moves evenly in %d of 30 ticks", moved)
	}
}

// lose runs one tick and loses the Send in it.
func (b *bench) lose(work func()) {
	b.Helper()
	for b.tick%sendEvery != sendEvery-1 {
		b.step(work)
	}
	if err := b.net.SetLink(netcode.Link{Loss: 1}); err != nil {
		b.Fatal(err)
	}
	b.step(work)
	if err := b.net.SetLink(netcode.Link{}); err != nil {
		b.Fatal(err)
	}
}

// A lost state does not stop what moves, nor does it make it hurry after. What
// stood still before it stays until it moves.
func TestLostState(t *testing.T) {
	for _, others := range []int{0, 80} { // with those a Send takes several states
		b := newBench(t, netcode.Link{}, 1, nil)
		p := b.players[0]
		p.client.SetView(mgl32.Vec3{})
		e := b.spawn(mgl32.Vec3{}, replicate.Options{})
		var crowd []world.Entity
		for range others {
			crowd = append(crowd, b.spawn(mgl32.Vec3{0, 0, 5}, replicate.Options{}))
		}
		b.run(60)
		x := float32(0)
		var seen []float32
		p.each = func() {
			at, _ := b.at(p, e)
			seen = append(seen, at[0])
		}
		walk := func() {
			x += .1
			b.place(e, mgl32.Vec3{x, 0, 0})
			for i, o := range crowd {
				b.place(o, mgl32.Vec3{x, float32(i), 5})
			}
		}
		for range 30 {
			b.step(walk)
		}
		for range 3 {
			seen = seen[max(0, len(seen)-1):]
			b.lose(walk)
			for range 15 {
				b.step(walk)
			}
			for i := 1; i < len(seen); i++ {
				if d := seen[i] - seen[i-1]; d < .08 || d > .12 {
					t.Fatalf("%d others: it moves by %g in a tick, and by 0.1 on the server: %v", others, d, seen)
				}
			}
		}
		b.run(30)

		// It rests, a state is lost, and then it walks off.
		seen = nil
		b.lose(nil)
		for range 2 * sendEvery {
			b.step(walk)
		}
		for range 30 {
			b.step(walk)
		}
		for i := 1; i < len(seen); i++ {
			if d := seen[i] - seen[i-1]; d < 0 || d > .12 {
				t.Fatalf("%d others: it sets off by %g in a tick, and by 0.1 on the server: %v", others, d, seen)
			}
		}
	}
}

// The player's own entity moves at once, and exactly as on the server.
func TestPrediction(t *testing.T) {
	step := func(x float32, c byte) float32 { return x + float32(int(c)-1)*.1 }
	b := newBench(t, netcode.Link{Delay: 50 * time.Millisecond, Loss: .1}, 1, nil)
	p := b.players[0]
	e := b.spawn(mgl32.Vec3{}, replicate.Options{Owner: p.client})
	server, answer, heard := float32(0), float32(0), false
	truth := map[uint64]float32{} // the server's place after each command
	p.view = must(replicate.NewView(replicate.ViewConfig{
		Store: p.store, Layout: b.layout, Peer: p.peer,
		OnOwn: func(_ world.Entity, c core.ComponentID, v any) bool {
			if c != transformID {
				return false
			}
			answer, heard = v.(*world.Transform).Position[0], true
			return true
		},
	}))
	pred := replicate.NewPredictor(float32(0), step)
	rng := rand.New(rand.NewPCG(3, 3))
	n, checked := uint64(0), 0
	p.each = func() {
		if tick, ok := p.view.Applied(); ok && heard {
			if truth[tick] != answer {
				t.Fatalf("the answer to command %d is %g, and the server was at %g", tick, answer, truth[tick])
			}
			if before := pred.State(); pred.Correct(tick, answer) != before {
				t.Fatalf("command %d: the prediction was wrong, %g and not %g", tick, before, pred.State())
			}
			checked++
		}
		n++
		c := byte(rng.IntN(3))
		if err := p.peer.SendCommand(n, []byte{c}); err != nil {
			t.Fatal(err)
		}
		pred.Push(n, c)
	}
	for range 600 {
		b.step(func() {
			if tick, c, ok := p.client.NextCommand(); ok {
				server = step(server, c[0])
				truth[tick] = server
				b.place(e, mgl32.Vec3{server, 0, 0})
			}
		})
	}
	if checked < 300 || p.client.Skipped() > 0 {
		t.Errorf("%d corrections, %d commands skipped", checked, p.client.Skipped())
	}
}

// A program that sends commands too fast does not move faster.
func TestFastCommands(t *testing.T) {
	b := newBench(t, netcode.Link{}, 1, nil)
	p := b.players[0]
	n, taken := uint64(0), 0
	p.each = func() {
		for range 3 {
			n++
			_ = p.peer.SendCommand(n, []byte{1})
		}
	}
	var last uint64
	for range 300 {
		b.step(func() {
			if tick, _, ok := p.client.NextCommand(); ok {
				last = tick
				taken++
			}
		})
	}
	if taken > 300 || last < n-30 || p.client.Skipped() == 0 {
		t.Errorf("took %d commands up to %d of %d, skipped %d", taken, last, n, p.client.Skipped())
	}
}

// The budget holds, near things come first, and all come in the end.
func TestBudget(t *testing.T) {
	const n = 400
	b := newBench(t, netcode.Link{}, 1, func(c *replicate.ServerConfig) { c.BytesPerSend = 1200 })
	p := b.players[0]
	p.client.SetView(mgl32.Vec3{})
	for i := range n {
		b.spawn(mgl32.Vec3{float32(i) * 49 / n, 0, 0}, replicate.Options{})
	}
	b.run(6)
	if got := p.store.Len(); got == 0 || got > 40 {
		t.Fatalf("%d entities came with two small states", got)
	}
	for i := range p.store.Len() {
		if x := p.store.Get(p.store.At(i), transformID).(*world.Transform).Position[0]; x > 10 {
			t.Errorf("one at %g came before nearer ones", x)
		}
	}
	b.run(120)
	if p.store.Len() != n {
		t.Errorf("%d of %d entities", p.store.Len(), n)
	}
}

// A budget too small for all that moves leaves nothing out for good, neither of
// the player's own nor of the rest.
func TestManyOwned(t *testing.T) {
	for _, budget := range []int{0, netcode.MTU} {
		b := newBench(t, netcode.Link{Delay: 30 * time.Millisecond}, 1, func(c *replicate.ServerConfig) { c.BytesPerSend = budget })
		p := b.players[0]
		p.client.SetView(mgl32.Vec3{})
		var own []world.Entity
		for i := range 200 {
			own = append(own, b.spawn(mgl32.Vec3{float32(i) * .1, 0, 0}, replicate.Options{Owner: p.client}))
		}
		enemy := b.spawn(mgl32.Vec3{1, 0, 0}, replicate.Options{})
		z := float32(0)
		move := func() {
			z += .01
			for i, e := range own {
				b.place(e, mgl32.Vec3{float32(i) * .1, 0, z})
			}
			b.place(enemy, mgl32.Vec3{1, 0, z})
		}
		for range 300 {
			b.step(move)
		}
		for i, e := range append(own, enemy) {
			if at, ok := b.at(p, e); !ok || z-at[2] > 1 {
				t.Errorf("budget %d: entity %d is at %v, %v, and at %g on the server", budget, i, at, ok, z)
				break
			}
		}
	}
}

// Something large that fits only without the player's own still gets its turn.
func TestLargeBesideOwned(t *testing.T) {
	b := newBench(t, netcode.Link{}, 1, func(c *replicate.ServerConfig) { c.BytesPerSend = netcode.MTU })
	p := b.players[0]
	p.client.SetView(mgl32.Vec3{})
	var own []world.Entity
	for range 20 {
		own = append(own, b.spawn(mgl32.Vec3{}, replicate.Options{Owner: p.client}))
	}
	large := b.spawn(mgl32.Vec3{}, replicate.Options{})
	value := must(b.store.Add(large, worldtest.ArraysComponentID)).(*worldtest.Arrays)
	value[4] = must(core.NewTextArray([]string{strings.Repeat("x", 250), strings.Repeat("x", 250), strings.Repeat("x", 250)}))
	z := float32(0)
	for range 120 {
		b.step(func() {
			z += .01
			for _, e := range own {
				b.place(e, mgl32.Vec3{0, 0, z})
			}
		})
	}
	if _, ok := b.at(p, large); !ok {
		t.Error("it never came")
	}
	for i, e := range own {
		if at, ok := b.at(p, e); !ok || z-at[2] > .5 {
			t.Errorf("own entity %d is at %v, %v, and at %g on the server", i, at, ok, z)
		}
	}
}

// Something large arrives although the smaller parts of the same entity change
// with every Send and leave no room for it.
func TestLargeBesideChanging(t *testing.T) {
	b := newBench(t, netcode.Link{Delay: 30 * time.Millisecond}, 1, func(c *replicate.ServerConfig) { c.BytesPerSend = netcode.MTU })
	p := b.players[0]
	p.client.SetView(mgl32.Vec3{})
	e := b.spawn(mgl32.Vec3{}, replicate.Options{Owner: p.client})
	value := must(b.store.Add(e, worldtest.ArraysComponentID)).(*worldtest.Arrays)
	x := strings.Repeat("x", 250)
	value[4] = must(core.NewTextArray([]string{x, x, x, x, x[:48]}))
	z := float32(0)
	for i := range 120 {
		b.step(func() {
			z += .01
			b.place(e, mgl32.Vec3{0, 0, z})
			b.name(e, strings.Repeat(string(rune('a'+i%26)), 40))
		})
	}
	id := b.store.ID(e)
	if got, want := state(p.store, id, worldtest.ArraysComponentID, b.types), state(b.store, id, worldtest.ArraysComponentID, b.types); got != want {
		t.Error("the large component never came")
	}
	if at, _ := b.at(p, e); z-at[2] > .2 {
		t.Errorf("it is at %g, and at %g on the server", at[2], z)
	}
}

// What moves evenly does so for the player too when the budget makes it wait
// for its turn. What stood still before it had to wait does not jump.
func TestCrowd(t *testing.T) {
	const n = 100
	b := newBench(t, netcode.Link{}, 1, nil)
	p := b.players[0]
	p.client.SetView(mgl32.Vec3{})
	var all []world.Entity
	for i := range n {
		all = append(all, b.spawn(mgl32.Vec3{0, 0, float32(i) * .4}, replicate.Options{}))
	}
	x := float32(0)
	move := func() {
		x += .05
		for i, e := range all {
			b.place(e, mgl32.Vec3{x, 0, float32(i) * .4})
		}
	}
	last := make([]float32, n)
	watch := func(ticks int) (still int, most float32) {
		for range ticks {
			for i, e := range all {
				at, _ := b.at(p, e)
				last[i] = at[0]
			}
			b.step(move)
			for i, e := range all {
				at, _ := b.at(p, e)
				d := at[0] - last[i]
				if d < .01 {
					still++
				}
				most = max(most, d)
			}
		}
		return still, most
	}
	b.run(120)
	if _, most := watch(60); most > .16 {
		t.Errorf("one sets off by %g in a tick, and by 0.05 on the server", most)
	}
	if still, most := watch(120); still > n*120/20 || most > .12 {
		t.Errorf("they stand still in %d of %d ticks and move by up to %g, and by 0.05 on the server", still, n*120, most)
	}
}

// Whoever gets an entity just after it stopped, or loses it, has it where the
// server does.
func TestOwnerChangeAtRest(t *testing.T) {
	for _, loss := range []float64{0, .3} {
		for wait := range 12 {
			b := newBench(t, netcode.Link{Delay: 10 * time.Millisecond, Loss: loss}, 1, nil)
			p := b.players[0]
			p.client.SetView(mgl32.Vec3{})
			var answer float32
			p.view = must(replicate.NewView(replicate.ViewConfig{
				Store: p.store, Layout: b.layout, Peer: p.peer,
				OnOwn: func(e world.Entity, c core.ComponentID, v any) bool {
					if c != transformID {
						return false
					}
					answer = v.(*world.Transform).Position[0]
					return p.store.Has(e, c)
				},
			}))
			e := b.spawn(mgl32.Vec3{}, replicate.Options{})
			x := float32(0)
			for range 60 {
				b.step(func() { x += .1; b.place(e, mgl32.Vec3{x, 0, 0}) })
			}
			b.run(wait)
			if err := b.server.Track(e, replicate.Options{Owner: p.client}); err != nil {
				t.Fatal(err)
			}
			b.run(120)
			if answer != x {
				t.Errorf("loss %g, given %d ticks after it stopped: the owner heard of %g, want %g", loss, wait, answer, x)
			}
			// The owner's prediction was wrong when the entity is taken away.
			mine, _ := p.store.Lookup(b.store.ID(e))
			p.store.Get(mine, transformID).(*world.Transform).Position[0] = x + 1
			if err := b.server.Track(e, replicate.Options{}); err != nil {
				t.Fatal(err)
			}
			b.run(120)
			if at, _ := b.at(p, e); at[0] != x {
				t.Errorf("loss %g, wait %d: taken away it is at %g, want %g", loss, wait, at[0], x)
			}
		}
	}
}

// The owner changes twice before an answer can come, and some of that is lost.
func TestOwnerBackAndForth(t *testing.T) {
	for wait := range 60 {
		b := newBench(t, netcode.Link{Delay: 60 * time.Millisecond, Loss: .1}, 1, nil)
		p := b.players[0]
		b.run(wait)
		e := b.spawn(mgl32.Vec3{}, replicate.Options{Owner: p.client})
		for _, o := range []replicate.Options{{Always: true}, {Owner: p.client}} {
			b.run(sendEvery)
			if err := b.server.Track(e, o); err != nil {
				t.Fatal(err)
			}
		}
		b.run(200)
		if mine, _ := p.store.Lookup(b.store.ID(e)); !p.view.Owned(mine) {
			t.Errorf("run %d: the player does not know the owner", wait)
		}
	}
}

// Something of the scene that belonged to the player and no longer does keeps
// nothing that only its owner may know.
func TestSceneOwnerOnly(t *testing.T) {
	for _, how := range []string{"in sight", "out of sight", "new session"} {
		b := newBench(t, netcode.Link{}, 1, nil)
		p := b.players[0]
		chest := b.spawn(mgl32.Vec3{}, replicate.Options{Scene: true, Owner: p.client})
		b.name(chest, "code 1234")
		id := b.store.ID(chest)
		must(p.store.Spawn(id))
		p.client.SetView(mgl32.Vec3{})
		if how == "out of sight" {
			p.client.SetView(mgl32.Vec3{900, 0, 0})
		}
		b.run(30)
		if state(p.store, id, nameID, b.types) == "none" {
			t.Fatal("the owner does not know the code")
		}
		if how == "new session" {
			b.server.Remove(p.client)
			p.view.Clear()
			p.peer.Close()
			b.players = nil
			old := p.store
			p = b.join(1)
			p.store = old
			p.view = must(replicate.NewView(replicate.ViewConfig{Store: old, Layout: b.layout, Peer: p.peer}))
		} else {
			must(0, b.server.Track(chest, replicate.Options{Scene: true}))
		}
		b.run(30)
		b.name(chest, "code 9")
		p.client.SetView(mgl32.Vec3{})
		b.run(60)
		if got := state(p.store, id, nameID, b.types); got != "none" || p.view.Len() != 1 {
			t.Errorf("%s: the player still has %s, and sees %d entities", how, got, p.view.Len())
		}
	}
}

// What an entity of the scene lost before any player saw it is gone for all.
func TestSceneComponentRemoved(t *testing.T) {
	parentID := world.Parent{}.Schema().ID
	b := newBench(t, netcode.Link{}, 1, nil)
	p := b.players[0]
	door := b.spawn(mgl32.Vec3{}, replicate.Options{Scene: true})
	mine := must(p.store.Spawn(b.store.ID(door)))
	must(p.store.Add(mine, parentID)).(*world.Parent).Entity = world.DeriveID(9, 77)
	p.client.SetView(mgl32.Vec3{})
	b.run(12)
	if p.store.Has(mine, parentID) {
		t.Error("the player's door still has a parent")
	}
}

// A player whose link was dead for longer than the window of commands gets the
// controls back.
func TestCommandsAfterOutage(t *testing.T) {
	b := newBench(t, netcode.Link{}, 1, nil)
	p := b.players[0]
	command, taken := uint64(1), 0
	p.each = func() {
		if p.peer.SendCommand(command, []byte{1}) == nil {
			command++
		}
	}
	run := func(ticks int) {
		for range ticks {
			b.step(func() {
				if _, _, ok := p.client.NextCommand(); ok {
					taken++
				}
			})
		}
	}
	run(60)
	if err := b.net.SetLink(netcode.Link{Loss: 1}); err != nil {
		t.Fatal(err)
	}
	run(netcode.CommandWindow + 30)
	if err := b.net.SetLink(netcode.Link{}); err != nil {
		t.Fatal(err)
	}
	run(120)
	taken = 0
	run(60)
	if taken < 55 {
		t.Errorf("the server took %d commands in 60 ticks", taken)
	}
}

func TestLayout(t *testing.T) {
	b := newBench(t, netcode.Link{}, 1, nil)
	for _, c := range [][]replicate.Component{nil, {{Name: "world.none"}}, {{Name: "world.name"}, {Name: "world.name"}},
		{{Name: "world.global_transform"}}, make([]replicate.Component, replicate.MaxComponents+1)} {
		if _, err := replicate.NewLayout(b.types, c...); err == nil {
			t.Errorf("%d components were accepted: %v", len(c), c)
		}
	}
	p := b.players[0]
	other := must(replicate.NewLayout(b.types, replicate.Component{Name: "world.transform"}))
	view := must(replicate.NewView(replicate.ViewConfig{Store: p.store, Layout: other, Peer: p.peer}))
	b.players = nil
	var err error
	for range 12 {
		b.step(nil)
		p.end.Poll(b.now)
		if e := view.Receive(); e != nil {
			err = e
		}
		p.end.Flush(b.now)
	}
	if !errors.Is(err, replicate.ErrLayout) || !errors.Is(p.client.Err(), replicate.ErrLayout) {
		t.Errorf("another layout gives %v and %v", err, p.client.Err())
	}
}

func TestTooLarge(t *testing.T) {
	b := newBench(t, netcode.Link{}, 1, nil)
	p := b.players[0]
	e := b.spawn(mgl32.Vec3{}, replicate.Options{Owner: p.client})
	ct, _ := b.types.ByID(worldtest.ArraysComponentID)
	value := must(b.store.Add(e, ct.ID())).(*worldtest.Arrays)
	fill := func(size int) {
		for n := 0; ; n++ {
			var labels []string
			for left := n; left > 0; left -= 250 {
				labels = append(labels, strings.Repeat("x", min(left, 250)))
			}
			value[4] = must(core.NewTextArray(labels))
			if len(ct.AppendState(value, nil, core.SnapshotPersist)) >= size {
				return
			}
		}
	}
	fill(replicate.MaxComponent)
	if n := len(ct.AppendState(value, nil, core.SnapshotPersist)); n != replicate.MaxComponent {
		t.Fatalf("the test's component has %d bytes", n)
	}
	b.run(12)
	id := b.store.ID(e)
	for _, c := range []core.ComponentID{ct.ID(), transformID} {
		if state(p.store, id, c, b.types) != state(b.store, id, c, b.types) {
			t.Errorf("component %d did not arrive beside the largest one", c)
		}
	}
	fill(replicate.MaxComponent + 1)
	if b.server.Send(1000) == nil {
		t.Error("no error for a component that cannot travel")
	}
	if err := b.server.Send(1003); err != nil {
		t.Errorf("the error came twice: %v", err)
	}
}

// Damaged and invented states end in an error, not in a panic.
func TestHostileStates(t *testing.T) {
	b := newBench(t, netcode.Link{}, 1, nil)
	p := b.players[0]
	b.spawn(mgl32.Vec3{1, 2, 3}, replicate.Options{Owner: p.client})
	b.server.Send(1)
	b.end.Flush(b.now)
	p.end.Poll(b.now)
	good, ok := p.peer.RecvState()
	if !ok {
		t.Fatal("no state")
	}
	good = bytes.Clone(good)
	rng := rand.New(rand.NewPCG(1, 2))
	for i := range 4000 {
		bad := bytes.Clone(good)
		for range 1 + rng.IntN(4) {
			bad[4+rng.IntN(len(bad)-4)] = byte(rng.Uint32())
		}
		if i%3 == 0 {
			bad = bad[:rng.IntN(len(bad)-1)+1]
		}
		store := store.NewStore(b.types)
		view := must(replicate.NewView(replicate.ViewConfig{Store: store, Layout: b.layout, Peer: p.peer}))
		b.server.Clients()[0].Peer().SendState(bad)
		b.end.Flush(b.now)
		p.end.Poll(b.now)
		_ = view.Receive()
		view.Step()
	}

	// A player who answers states that were never sent is put out.
	print := binary.BigEndian.Uint32(good)
	claim := binary.BigEndian.AppendUint32(nil, print)
	claim = binary.AppendUvarint(claim, math.MaxUint64)
	p.peer.SendState(append(claim, make([]byte, 8)...))
	b.end.Poll(b.now)
	b.server.Receive()
	if !errors.Is(p.client.Err(), replicate.ErrMalformed) || p.client.Peer().Connected() {
		t.Errorf("a false answer gives %v", p.client.Err())
	}
}

// BenchmarkServer is one Send of a busy world: 5000 entities, all moving, and
// 64 players who each see about 100 of them.
func BenchmarkServer(b *testing.B) {
	w := newBench(b, netcode.Link{}, 64, nil)
	rng := rand.New(rand.NewPCG(5, 5))
	var all []world.Entity
	for range 5000 {
		all = append(all, w.spawn(mgl32.Vec3{rng.Float32() * 620, 0, rng.Float32() * 620}, replicate.Options{}))
	}
	for _, p := range w.players {
		p.client.SetView(mgl32.Vec3{rng.Float32() * 620, 0, rng.Float32() * 620})
	}
	move := func() {
		for _, e := range all {
			w.store.Get(e, transformID).(*world.Transform).Position[1] += .01
		}
		w.store.Propagate()
	}
	for range 60 {
		w.step(move)
	}
	b.ReportAllocs()
	for b.Loop() {
		b.StopTimer()
		w.step(move)
		w.step(move)
		w.now += tickTime
		w.tick++
		move()
		b.StartTimer()
		w.server.Receive()
		if err := w.server.Send(w.tick); err != nil {
			b.Fatal(err)
		}
		b.StopTimer()
		w.end.Flush(w.now)
		b.StartTimer()
	}
}

// BenchmarkStatic is one Send of a large world that stands still, to 32 players
// who see almost none of it.
func BenchmarkStatic(b *testing.B) {
	for _, n := range []int{1000, 20000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			w := newBench(b, netcode.Link{}, 32, nil)
			rng := rand.New(rand.NewPCG(5, 5))
			for range n {
				w.spawn(mgl32.Vec3{rng.Float32() * 6000, 0, rng.Float32() * 6000}, replicate.Options{})
			}
			for _, p := range w.players {
				p.client.SetView(mgl32.Vec3{rng.Float32() * 6000, 0, rng.Float32() * 6000})
			}
			w.run(60)
			b.ReportAllocs()
			for b.Loop() {
				b.StopTimer()
				w.step(nil)
				w.step(nil)
				w.now += tickTime
				w.tick++
				b.StartTimer()
				w.server.Receive()
				if err := w.server.Send(w.tick); err != nil {
					b.Fatal(err)
				}
				b.StopTimer()
				w.end.Flush(w.now)
				b.StartTimer()
			}
		})
	}
}

// One stall of the connection does not leave every later command waiting.
func TestCommandsAfterStall(t *testing.T) {
	for _, stall := range []int{0, 1, 3, 6} {
		b := newBench(t, netcode.Link{Delay: 20 * time.Millisecond}, 1, nil)
		p := b.players[0]
		sent, applied, behind, taken := uint64(0), uint64(0), uint64(0), 0
		p.each = func() {
			sent++
			if err := p.peer.SendCommand(sent, []byte{1}); err != nil {
				t.Fatal(err)
			}
		}
		run := func(ticks int) {
			for range ticks {
				b.step(func() {
					if tick, _, ok := p.client.NextCommand(); ok {
						applied, taken = tick, taken+1
					}
					behind = sent - applied
				})
			}
		}
		run(120)
		before := behind
		link := netcode.Link{Delay: 20 * time.Millisecond}
		if err := b.net.SetLink(netcode.Link{Delay: link.Delay, Loss: 1}); err != nil {
			t.Fatal(err)
		}
		run(stall)
		if err := b.net.SetLink(link); err != nil {
			t.Fatal(err)
		}
		run(600)
		if behind > before+1 {
			t.Errorf("a stall of %d ticks: commands are applied %d ticks after they were sent, and %d before it", stall, behind, before)
		}
		if n := p.client.Skipped(); n > uint64(stall) {
			t.Errorf("a stall of %d ticks: %d commands were skipped", stall, n)
		}
		skipped := p.client.Skipped()
		taken = 0
		run(600)
		if taken != 600 || p.client.Skipped() != skipped {
			t.Errorf("a stall of %d ticks: later the server took %d of 600 commands and skipped %d", stall, taken, p.client.Skipped()-skipped)
		}
	}
}
