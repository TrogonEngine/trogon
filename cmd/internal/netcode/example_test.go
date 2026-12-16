package netcode_test

import (
	"fmt"
	"net/netip"
	"time"

	"github.com/trogonengine/trogon/cmd/internal/netcode"
)

// Two players exchange one command a tick over a link with 100 ms of delay
// and 5% loss, in virtual time.
func Example() {
	network, err := netcode.NewNetwork(1, netcode.Link{Delay: 100 * time.Millisecond, Loss: 0.05})
	if err != nil {
		panic(err)
	}
	hostAddress := netip.MustParseAddrPort("10.0.0.1:7777")
	guestAddress := netip.MustParseAddrPort("10.0.0.2:7777")
	hostKey, guestKey := netcode.GenerateKey(), netcode.GenerateKey()
	invitation := netcode.GenerateSecret()

	host, err := netcode.NewEndpoint(network.Port(hostAddress), netcode.Config{
		Key: hostKey, Secret: invitation, Protocol: "example 1",
		Authorize: func(k netcode.PublicKey) bool { return k == guestKey.Public() },
	})
	if err != nil {
		panic(err)
	}
	guest, err := netcode.NewEndpoint(network.Port(guestAddress), netcode.Config{
		Key: guestKey, Secret: invitation, Protocol: "example 1",
	})
	if err != nil {
		panic(err)
	}
	if _, err := guest.Dial(0, hostAddress, hostKey.Public()); err != nil {
		panic(err)
	}

	const ticks = 120
	received := map[string]int{}
	players := map[string]*netcode.Endpoint{"host": host, "guest": guest}
	sessions := map[string]*netcode.Peer{}
	next := map[string]uint64{}
	for now := time.Duration(0); now < 5*time.Second; now += time.Second / 60 {
		for _, name := range []string{"host", "guest"} {
			endpoint := players[name]
			endpoint.Poll(now)
			for event, ok := endpoint.NextEvent(); ok; event, ok = endpoint.NextEvent() {
				fmt.Println(name, event.Kind)
				sessions[name] = event.Peer
			}
			if peer := sessions[name]; peer != nil {
				for _, _, ok := peer.RecvCommand(); ok; _, _, ok = peer.RecvCommand() {
					received[name]++ // simulate the tick here
				}
				if tick := next[name]; tick < ticks && peer.SendCommand(tick, []byte("jump")) == nil {
					next[name]++
				}
			}
			endpoint.Flush(now)
		}
	}
	fmt.Println("host received", received["host"], "commands, guest", received["guest"])
	// Output:
	// guest connected
	// host connected
	// host received 120 commands, guest 120
}
