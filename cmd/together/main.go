// Command together is a walk for several people over a generated world, each
// on a machine of their own (see cmd/internal/together).
//
//	together -host :7777              start a game; prints an invitation for
//	                                  every other player
//	together -host :7777 -address 203.0.113.5:7777
//	                                  the same, for players who reach this
//	                                  machine under another address
//	together -join INVITATION         play with the host; the same invitation
//	                                  brings a player back who has left, or
//	                                  lets one in late, in the first 4.8 hours
//	together ... -auto                walk by itself over the roads
//	together ... -headless            without a window; implies -auto
//	together ... -ticks 3600          quit at that tick and print its state
//	                                  hash, the same for every player
//	together ... -delay 100ms -loss 5 a worse line, one way, to try it out
//
// Walk with W, A, S and D, turn with the arrows or by dragging the mouse.
//
// An invitation is a key: whoever has it plays as that player. The game is
// encrypted, but it does not find a way through a router. Forward the UDP port
// of the host there, or play in one network.
package main

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"os/signal"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/trogonengine/trogon"
	"github.com/trogonengine/trogon/cmd/internal/together"
	"github.com/trogonengine/trogon/cmd/internal/tour"
	"github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/environment/worlds/terrain"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/scene/scenerender"
	"github.com/trogonengine/trogon/graphics/render/window"
	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/netcode/rollback"
	"github.com/trogonengine/trogon/simulation/physics"
)

// gogpu runs its loop on the main OS thread; macOS requires it.
func init() { runtime.LockOSThread() }

// linger is how long the host waits at the last tick for a guest to see it.
const linger = 15 * time.Second

// patience is how often a guest says that it cannot reach the host.
const patience = 10 * time.Second

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "together:", err)
		os.Exit(1)
	}
}

// seat is what an invitation says, and the same for the host.
type seat struct {
	host   netip.AddrPort
	seed   uint64
	player int
	key    netcode.PrivateKey
	secret netcode.Secret
	keys   []netcode.PublicKey
}

func run() error {
	listen := flag.String("host", "", "start a game on this UDP address, such as :7777")
	address := flag.String("address", "", "where guests reach the host (default: -host, or loopback for a wildcard address)")
	join := flag.String("join", "", "play with the host that gave this invitation")
	players := flag.Int("players", 2, fmt.Sprintf("with -host: how many may play, up to %d", together.MaxPlayers))
	seed := flag.Uint64("seed", 42, "with -host: which world")
	auto := flag.Bool("auto", false, "walk by itself over the roads")
	headless := flag.Bool("headless", false, "play without a window; implies -auto")
	ticks := flag.Uint64("ticks", 0, "quit at this tick and print its state hash; a multiple of 60")
	delay := flag.Duration("delay", 0, "hold back what this player sends")
	workers := flag.Int("system-workers", 0, "systems run at the same time: 0 for $"+trogon.SystemWorkersEnv+" or one per spare core, 1 for one after another (to debug)")
	loss := flag.Float64("loss", 0, "lose this much of what this player sends, in percent")
	flag.Parse()

	log := slog.New(core.NewRedactHandler(slog.NewTextHandler(os.Stderr, nil)))
	var me seat
	var err error
	switch {
	case (*listen == "") == (*join == ""):
		return errors.New("say either -host or -join; -h explains them")
	case *ticks%rollback.DefaultHashEvery != 0:
		return fmt.Errorf("-ticks %d is not a multiple of %d", *ticks, rollback.DefaultHashEvery)
	case *players < 1 || *players > together.MaxPlayers:
		return fmt.Errorf("-players %d is not from 1 to %d", *players, together.MaxPlayers)
	case *join != "":
		if me, err = parseInvitation(*join); err != nil {
			return err
		}
		*listen = ":0"
	}
	udp, err := netcode.ListenUDP(*listen)
	if err != nil {
		return err
	}
	defer udp.Close()
	line, err := withLink(udp, *delay, *loss)
	if err != nil {
		return err
	}
	if *join == "" {
		if me, err = newGame(udp.Addr(), *address, *seed, *players); err != nil {
			return err
		}
	}
	end, err := netcode.NewEndpoint(line, netcode.Config{
		Key: me.key, Secret: me.secret, Protocol: fmt.Sprintf("trogon together %d %d", me.seed, len(me.keys)),
		Authorize: func(k netcode.PublicKey) bool { return me.player == 0 && slices.Contains(me.keys[1:], k) },
	})
	if err != nil {
		return err
	}

	game := together.NewPlugin(together.Config{Seed: me.seed, Players: len(me.keys)})
	src := assets.NewMemSource()
	for _, b := range tour.Assets() {
		if err := src.Put(b); err != nil {
			return err
		}
	}
	scene := scenerender.Config{World: together.WorldName, Camera: together.Person(me.player).Camera, Log: log}
	plugins := []core.Plugin{render.NewPlugin(render.Config{Logger: log}), store.NewPlugin(),
		assets.NewPlugin(assets.Config{Source: src, Log: log}), physics.NewPlugin(), terrain.NewPlugin(together.Terrain()), game}
	p := &play{last: *ticks, start: time.Now(), game: game, auto: *auto || *headless, seat: together.Seat{Endpoint: end, Keys: me.keys, Local: me.player, Host: me.host}}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if *headless {
		scene.Width, scene.Height = 64, 36
		p.app = core.NewApp(append(plugins, null.NewPlugin(null.Config{}), scenerender.NewPlugin(scene), p)...)
		if err = trogon.ParallelSystems(p.app, *workers); err == nil {
			err = p.headless(ctx)
		}
	} else {
		scene.Surface = true
		win := window.NewPlugin(window.Config{Title: fmt.Sprintf("Together: player %d of %d", me.player+1, len(me.keys)), Width: 960, Height: 540, Logger: log})
		p.app = core.NewApp(append(plugins, win, wgpu.NewPlugin(wgpu.Config{}), scenerender.NewPlugin(scene), p)...)
		if err = trogon.ParallelSystems(p.app, *workers); err == nil {
			err = win.Drive(ctx, p.app)
		}
	}
	leave(end, line, *delay, p.now)
	if errors.Is(err, context.Canceled) {
		err = nil
	}
	return errors.Join(err, p.report())
}

