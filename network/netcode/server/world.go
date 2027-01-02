package server

import (
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"net/netip"
	"os"
	"path/filepath"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/netcode/online"
	"github.com/trogonengine/trogon/network/netcode/replicate"
	"github.com/trogonengine/trogon/network/netcode/services/voice"
)

// Defaults of a [WorldConfig].
const (
	DefaultSendEvery = 3 // ticks: 20 times a second at 60
	DefaultSaveEvery = time.Minute

	maxWorldPlayers = 255
	maxWorldSave    = 1 << 30

	// A player speaks 50 pieces a second. More are not passed on.
	voiceRate  = 75
	voiceBurst = 25
)

// WorldConfig describes a server that owns its world; see package replicate.
// Players come and go, and need not be known before.
type WorldConfig struct {
	// Listen is the UDP address, DefaultListen when empty.
	Listen string
	// TickRate is the ticks a second, DefaultTickRate when 0. The players'
	// programs must use the same.
	TickRate int
	// SendEvery is how many ticks lie between two states of the world,
	// DefaultSendEvery when 0.
	SendEvery int
	// MaxPlayers is how many players may be connected at once, 1 to 255.
	MaxPlayers int

	// Key is the server's identity, which the players dial. Required.
	Key netcode.PrivateKey
	// Secret, Protocol and Timeout are as in [netcode.Config].
	Secret   netcode.Secret
	Protocol string
	Timeout  time.Duration
	// Authorize decides who may join, by the player's public key. Required:
	// an open server returns true.
	Authorize func(netcode.PublicKey) bool

	// Game builds the game. Required. RunWorld shuts its App down at the end.
	Game func() (WorldGame, error)
	// SaveFile, if not empty, keeps the components of all entities: it is
	// read at the start, and written every SaveEvery and at the end. What a
	// game keeps anywhere else is not saved. Use one server for each file.
	SaveFile string
	// SaveEvery is the time between two saves, DefaultSaveEvery when 0.
	SaveEvery time.Duration

	// Listing optionally advertises the game in a directory, under Match.
	Listing *Listing
	Match   online.Match
	// Transport, Ready and Logf are as in [Config].
	Transport func(netcode.Transport) (netcode.Transport, error)
	Ready     func(netip.AddrPort)
	Logf      func(format string, args ...any)
}

// WorldGame is a game whose world a server owns. All functions run between
// ticks, on the goroutine of RunWorld.
type WorldGame struct {
	// App is started, and World is a play world with the world plugin.
	App   *core.App
	World *core.World
	// Layout, Radius, BytesPerSend and Visible are as in
	// [replicate.ServerConfig].
	Layout       *replicate.Layout
	Radius       float32
	BytesPerSend int
	Visible      func(c *replicate.Client, e world.Entity) bool

	// Start is called once before players come. It fills the world, unless
	// loaded says that a save did, and tracks the entities that travel.
	Start func(s *replicate.Server, loaded bool) error
	// Join is called when a player has come, to give the player an entity.
	// After an error the player is sent away.
	Join func(p *Player) error
	// Leave is called when a player has gone, with the reason.
	Leave func(p *Player, reason error)
	// Command is called for each player before each tick with the player's
	// next command, or with ok unset if none is there. It must check the
	// bytes: they come from the player's program. It also calls SetView.
	Command func(p *Player, command []byte, ok bool)
	// Hears decides whether a player hears another. Without it nobody hears
	// anyone.
	Hears func(listener, talker *Player) bool
}

// Player is a player of a [WorldGame].
type Player struct {
	*replicate.Client
	// Number is from 1 to 255, and free again when the player has gone. The
	// voice of the player comes with it; see [voice.TalkerOf].
	Number uint8
	// Data is for the game.
	Data any

	speech   float64 // pieces that may be passed on now
	speechAt time.Duration
}

// RunWorld serves until ctx is done, then saves, tells the players and returns
// nil. An error of the game or of the first or last save ends it with that
// error. One of a save in between is reported to Logf. The ticks do not wait
// for the disk: a save is written beside them, and one that is due while the
// last is still being written comes right after it.
func RunWorld(ctx context.Context, cfg WorldConfig) error {
	return runWorld(ctx, cfg, core.WriteFileAtomic)
}

