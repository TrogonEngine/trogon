package lobby

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/trogonengine/trogon/network/netcode"
	_ "modernc.org/sqlite"
)

// Each host has its own connections and no shared Go state.
func sqlHost(t *testing.T, file string) *Cluster {
	t.Helper()
	db, err := sql.Open("sqlite", file+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	host, err := NewSQLCluster(t.Context(), db, "test", 32)
	if err != nil {
		t.Fatal(err)
	}
	return host
}

func TestSQLFailover(t *testing.T) {
	ctx := t.Context()
	file := filepath.Join(t.TempDir(), "lobby.db")
	a, b := sqlHost(t, file), sqlHost(t, file)
	q := Queue{Region: "south", MinPlayers: 2, MaxPlayers: 2}
	owner := netcode.PublicKey{1}
	r, err := a.Create(ctx, owner, q)
	if err != nil {
		t.Fatal(err)
	}
	other := q
	other.Region = "east"
	if _, err = b.FindOrCreate(ctx, owner, other); !errors.Is(err, ErrAlreadyJoined) {
		t.Fatal(err)
	}
	if _, err = b.Join(ctx, other, r.ID, netcode.PublicKey{2}); !errors.Is(err, ErrNoRoom) {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var errs [2]error
	for i, host := range []*Cluster{a, b} {
		wg.Go(func() { _, errs[i] = host.Join(ctx, q, r.ID, netcode.PublicKey{byte(i + 2)}) })
	}
	wg.Wait()
	if !(errs[0] == nil && errors.Is(errs[1], ErrFull) || errs[1] == nil && errors.Is(errs[0], ErrFull)) {
		t.Fatal(errs)
	}
	r, err = b.Room(ctx, q, r.ID)
	if err != nil || len(r.Members) != 2 {
		t.Fatal(err, r)
	}
	if _, err = a.SetReady(ctx, q, r.ID, owner, true); err != nil {
		t.Fatal(err)
	}
	if err = a.shared.db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = a.Create(ctx, netcode.PublicKey{9}, q); err == nil {
		t.Fatal("offline host created a local duplicate")
	}
	if r, err = b.SetReady(ctx, q, r.ID, r.Members[1].Key, true); err != nil || !r.Members[0].Ready {
		t.Fatal(err, r)
	}
	// Restart with no in-memory copy of the preceding votes.
	c := sqlHost(t, file)
	var results [2]Roster
	for i, host := range []*Cluster{b, c} {
		wg.Go(func() { results[i], errs[i] = host.Start(ctx, q, r.ID, owner, netcode.PublicKey{42}) })
	}
	wg.Wait()
	if !(errs[0] == nil && errors.Is(errs[1], ErrNoRoom) || errs[1] == nil && errors.Is(errs[0], ErrNoRoom)) {
		t.Fatal(errs)
	}
	for i, rr := range results {
		if errs[i] == nil && (len(rr.Keys) != 3 || rr.Keys[1] != owner || rr.Keys[2] != r.Members[1].Key) {
			t.Fatal(rr)
		}
	}
	if next, err := c.FindOrCreate(ctx, owner, q); err != nil || next.ID <= r.ID {
		t.Fatal(err, next)
	}
}

func TestSQLExpiryAndIsolation(t *testing.T) {
	ctx := t.Context()
	file := filepath.Join(t.TempDir(), "lobby.db")
	a, b := sqlHost(t, file), sqlHost(t, file)
	now := time.Date(2026, 12, 23, 10, 20, 0, 0, time.UTC)
	a.shared.now = func() time.Time { return now }
	b.shared.now = a.shared.now
	q := Queue{MinPlayers: 1, MaxPlayers: 4}
	key := netcode.PublicKey{8}
	r, err := a.FindOrCreate(ctx, key, q)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.FindOrCreate(ctx, netcode.PublicKey{7}, q); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SetReady(ctx, q, r.ID, key, true); err != nil {
		t.Fatal(err)
	}
	now = now.Add(Lease / 2)
	if err = b.Heartbeat(ctx, q, r.ID, key); err != nil {
		t.Fatal(err)
	}
	now = now.Add(Lease / 2)
	r, err = a.Room(ctx, q, r.ID)
	if err != nil || len(r.Members) != 1 || r.Members[0].Ready || r.Members[0].Key != key {
		t.Fatal(err, r)
	}
	now = now.Add(Lease / 2)
	if _, err = b.Room(ctx, q, r.ID); !errors.Is(err, ErrNoRoom) {
		t.Fatal(err)
	}
	now = now.Add(-time.Second)
	if _, err = a.Room(ctx, q, r.ID); !errors.Is(err, ErrNoRoom) {
		t.Fatal("slow host revived an expired seat", err)
	}
	if _, err = NewSQLCluster(ctx, a.shared.db, "test", 1); err == nil {
		t.Fatal("accepted an inconsistent room limit")
	}
	x, err := NewSQLCluster(ctx, b.shared.db, "another", 1)
	if err != nil {
		t.Fatal(err)
	}
	if room, err := x.Create(ctx, key, q); err != nil || room.ID != 1 {
		t.Fatal(room, err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = x.Room(cancelled, q, 1); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err = b.shared.db.ExecContext(ctx, `UPDATE trogon_lobby SET snapshot='{}' WHERE pool='test'`); err != nil {
		t.Fatal(err)
	}
	if _, err = a.Create(ctx, key, q); !errors.Is(err, errSnapshot) {
		t.Fatal("corrupt store was reset", err)
	}
}

func TestSQLConcurrentMatching(t *testing.T) {
	file := filepath.Join(t.TempDir(), "lobby.db")
	hosts := []*Cluster{sqlHost(t, file), sqlHost(t, file), sqlHost(t, file)}
	q := Queue{MinPlayers: 1, MaxPlayers: 8}
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			_, err := hosts[i%len(hosts)].FindOrCreate(t.Context(), netcode.PublicKey{byte(i + 1)}, q)
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	keys := make(map[netcode.PublicKey]bool)
	for _, id := range []uint64{1, 2} {
		r, err := hosts[id].Room(t.Context(), q, id)
		if err != nil || len(r.Members) != 8 {
			t.Fatal(err, r)
		}
		for _, m := range r.Members {
			keys[m.Key] = true
		}
	}
	if len(keys) != 16 {
		t.Fatal(keys)
	}
}

// Without a busy timeout SQLite answers at once with an error while another
// connection has the file. Each operation waits for its turn all the same.
func TestSQLiteWithoutTimeout(t *testing.T) {
	ctx := t.Context()
	file := filepath.Join(t.TempDir(), "lobby.db")
	open := func() *sql.DB {
		db, err := sql.Open("sqlite", file)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		return db
	}
	other, err := open().Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	var host *Cluster
	q := Queue{MinPlayers: 1, MaxPlayers: 8}
	player, server := netcode.PublicKey{1}, netcode.PublicKey{2}
	var room Room
	for _, op := range []struct {
		name string
		run  func() error
	}{
		{"open", func() (err error) { host, err = NewSQLCluster(ctx, open(), "test", 32); return }},
		{"find or create", func() (err error) { room, err = host.FindOrCreate(ctx, player, q); return }},
		{"room", func() error { _, err := host.Room(ctx, q, room.ID); return err }},
		{"ready", func() error { _, err := host.SetReady(ctx, q, room.ID, player, true); return err }},
		{"start", func() error { _, err := host.Start(ctx, q, room.ID, player, server); return err }},
		{"recover", func() error { _, err := host.RecoverStart(ctx, q, room.ID, player, server); return err }},
		{"confirm", func() error { return host.ConfirmStart(ctx, q, room.ID, player, server) }},
	} {
		if _, err := other.ExecContext(ctx, "BEGIN EXCLUSIVE"); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- op.run() }()
		time.Sleep(200 * time.Millisecond)
		if _, err := other.ExecContext(ctx, "COMMIT"); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatalf("%s: %v", op.name, err)
		}
	}
	// Players of two servers at the same moment.
	hosts := []*Cluster{host, nil}
	if hosts[1], err = NewSQLCluster(ctx, open(), "test", 32); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range 12 {
		wg.Go(func() {
			key := netcode.PublicKey{byte(i + 1)}
			r, err := hosts[i%2].FindOrCreate(ctx, key, q)
			if err == nil {
				err = hosts[i%2].Heartbeat(ctx, q, r.ID, key)
			}
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
}

// A server can finish the match even if every process that admitted a
// player has exited. Each subprocess gets only a database path and role.
func TestSQLProcessHandoff(t *testing.T) {
	if testing.Short() || runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
		t.Skip("needs subprocesses")
	}
	ctx := t.Context()
	q := Queue{MinPlayers: 2, MaxPlayers: 2, Region: "south"}
	a, b := netcode.PublicKey{1}, netcode.PublicKey{2}
	if path := os.Getenv("TROGON_TEST_LOBBY_PATH"); path != "" {
		c := sqlHost(t, path)
		switch os.Getenv("TROGON_TEST_LOBBY_ROLE") {
		case "open":
			if r, err := c.FindOrCreate(ctx, a, q); err != nil || r.ID != 1 {
				t.Fatal(err, r)
			}
		case "join":
			if r, err := c.FindOrCreate(ctx, b, q); err != nil || r.ID != 1 || len(r.Members) != 2 {
				t.Fatal(err, r)
			}
			if _, err := c.SetReady(ctx, q, 1, b, true); err != nil {
				t.Fatal(err)
			}
		default:
			t.Fatal("unknown server role")
		}
		return
	}
	path := filepath.Join(t.TempDir(), "handoff.db")
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"open", "join"} {
		cmd := exec.CommandContext(ctx, binary, "-test.run=^TestSQLProcessHandoff$", "-test.timeout=15s")
		cmd.Env = append(os.Environ(), "TROGON_TEST_LOBBY_PATH="+path, "TROGON_TEST_LOBBY_ROLE="+role)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %s", role, err, out)
		}
	}
	c := sqlHost(t, path)
	if _, err = c.SetReady(ctx, q, 1, a, true); err != nil {
		t.Fatal(err)
	}
	roster, err := c.Start(ctx, q, 1, a, netcode.PublicKey{})
	if err != nil || len(roster.Keys) != 2 || roster.Keys[0] != a || roster.Keys[1] != b {
		t.Fatal(err, roster)
	}
}