// play is this machine's part in the game, as a plugin that comes last.
type play struct {
	core.BasePlugin
	app   *core.App
	game  *together.Plugin
	seat  together.Seat
	auto  bool
	last  uint64 // the tick to quit at, or 0
	start time.Time

	hash  uint64
	ended time.Duration // when the last tick was confirmed, or 0
	with  int           // players connected, as last said
	asked time.Duration // when a guest without a host last said so
}

func (*play) ID() string { return "example.together.play" }

// Requires implements [core.Plugin]: what the game needs, to start after it.
func (p *play) Requires() []core.Capability { return p.game.Requires() }

func (p *play) now() time.Duration { return time.Since(p.start) }

// Build implements [core.Plugin].
func (p *play) Build(app *core.App) error {
	return app.AddSystem(core.Update, core.System{Name: "example.together.look", Run: func(*core.SystemCtx) { p.look() }})
}

// Init joins the game, whose world is there now.
func (p *play) Init(*core.App) error {
	p.seat.Now, p.seat.Command, p.seat.OnHash = p.now, p.game.Keyboard(), p.hashed
	if p.auto {
		p.seat.Command = p.game.Guide(p.seat.Local).Command
	}
	return p.game.Join(p.seat)
}

// hashed takes the state hash of a confirmed tick.
func (p *play) hashed(h rollback.Hash) {
	if h.Tick == p.last && p.last > 0 {
		p.hash, p.ended = h.Hash, p.now()
	}
}

// look says who is there, and quits at the end.
func (p *play) look() {
	game, ok := p.game.Game()
	if !ok {
		return
	}
	with := 0
	for i := range p.seat.Keys {
		if game.Online.Connected(i) {
			with++
		}
	}
	if with != p.with {
		p.with = with
		switch {
		case p.seat.Local > 0 && with > 0:
			fmt.Printf("together: in the game at tick %d, %d ticks behind\n", game.Session.Tick(), game.Online.Behind())
		case p.seat.Local > 0:
			fmt.Printf("together: lost the host at tick %d\n", game.Session.Tick())
		default:
			fmt.Printf("together: %d of %d others play at tick %d\n", with, len(p.seat.Keys)-1, game.Session.Tick())
		}
	}
	if now := p.now(); p.seat.Local == 0 || with > 0 {
		p.asked = now
	} else if now-p.asked > patience {
		p.asked = now
		fmt.Println("together: no answer from the host; still trying")
	}
	// The host stays until the others have the last tick as well.
	if p.ended > 0 && (p.seat.Local > 0 || with == 0 || p.now()-p.ended > linger) {
		p.app.RequestQuit()
	}
}

// headless plays in real time without a window.
func (p *play) headless(ctx context.Context) (err error) {
	if err := p.app.Start(); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, p.app.Shutdown()) }()
	period := time.NewTicker(time.Second / 60)
	defer period.Stop()
	for last := time.Now(); !p.app.QuitRequested(); {
		select {
		case <-ctx.Done():
			return nil
		case <-period.C:
		}
		now := time.Now()
		if err := p.app.Frame(now.Sub(last)); err != nil {
			return err
		}
		last = now
	}
	return nil
}