func runWorld(ctx context.Context, cfg WorldConfig, write func(path string, data []byte) error) error {
	rate, every := cmp.Or(cfg.TickRate, DefaultTickRate), cmp.Or(cfg.SendEvery, DefaultSendEvery)
	saveEvery := cmp.Or(cfg.SaveEvery, DefaultSaveEvery)
	switch {
	case cfg.Game == nil:
		return errors.New("server: no Game")
	case cfg.Authorize == nil:
		return errors.New("server: no Authorize")
	case rate < 1 || rate > maxTickRate:
		return fmt.Errorf("server: a TickRate of %d, want 1 to %d", rate, maxTickRate)
	case every < 1 || every > rate:
		return fmt.Errorf("server: SendEvery is %d ticks, want 1 to %d", every, rate)
	case cfg.MaxPlayers < 1 || cfg.MaxPlayers > maxWorldPlayers:
		return fmt.Errorf("server: MaxPlayers is %d, want 1 to %d", cfg.MaxPlayers, maxWorldPlayers)
	case saveEvery < 0:
		return errors.New("server: SaveEvery must not be negative")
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
	end, err := netcode.NewEndpoint(transport, netcode.Config{
		Key: cfg.Key, Secret: cfg.Secret, Protocol: cfg.Protocol, Timeout: cfg.Timeout,
		MaxPeers: cfg.MaxPlayers, Authorize: cfg.Authorize,
	})
	if err != nil {
		return err
	}
	defer end.Close() // tells the players

	game, err := cfg.Game()
	if err != nil {
		return err
	}
	if game.App == nil || game.World == nil {
		return errors.New("server: Game returned no App or World")
	}
	defer func() { _ = game.App.Shutdown() }()
	store, ok := world.StoreOf(game.World)
	if !ok {
		return errors.New("server: the World has no store; add the world plugin")
	}
	shown, err := replicate.NewServer(replicate.ServerConfig{
		Store: store, Layout: game.Layout, Radius: game.Radius, BytesPerSend: game.BytesPerSend, Visible: game.Visible,
	})
	if err != nil {
		return err
	}
	loaded := false
	if cfg.SaveFile != "" {
		if loaded, err = loadWorld(cfg.SaveFile, cfg.Protocol, store); err != nil {
			return fmt.Errorf("server: load world: %w", err)
		}
		if loaded {
			logf("server: loaded %d entities", store.Len())
		}
	}
	store.Propagate()
	if game.Start != nil {
		if err := game.Start(shown, loaded); err != nil {
			return err
		}
	}
	// Ticks are asked for one at a time, whatever the App did before.
	if err := game.App.SetTickDriver(func(due int, t core.Ticks) error { return t.Run(due) }); err != nil {
		return err
	}
	var advert *advertisement
	if cfg.Listing != nil {
		advert, err = cfg.Listing.register(udp.Addr(), cfg.Key.Public(), cfg.Match, cfg.MaxPlayers)
		if err != nil {
			return fmt.Errorf("server: list game: %w", err)
		}
		defer advert.close()
	}
	if cfg.Ready != nil {
		cfg.Ready(udp.Addr())
	}
	logf("server: listening on %v for %d players at %d ticks a second", udp.Addr(), cfg.MaxPlayers, rate)

	h := &worldHost{game: game, shown: shown, end: end, players: map[*netcode.Peer]*Player{}, logf: logf}
	start := time.Now()
	now := func() time.Duration { return time.Since(start) }
	tick := time.Second / time.Duration(rate)
	timer := time.NewTicker(tick)
	defer timer.Stop()
	done, ran, saveAt := 0, 0, saveEvery
	saver := newSaver()
	defer saver.wait()
	var save []byte
	types := store.Types()
	flush := func() error {
		return writeWorld(cfg.SaveFile, cfg.Protocol, types, save, write)
	}
	for {
		select {
		case <-ctx.Done():
			logf("server: shutting down")
			if cfg.SaveFile != "" {
				if err := saver.wait(); err != nil {
					logf("server: save world: %v", err)
				}
				save = appendSave(save[:0], cfg.Protocol, store)
				if err := flush(); err != nil {
					return fmt.Errorf("server: save world: %w", err)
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
		for range min(due, max(1, int(catchUp/tick))) {
			h.receive(now())
			game.App.Clock().RequestTicks(1)
			if err := game.App.FrameUpdate(0); err != nil {
				return err
			}
			if ran++; ran%every == 0 {
				if err := shown.Send(game.App.Clock().Tick()); err != nil {
					logf("%v", err)
				}
			}
			end.Flush(now())
		}
		if _, err := saver.poll(); err != nil {
			logf("server: save world: %v", err)
		}
		if cfg.SaveFile != "" && now() >= saveAt && !saver.busy {
			save = appendSave(save[:0], cfg.Protocol, store)
			saver.start(flush)
			saveAt = now() + saveEvery
		}
		if advert != nil {
			if err := advert.refresh(now(), len(h.players)); err != nil {
				// A directory outage must not disconnect active players.
				logf("server: refresh listing: %v", err)
			}
		}
	}
}

// worldHost is what RunWorld knows of its players.
type worldHost struct {
	game    WorldGame
	shown   *replicate.Server
	end     *netcode.Endpoint
	players map[*netcode.Peer]*Player
	numbers [maxWorldPlayers + 1]*Player
	logf    func(string, ...any)
}

// receive brings players in and out and hands out their commands and voices.
func (h *worldHost) receive(now time.Duration) {
	h.end.Poll(now)
	for ev, ok := h.end.NextEvent(); ok; ev, ok = h.end.NextEvent() {
		switch ev.Kind {
		case netcode.EventConnected:
			h.join(ev.Peer, now)
		case netcode.EventClosed:
			h.leave(ev.Peer, ev.Err)
		}
	}
	h.shown.Receive()
	for _, p := range h.numbers {
		if p == nil {
			continue
		}
		_, command, ok := p.NextCommand()
		if h.game.Command != nil {
			h.game.Command(p, command, ok)
		}
		h.pass(p, now)
	}
}

func (h *worldHost) join(peer *netcode.Peer, now time.Duration) {
	n := 1
	for n < len(h.numbers) && h.numbers[n] != nil {
		n++
	}
	if n == len(h.numbers) {
		peer.Close()
		return
	}
	p := &Player{Client: h.shown.Add(peer), Number: uint8(n), speech: voiceBurst, speechAt: now}
	if h.game.Join != nil {
		if err := h.game.Join(p); err != nil {
			h.logf("server: player %d was sent away: %v", n, err)
			h.shown.Remove(p.Client)
			peer.Close()
			return
		}
	}
	h.players[peer], h.numbers[n] = p, p
	h.logf("server: player %d has come", n)
}

func (h *worldHost) leave(peer *netcode.Peer, reason error) {
	p := h.players[peer]
	if p == nil {
		return
	}
	delete(h.players, peer)
	h.numbers[p.Number] = nil
	if err := p.Err(); err != nil {
		reason = err
	}
	if h.game.Leave != nil {
		h.game.Leave(p, reason)
	}
	h.shown.Remove(p.Client)
	h.logf("server: player %d has gone: %v", p.Number, reason)
}

// pass gives what a player says to those who hear it.
func (h *worldHost) pass(from *Player, now time.Duration) {
	from.speech = min(voiceBurst, from.speech+voiceRate*(now-from.speechAt).Seconds())
	from.speechAt = now
	for b, ok := from.Peer().RecvVoice(); ok; b, ok = from.Peer().RecvVoice() {
		if h.game.Hears == nil || from.speech < 1 || voice.Check(b) != nil {
			continue
		}
		from.speech--
		voice.SetTalker(b, from.Number)
		for _, to := range h.numbers {
			if to != nil && to != from && h.game.Hears(to, from) {
				_ = to.Peer().SendVoice(b) // one who just left needs none
			}
		}
	}
}

// A save is worldMagic, the length of the protocol[2], the protocol, the
// CRC-32 of the rest[4], and the world as [world.AppendWorld] writes it.
const worldMagic = "TROGONW1"

// appendSave appends a save without its checksum. The world must stand still
// meanwhile.
func appendSave(b []byte, protocol string, store world.Store) []byte {
	b = append(b, worldMagic...)
	b = binary.BigEndian.AppendUint16(b, uint16(len(protocol)))
	b = append(b, protocol...)
	b = append(b, 0, 0, 0, 0)
	return world.AppendWorld(b, store, core.SavePersist)
}

// writeWorld validates the captured bytes before replacing the last good save.
// It can run beside the ticks without accessing the live store.
func writeWorld(path, protocol string, types *world.Types, b []byte, write func(string, []byte) error) error {
	if len(b) > maxWorldSave {
		return errors.New("the world exceeds the size limit of a save")
	}
	sum := len(worldMagic) + 2 + len(protocol)
	if err := world.CheckWorld(types, b[sum+4:], core.SavePersist); err != nil {
		return err
	}
	binary.BigEndian.PutUint32(b[sum:], crc32.ChecksumIEEE(b[sum+4:]))
	return write(path, b)
}

func loadWorld(path, protocol string, store world.Store) (bool, error) {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		// A missing parent would make the first save fail during play.
		_, err = os.Stat(filepath.Dir(path))
		return false, err
	}
	if err != nil {
		return false, err
	}
	if info.Size() > maxWorldSave {
		return false, errors.New("the save exceeds the size limit")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	head := len(worldMagic) + 2
	if len(b) < head || string(b[:len(worldMagic)]) != worldMagic {
		return false, errors.New("this is no save of a world")
	}
	n := int(binary.BigEndian.Uint16(b[head-2:]))
	if len(b) < head+n+4 {
		return false, errors.New("the save is cut off")
	}
	if string(b[head:head+n]) != protocol {
		return false, errors.New("the save belongs to a different protocol")
	}
	sum, body := binary.BigEndian.Uint32(b[head+n:]), b[head+n+4:]
	if crc32.ChecksumIEEE(body) != sum {
		return false, errors.New("the save is damaged")
	}
	return true, world.LoadWorld(store, body, core.SavePersist)
}
