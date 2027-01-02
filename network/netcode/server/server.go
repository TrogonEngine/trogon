// Package server runs an online game on a dedicated host: a process with no
// window, GPU or audio, and no player at it.
//
// [Run] is for games in which everyone simulates; see package rollback.
// [RunWorld] is for a world that the server owns; see package replicate.
//
// With Run the server holds player slot 0 of a [rollback.Session] and never gives a
// command, so the game reads an empty one for it. The players are the slots
// after it. It decides the ticks as the host of package online does, keeps the
// command history, and welcomes players who join late or come back.
//
// Both read the wall clock and sleep between ticks: they are the one place of
// the netcode that does. The game and the endpoint stay in their goroutine.
package server

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/netcode/online"
	"github.com/trogonengine/trogon/network/netcode/rollback"
)

// Defaults of a [Config].
const (
	DefaultListen   = ":7777"
	DefaultTickRate = 60
	maxTickRate     = 1000
	// catchUp is the most time Run makes up for after a stall. The players
	// have waited for the server, so they have no commands for the rest.
	catchUp = time.Second / 10
)

// Config describes a dedicated server.
type Config struct {
	// Listen is the UDP address, DefaultListen when empty.
	Listen string
	// TickRate is the ticks a second, DefaultTickRate when 0. It must be the
	// game's.
	TickRate int
	// MaxPlayers is how many players may be connected at once, all of
	// Players when 0.
	MaxPlayers int

	// Key is the server's identity, which the players dial. Required.
	Key netcode.PrivateKey
	// Secret, Protocol and Timeout are as in [netcode.Config].
	Secret   netcode.Secret
	Protocol string
	Timeout  time.Duration
	// Players are the public keys of the players, in the order of their
	// slots: the first is player 1. Only they may connect.
	Players []netcode.PublicKey

	// Game builds the simulation for this many slots, the server's
	// included: a started App with a play world, and a session in which the
	// server is player 0. Required. Run shuts the App down at the end.
	Game func(slots int) (*core.App, *rollback.Session, error)
	// Online, if not nil, adds to the game's settings, such as Match,
	// HistoryTicks, snapshots and OnHash. The session, endpoint, keys and
	// local player are set.
	Online func(*online.Config)
	// SaveFile enables automatic restarts from confirmed snapshots. Set
	// SaveSnapshot and LoadSnapshot in Online. A missing file starts a new
	// match. An incompatible or unreadable file stops startup before Ready.
	SaveFile string
	// Listing optionally advertises this game in a shared directory. Run
	// registers before Ready and withdraws the entry when it returns.
	Listing *Listing
	// Transport, if not nil, wraps the socket, for instance to share it with
	// an introducer.
	Transport func(netcode.Transport) (netcode.Transport, error)
	// Ready, if not nil, is called with the address once the server listens.
	Ready func(netip.AddrPort)
	// Logf, if not nil, reports what happens to the players.
	Logf func(format string, args ...any)
}

