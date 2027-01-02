// Command dedicated runs a small game on a dedicated server: no window, GPU
// or audio, and no player at the machine. With -introducer-secret the same
// socket also introduces players to each other through their NATs, and with
// -relay it relays for those who cannot reach each other.
//
//	dedicated -players players.txt -key server.key -listen :7777
//	dedicated -players players.txt -listen 127.0.0.1:7777 -directory 127.0.0.1:8080
//	dedicated -introducer-secret secret.key -issue-token lobby
//
// It prints "ready ADDRESS KEY" once it listens, and stops cleanly on SIGINT
// or SIGTERM: the players hear of it at once.
package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/netip"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/netcode/online"
	"github.com/trogonengine/trogon/network/netcode/rollback"
	"github.com/trogonengine/trogon/network/netcode/server"
	"github.com/trogonengine/trogon/network/netcode/transport/traverse"
)

// Protocol and Match name the game. Clients must use the same.
const Protocol = "tally/1"

var Match = online.Match{Build: 1, Rules: 1, Content: 1}

// tally adds up what every player does. The server, player 0, does nothing.
type tally struct {
	core.BasePlugin
	s   *rollback.Session
	sum uint64
}

func (*tally) ID() string { return "example.tally" }

// The tick and last inputs are handled by rollback. The only other
// state affecting this game's next tick is the accumulated tally.
func (p *tally) snapshots(c *online.Config) {
	c.SnapshotInterval = 60
	c.SaveSnapshot = func() ([]byte, error) {
		return binary.BigEndian.AppendUint64(nil, p.sum), nil
	}
	c.LoadSnapshot = func(data []byte) error {
		if len(data) != 8 {
			return errors.New("invalid tally snapshot")
		}
		p.sum = binary.BigEndian.Uint64(data)
		return nil
	}
}

func (p *tally) Build(app *core.App) error {
	return app.AddSystem(core.FixedUpdate, core.System{Name: "tally", Run: func(*core.SystemCtx) {
		for i := range p.s.Players() {
			for _, b := range p.s.Command(i) {
				p.sum = p.sum*31 + uint64(b) + uint64(i)
			}
		}
	}})
}

// NewGame starts the game of one slot: the server's, or a player's.
func NewGame(slots, local int) (*core.App, *rollback.Session, *tally, error) {
	t := &tally{}
	app := core.NewApp(store.NewPlugin(), t)
	if err := app.Start(); err != nil {
		return nil, nil, nil, err
	}
	w, err := app.CreateWorld(core.WorldConfig{Name: "tally", Mode: core.WorldPlay, StateHashInterval: -1})
	if err == nil {
		w.SetCheckpointResource(t, func() (func() error, error) {
			was := t.sum
			return func() error { t.sum = was; return nil }, nil
		})
		err = w.AddStateHashSource("tally", func(h *core.StateHasher) { h.Uint64(t.sum) })
	}
	if err == nil {
		t.s, err = rollback.New(rollback.Config{App: app, World: w, Players: slots, Local: local, Delay: 2})
	}
	if err != nil {
		_ = app.Shutdown()
		return nil, nil, nil, err
	}
	return app, t.s, t, nil
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("dedicated", flag.ContinueOnError)
	listen := flags.String("listen", server.DefaultListen, "UDP `address` to serve on")
	rate := flags.Int("tickrate", server.DefaultTickRate, "ticks a second")
	maxPlayers := flags.Int("max-players", 0, "players connected at once, 0 for all")
	keyFile := flags.String("key", "server.key", "`file` with the server's identity; made if missing")
	playersFile := flags.String("players", "", "`file` with the players' public keys in hexadecimal, one a line, in slot order")
	saveFile := flags.String("save", "", "resume and save the match in this `file` every 60 confirmed ticks")
	var listing listingFlags
	listing.bind(flags)
	secretFile := flags.String("introducer-secret", "", "`file` with the introducer's secret; made if missing. Introduces players too")
	relay := flags.Bool("relay", false, "relay for players who cannot reach each other (with -introducer-secret)")
	issue := flags.String("issue-token", "", "print a token for this `room` of the introducer, a name of at most 16 bytes, valid for a day, and stop")
	if err := flags.Parse(args); err != nil {
		return err
	}
	var secret []byte
	if *secretFile != "" {
		var err error
		if secret, err = readOrMake(*secretFile); err != nil {
			return err
		}
	}
	if *issue != "" {
		if secret == nil {
			return errors.New("-issue-token needs -introducer-secret")
		}
		var room traverse.Room
		if len(*issue) > len(room) {
			return fmt.Errorf("the room name %q has %d bytes, the most is %d", *issue, len(*issue), len(room))
		}
		copy(room[:], *issue)
		tok, err := traverse.IssueToken(secret, room, time.Now().Add(24*time.Hour))
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(out, hex.EncodeToString(tok[:]))
		return err
	}
	keyBytes, err := readOrMake(*keyFile)
	if err != nil {
		return err
	}
	key, err := netcode.NewPrivateKey(keyBytes)
	if err != nil {
		return err
	}
	players, err := readKeys(*playersFile)
	if err != nil {
		return err
	}
	var game *tally
	cfg := server.Config{
		Listen: *listen, TickRate: *rate, MaxPlayers: *maxPlayers,
		Key: key, Protocol: Protocol, Players: players, SaveFile: *saveFile,
		Game: func(slots int) (*core.App, *rollback.Session, error) {
			app, s, p, err := NewGame(slots, 0)
			game = p
			return app, s, err
		},
		Online: func(c *online.Config) {
			c.Match = Match
			game.snapshots(c) // also without -save, for those who join late
		},
		Ready: func(a netip.AddrPort) {
			fmt.Fprintln(out, "ready", a, key.Public())
		},
		Logf: log.Printf,
	}
	if secret != nil {
		cfg.Transport = func(t netcode.Transport) (netcode.Transport, error) {
			return traverse.NewServer(t, traverse.ServerConfig{Secret: secret, Relay: *relay})
		}
	}
	return listing.serve(ctx, cfg, out)
}

// readOrMake reads 32 bytes in hexadecimal from a file, or makes them and
// writes the file, readable by its owner only.
func readOrMake(name string) ([]byte, error) {
	b, err := os.ReadFile(name)
	if errors.Is(err, os.ErrNotExist) {
		b = make([]byte, 32)
		_, _ = rand.Read(b)
		return b, os.WriteFile(name, []byte(hex.EncodeToString(b)+"\n"), 0o600)
	}
	if err != nil {
		return nil, err
	}
	return hex.DecodeString(strings.TrimSpace(string(b)))
}

func readKeys(name string) ([]netcode.PublicKey, error) {
	if name == "" {
		return nil, errors.New("-players is required")
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var keys []netcode.PublicKey
	lines := bufio.NewScanner(f)
	for lines.Scan() {
		line := strings.TrimSpace(lines.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		b, err := hex.DecodeString(line)
		if err != nil || len(b) != len(netcode.PublicKey{}) {
			return nil, fmt.Errorf("%s: %q is no public key", name, line)
		}
		keys = append(keys, netcode.PublicKey(b))
	}
	return keys, lines.Err()
}
