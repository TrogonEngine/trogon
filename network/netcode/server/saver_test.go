package server

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/netcode/replicate"
)

// The ticks go on while a save is being written. The next save waits for it,
// and the last one is written before the server ends.
func TestSaveBesideTicks(t *testing.T) {
	probe, err := netcode.ListenUDP("127.0.0.1:0")
	if err != nil {
		t.Skip(err)
	}
	_ = probe.Close()
	var app *core.App
	var ticks, writing, writes atomic.Int64
	build := func() (WorldGame, error) {
		app = core.NewApp(store.NewPlugin())
		if err := app.Start(); err != nil {
			return WorldGame{}, err
		}
		w, err := app.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay, StateHashInterval: -1})
		if err != nil {
			return WorldGame{}, err
		}
		layout, err := replicate.NewLayout(app.MustResource[*world.Types](), replicate.Component{Name: "world.transform"})
		return WorldGame{App: app, World: w, Layout: layout}, err
	}
	began, release := make(chan struct{}, 1), make(chan struct{})
	write := func(path string, data []byte) error {
		if writing.Add(1) > 1 {
			t.Error("two saves are written at once")
		}
		defer writing.Add(-1)
		if writes.Add(1) == 1 {
			began <- struct{}{}
			<-release
		}
		return core.WriteFileAtomic(path, data)
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	file := filepath.Join(t.TempDir(), "world.save")
	result := make(chan error, 1)
	go func() {
		result <- runWorld(ctx, WorldConfig{
			Listen: "127.0.0.1:0", MaxPlayers: 1, Key: netcode.GenerateKey(), Game: build, SaveFile: file, SaveEvery: time.Millisecond,
			Authorize: func(netcode.PublicKey) bool { return true },
			Transport: func(u netcode.Transport) (netcode.Transport, error) { return counting{u, &ticks}, nil },
		}, write)
	}()
	limit := time.After(10 * time.Second)
	select {
	case <-began:
	case <-limit:
		t.Fatal("no save")
	}
	for before := ticks.Load(); ticks.Load() < before+10; time.Sleep(time.Millisecond) {
		select {
		case <-limit:
			close(release)
			t.Fatal("the ticks wait for the save")
		default:
		}
	}
	if n := writes.Load(); n != 1 {
		t.Errorf("%d saves began before the first one ended", n)
	}
	stop()
	close(release)
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	if writes.Load() < 2 || writing.Load() != 0 {
		t.Errorf("%d saves, %d still being written", writes.Load(), writing.Load())
	}
	data, err := os.ReadFile(file)
	if err != nil || len(data) == 0 {
		t.Fatalf("%d bytes, %v", len(data), err)
	}
	types := world.NewTypes()
	for _, ct := range world.EngineTypes() {
		if err := types.Add(ct); err != nil {
			t.Fatal(err)
		}
	}
	if loaded, err := loadWorld(file, "", store.NewStore(types)); !loaded || err != nil {
		t.Errorf("loaded %v, %v", loaded, err)
	}
}

// counting counts how often the endpoint asks for datagrams: once a tick, as
// none come.
type counting struct {
	netcode.Transport
	n *atomic.Int64
}

func (c counting) Receive(now time.Duration, b []byte) (int, netip.AddrPort, bool) {
	c.n.Add(1)
	return c.Transport.Receive(now, b)
}

func TestSaver(t *testing.T) {
	s := newSaver()
	if finished, err := s.poll(); finished || err != nil || s.wait() != nil {
		t.Error("a save that never began ended")
	}
	bad := errors.New("disk full")
	s.start(func() error { return bad })
	if err := s.wait(); !errors.Is(err, bad) || s.busy {
		t.Errorf("busy %v, %v", s.busy, err)
	}
	s.start(func() error { panic("no") })
	if err := s.wait(); err == nil {
		t.Error("a panic is no error")
	}
}