// Run serves until ctx is done, then tells the players and returns nil. An
// error of the game ends it early, and the players are told then too.
func Run(ctx context.Context, cfg Config) error {
	rate := cmp.Or(cfg.TickRate, DefaultTickRate)
	switch {
	case cfg.Game == nil:
		return errors.New("server: no Game")
	case len(cfg.Players) == 0:
		return errors.New("server: no Players")
	case rate < 1 || rate > maxTickRate:
		return fmt.Errorf("server: a TickRate of %d, want 1 to %d", rate, maxTickRate)
	case cfg.MaxPlayers < 0 || cfg.MaxPlayers > len(cfg.Players):
		return fmt.Errorf("server: MaxPlayers %d of %d", cfg.MaxPlayers, len(cfg.Players))
	}
	logf := cfg.Logf
	if logf == nil {
		logf = func(string, ...any) {}
	}
	udp, err := netcode.ListenUDP(cmp.Or(cfg.Listen, DefaultListen))
	if err != nil {
		return err
	}
	defer udp.Close()
	var transport netcode.Transport = udp
	if cfg.Transport != nil {
		if transport, err = cfg.Transport(udp); err != nil {
			return err
		}
	}
	keys := append([]netcode.PublicKey{cfg.Key.Public()}, cfg.Players...)
	end, err := netcode.NewEndpoint(transport, netcode.Config{
		Key: cfg.Key, Secret: cfg.Secret, Protocol: cfg.Protocol, Timeout: cfg.Timeout,
		MaxPeers:  cmp.Or(cfg.MaxPlayers, len(cfg.Players)),
		Authorize: func(k netcode.PublicKey) bool { return slices.Contains(cfg.Players, k) },
	})
	if err != nil {
		return err
	}
	// Closing the sessions tells the players at once, however Run ends:
	// nobody waits for a timeout, and with a Migration they choose a new
	// host. The socket closes after this.
	defer end.Close()
	app, session, err := cfg.Game(len(keys))
	if err != nil {
		return err
	}
	defer func() { _ = app.Shutdown() }()
	game := online.Config{Session: session, Endpoint: end, Keys: keys}
	if cfg.Online != nil {
		cfg.Online(&game)
		game.Session, game.Endpoint, game.Keys, game.Local = session, end, keys, 0
	}
	g, err := online.New(game)
	if err != nil {
		return err
	}
	var saved uint64
	if cfg.SaveFile != "" {
		if game.SaveSnapshot == nil || game.LoadSnapshot == nil {
			return errors.New("server: SaveFile requires SaveSnapshot and LoadSnapshot")
		}
		saved, err = resume(cfg.SaveFile, cfg.Protocol, rate, game, g)
		if err != nil {
			return fmt.Errorf("server: resume match: %w", err)
		}
		if saved != 0 {
			logf("server: resumed match at tick %d", saved)
		}
	}
	start := time.Now()
	now := func() time.Duration { return time.Since(start) }
	if err := app.SetTickDriver(g.Driver(now, func() []byte { return nil })); err != nil {
		return err
	}
	var advert *advertisement
	if cfg.Listing != nil {
		advert, err = cfg.Listing.register(udp.Addr(), keys[0], game.Match, cmp.Or(cfg.MaxPlayers, len(cfg.Players)))
		if err != nil {
			return fmt.Errorf("server: list game: %w", err)
		}
		defer advert.close()
	}
	if cfg.Ready != nil {
		cfg.Ready(udp.Addr())
	}
	logf("server: listening on %v for %d players at %d ticks a second", udp.Addr(), len(cfg.Players), rate)

	tick := time.Second / time.Duration(rate)
	timer := time.NewTicker(tick)
	defer timer.Stop()
	done := 0
	connected := make([]bool, len(keys))
	players := 0
	saver := newSaver()
	defer saver.wait()
	var saving uint64 // the tick of the save being written
	for {
		select {
		case <-ctx.Done():
			logf("server: shutting down")
			if err := saver.wait(); err != nil {
				return fmt.Errorf("server: save match at tick %d: %w", saving, err)
			}
			if cfg.SaveFile != "" {
				// A newer state may have waited for that save.
				if snapshot, ok := g.HostSnapshotAfter(max(saved, saving)); ok {
					if err := saveMatch(cfg.SaveFile, cfg.Protocol, rate, game, snapshot); err != nil {
						return fmt.Errorf("server: save match at tick %d: %w", snapshot.Boundary.Tick, err)
					}
				}
			}
			return nil
		case <-timer.C:
		}
		due := int(now()/tick) - done
		if due <= 0 {
			continue
		}
		done += due
		due = min(due, max(1, int(catchUp/tick)))
		app.Clock().RequestTicks(due)
		err := app.FrameUpdate(0)
		if d := (*online.DivergedError)(nil); errors.As(err, &d) {
			logf("server: player %d went another way after tick %d", d.Player, d.Tick)
			g.Drop(d.Player)
			err = nil
		}
		if err != nil {
			return err
		}
		if cfg.SaveFile != "" {
			if finished, err := saver.poll(); err != nil {
				return fmt.Errorf("server: save match at tick %d: %w", saving, err)
			} else if finished {
				saved = saving
				logf("server: saved match at tick %d", saved)
			}
			if !saver.busy {
				if snapshot, ok := g.HostSnapshotAfter(saved); ok {
					saving = snapshot.Boundary.Tick
					saver.start(func() error { return saveMatch(cfg.SaveFile, cfg.Protocol, rate, game, snapshot) })
				}
			}
		}
		for p := 1; p < len(keys); p++ {
			if c := g.Connected(p); c != connected[p] {
				connected[p] = c
				if c {
					players++
				} else {
					players--
				}
				logf("server: player %d connected: %v", p, c)
			}
		}
		if advert != nil {
			if err := advert.refresh(now(), players); err != nil {
				// A directory outage must not disconnect active players.
				logf("server: refresh listing: %v", err)
			}
		}
	}
}
