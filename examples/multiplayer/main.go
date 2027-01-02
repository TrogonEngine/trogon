// Command multiplayer runs two players on a simulated link with a short outage.
package main

import (
	"encoding/binary"
	"fmt"
	"log"
	"net/netip"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/netcode/online"
	"github.com/trogonengine/trogon/network/netcode/rollback"
)

type race struct {
	core.BasePlugin
	session  *rollback.Session
	distance [2]uint64
}

func (*race) ID() string { return "race" }

func (r *race) Build(app *core.App) error {
	return app.AddSystem(core.FixedUpdate, core.System{Name: "run", Run: func(*core.SystemCtx) {
		for i := range r.distance {
			if cmd := r.session.Command(i); len(cmd) == 1 && cmd[0] == 1 {
				r.distance[i]++
			}
		}
	}})
}

func (r *race) start(app *core.App, local int) error {
	w, err := app.CreateWorld(core.WorldConfig{Name: "race", Mode: core.WorldPlay, StateHashInterval: -1})
	if err != nil {
		return err
	}
	// Distance lives outside the world. Include it in both rollback and hash checks.
	w.SetCheckpointResource(r, func() (func() error, error) {
		was := r.distance
		return func() error { r.distance = was; return nil }, nil
	})
	if err := w.AddStateHashSource("race", func(h *core.StateHasher) {
		for _, n := range r.distance {
			h.Uint64(n)
		}
	}); err != nil {
		return err
	}
	r.session, err = rollback.New(rollback.Config{App: app, World: w, Local: local, Players: len(r.distance), Delay: 2})
	return err
}

// A reconnect after the host's command ring has wrapped needs both distances.
// They are the only mutable simulation state in this game.
func (r *race) snapshot() ([]byte, error) {
	data := binary.BigEndian.AppendUint64(nil, r.distance[0])
	return binary.BigEndian.AppendUint64(data, r.distance[1]), nil
}

func (r *race) restore(data []byte) error {
	if len(data) != 16 {
		return fmt.Errorf("invalid race snapshot size %d", len(data))
	}
	a, b := binary.BigEndian.Uint64(data), binary.BigEndian.Uint64(data[8:])
	if a > r.session.Tick() || b > r.session.Tick() {
		return fmt.Errorf("invalid race distances at tick %d", r.session.Tick())
	}
	r.distance = [2]uint64{a, b}
	return nil
}

func run() (rollback.Hash, error) {
	link := netcode.Link{Delay: 50 * time.Millisecond, Loss: 0.05}
	network, err := netcode.NewNetwork(42, link)
	if err != nil {
		return rollback.Hash{}, err
	}
	keys := [2]netcode.PrivateKey{netcode.GenerateKey(), netcode.GenerateKey()}
	public := []netcode.PublicKey{keys[0].Public(), keys[1].Public()}
	address := [2]netip.AddrPort{netip.MustParseAddrPort("127.0.0.1:7777"), netip.MustParseAddrPort("127.0.0.1:7778")}
	var now time.Duration
	var apps [2]*core.App
	var games [2]*online.Game
	var hashes [2]rollback.Hash
	var races [2]race
	for i := range apps {
		app := core.NewApp(store.NewPlugin(), &races[i])
		apps[i] = app
		if err := app.Start(); err != nil {
			return rollback.Hash{}, err
		}
		defer app.Shutdown()
		if err := races[i].start(app, i); err != nil {
			return rollback.Hash{}, err
		}
		end, err := netcode.NewEndpoint(network.Port(address[i]), netcode.Config{
			Key: keys[i], Protocol: "race", Timeout: time.Second,
			Authorize: func(k netcode.PublicKey) bool { return i == 0 && k == public[1] },
		})
		if err != nil {
			return rollback.Hash{}, err
		}
		defer end.Close()
		games[i], err = online.New(online.Config{
			Match:   online.Match{Build: 1, Rules: 60, Content: 1},
			Session: races[i].session, Endpoint: end, Local: i, Keys: public, Host: address[0],
			HistoryTicks: netcode.CommandWindow, SaveSnapshot: races[i].snapshot, LoadSnapshot: races[i].restore,
			OnHash: func(h rollback.Hash) {
				if h.Tick == 480 {
					hashes[i] = h
				}
			},
		})
		if err != nil {
			return rollback.Hash{}, err
		}
		driver := games[i].Driver(func() time.Duration { return now }, func() []byte { return []byte{1} })
		if err := app.SetTickDriver(driver); err != nil {
			return rollback.Hash{}, err
		}
	}

	for frame := range 600 {
		switch frame {
		case 120:
			if !games[1].Connected(0) {
				return rollback.Hash{}, fmt.Errorf("guest never connected")
			}
			if err := network.SetLink(netcode.Link{Loss: 1}); err != nil {
				return rollback.Hash{}, err
			}
		case 270:
			if games[1].Connected(0) {
				return rollback.Hash{}, fmt.Errorf("guest did not time out")
			}
			if err := network.SetLink(link); err != nil {
				return rollback.Hash{}, err
			}
		}
		now += time.Second / 60
		for _, app := range apps {
			app.Clock().RequestTicks(1)
			if err := app.FrameUpdate(0); err != nil {
				return rollback.Hash{}, err
			}
		}
	}
	if !games[0].Connected(1) || !games[1].Connected(0) || races[0].distance[0] == 0 || races[0].distance[1] == 0 {
		return rollback.Hash{}, fmt.Errorf("both runners must move and reconnect")
	}
	if hashes[0].Tick == 0 || hashes[0] != hashes[1] {
		return rollback.Hash{}, fmt.Errorf("missing or unequal confirmed hashes: %v", hashes)
	}
	return hashes[0], nil
}

func main() {
	h, err := run()
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("Reconnected. Both players confirmed tick %d with hash %016x.\n", h.Tick, h.Hash)
}
