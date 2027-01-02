package replicate_test

import (
	"fmt"
	"net/netip"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/netcode/replicate"
)

// A server with a thousand crates and a player who sees those within 30 m. A
// game uses the stores of its two worlds, netcode.ListenUDP, and the systems of
// its fixed ticks in place of the loop.
func Example() {
	types := world.NewTypes()
	for _, ct := range world.EngineTypes() {
		must(0, types.Add(ct))
	}
	layout := must(replicate.NewLayout(types, replicate.Component{Name: "world.transform"}))
	link := must(netcode.NewNetwork(1, netcode.Link{Delay: 40 * time.Millisecond, Loss: .05}))
	hostKey, guestKey := netcode.GenerateKey(), netcode.GenerateKey()
	hostAddress, guestAddress := netip.MustParseAddrPort("10.0.0.1:7777"), netip.MustParseAddrPort("10.0.0.2:7777")

	// The server.
	host := must(netcode.NewEndpoint(link.Port(hostAddress), netcode.Config{
		Key: hostKey, Authorize: func(k netcode.PublicKey) bool { return k == guestKey.Public() },
	}))
	serverWorld := store.NewStore(types)
	server := must(replicate.NewServer(replicate.ServerConfig{Store: serverWorld, Layout: layout, Radius: 30}))
	spawn := func(n uint64, x float32, o replicate.Options) *world.Transform {
		e := must(serverWorld.Spawn(world.DeriveID(1, n)))
		must(serverWorld.Add(e, transformID))
		must(0, server.Track(e, o))
		t := serverWorld.Get(e, transformID).(*world.Transform)
		t.Position[0] = x
		return t
	}
	for i := range 1000 {
		spawn(uint64(i+1), float32(i), replicate.Options{})
	}

	// The player.
	guest := must(netcode.NewEndpoint(link.Port(guestAddress), netcode.Config{Key: guestKey}))
	session := must(guest.Dial(0, hostAddress, hostKey.Public()))
	playerWorld := store.NewStore(types)
	view := must(replicate.NewView(replicate.ViewConfig{Store: playerWorld, Layout: layout, Peer: session}))

	command := uint64(1) // the number of the next one
	eye := float32(500)
	for tick := uint64(1); tick <= 300; tick++ {
		now := time.Duration(tick) * time.Second / 60

		host.Poll(now)
		for ev, ok := host.NextEvent(); ok; ev, ok = host.NextEvent() {
			if ev.Kind == netcode.EventConnected {
				server.Add(ev.Peer)
			}
		}
		server.Receive()
		for _, c := range server.Clients() {
			if _, command, ok := c.NextCommand(); ok && len(command) == 1 {
				eye += float32(command[0]) / 60 // check what a player asks for
			}
			c.SetView(mgl32.Vec3{eye, 0, 0})
		}
		serverWorld.Propagate()
		if tick%3 == 0 {
			if err := server.Send(tick); err != nil {
				fmt.Println(err)
			}
		}
		host.Flush(now)

		guest.Poll(now)
		if err := view.Receive(); err != nil {
			fmt.Println(err)
		}
		// Run right, 5 m a second. After a long silence of the server there is
		// no room: the command is dropped, and the next one gets its number.
		if session.Connected() && session.SendCommand(command, []byte{5}) == nil {
			command++
		}
		view.Step()
		view.Send()
		guest.Flush(now)
	}
	fmt.Println("the server has", serverWorld.Len(), "entities")
	fmt.Println("the player has fewer than 90:", view.Len() < 90 && view.Len() > 50)
	// Output:
	// the server has 1000 entities
	// the player has fewer than 90: true
}