// report prints how it went.
func (p *play) report() error {
	game, ok := p.game.Game()
	if !ok {
		return nil
	}
	s := game.Session.Stats()
	fmt.Printf("together: %d ticks, %d of them confirmed; simulated %d again in %d corrections, at most %d at once; waited %d times; %d commands came late\n",
		game.Session.Tick(), game.Session.Confirmed(), s.Replayed, s.Rollbacks, s.Deepest, s.Waits, s.Late)
	if p.last == 0 {
		return nil
	}
	if p.ended == 0 {
		return fmt.Errorf("the game did not reach tick %d", p.last)
	}
	fmt.Printf("together: tick %d, state hash %016x\n", p.last, p.hash)
	return nil
}

// leave tells the others, and waits until that has left the simulated line. It
// sends only when it is asked to receive. After the timeout they know anyway.
func leave(end *netcode.Endpoint, line netcode.Transport, delay time.Duration, now func() time.Duration) {
	end.Close()
	var b [netcode.MTU]byte
	for until := now() + min(delay+jitter(delay), netcode.DefaultTimeout); ; time.Sleep(time.Millisecond) {
		at := now()
		_, _, _ = line.Receive(at, b[:])
		if at >= until {
			return
		}
	}
}

func jitter(delay time.Duration) time.Duration { return delay / 10 }

// Use the transport directly only for the default link. Invalid values
// must fail before the host prints an invitation.
func withLink(udp netcode.Transport, delay time.Duration, loss float64) (netcode.Transport, error) {
	if delay == 0 && loss == 0 {
		return udp, nil
	}
	link := netcode.Link{Delay: delay, Jitter: jitter(delay), Loss: loss / 100}
	return netcode.OverLink(udp, uint64(time.Now().UnixNano()), link)
}

// newGame makes the keys of a new game and prints the invitations.
func newGame(at netip.AddrPort, address string, seed uint64, players int) (seat, error) {
	me := seat{seed: seed, key: netcode.GenerateKey(), secret: netcode.GenerateSecret()}
	me.keys = []netcode.PublicKey{me.key.Public()}
	if address == "" {
		if at.Addr().IsUnspecified() {
			at = netip.AddrPortFrom(netip.AddrFrom4([4]byte{127, 0, 0, 1}), at.Port())
		}
		address = at.String()
	}
	if _, err := resolve(address); err != nil {
		return seat{}, err
	}
	guests := make([]netcode.PrivateKey, players-1)
	for i := range guests {
		guests[i] = netcode.GenerateKey()
		me.keys = append(me.keys, guests[i].Public())
	}
	for i, k := range guests {
		fmt.Printf("together: player %d joins with: -join %s\n", i+2, invitation(address, me, i+1, k))
	}
	return me, nil
}

// invitation has all a guest needs: the host's address, the world, which player
// it is and its private key, the secret of the game and everyone's public key.
func invitation(address string, game seat, player int, key netcode.PrivateKey) string {
	b := binary.BigEndian.AppendUint64([]byte{byte(player)}, game.seed)
	b = append(append(b, key.Bytes()...), game.secret.Bytes()...)
	for _, k := range game.keys {
		b = append(b, k[:]...)
	}
	return address + "/" + base64.RawURLEncoding.EncodeToString(b)
}

func parseInvitation(text string) (seat, error) {
	bad := errors.New("this is not a whole invitation")
	address, code, _ := strings.Cut(strings.TrimSpace(text), "/")
	b, err := base64.RawURLEncoding.DecodeString(code)
	const fixed, size = 1 + 8 + 32 + 32, len(netcode.PublicKey{})
	if err != nil || len(b) < fixed+2*size || (len(b)-fixed)%size != 0 {
		return seat{}, bad
	}
	me := seat{player: int(b[0]), seed: binary.BigEndian.Uint64(b[1:])}
	if me.key, err = netcode.NewPrivateKey(b[9:41]); err != nil {
		return seat{}, bad
	}
	if me.secret, err = netcode.NewSecret(b[41:73]); err != nil {
		return seat{}, bad
	}
	for k := range slices.Chunk(b[fixed:], size) {
		me.keys = append(me.keys, netcode.PublicKey(k))
	}
	if me.player < 1 || me.player >= len(me.keys) || len(me.keys) > together.MaxPlayers || me.keys[me.player] != me.key.Public() {
		return seat{}, bad
	}
	me.host, err = resolve(address)
	return me, err
}

// resolve finds the address of a host, which may be a name.
func resolve(address string) (netip.AddrPort, error) {
	a, err := net.ResolveUDPAddr("udp", address)
	if err != nil {
		return netip.AddrPort{}, err
	}
	at := a.AddrPort()
	if !at.Addr().IsValid() || at.Port() == 0 {
		return netip.AddrPort{}, fmt.Errorf("%q is not an address with a port", address)
	}
	return netip.AddrPortFrom(at.Addr().Unmap(), at.Port()), nil
}
