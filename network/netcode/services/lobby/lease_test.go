package lobby

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/trogonengine/trogon/network/netcode"
)

func revisionOf(t testing.TB, c *Cluster) (n int64) {
	t.Helper()
	if err := c.shared.db.QueryRow(`SELECT revision FROM trogon_lobby WHERE pool=$1`, c.shared.pool).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Heartbeats leave the snapshot of the pool alone, so they do not grow with it
// and do not get in the way of each other or of those who join.
func TestSQLHeartbeatsLeaveTheRooms(t *testing.T) {
	ctx := t.Context()
	file := filepath.Join(t.TempDir(), "lobby.db")
	hosts := []*Cluster{sqlHost(t, file), sqlHost(t, file)}
	q := Queue{MinPlayers: 1, MaxPlayers: 4}
	const players = 12
	rooms := make([]uint64, players)
	for i := range rooms {
		r, err := hosts[0].FindOrCreate(ctx, netcode.PublicKey{byte(i + 1)}, q)
		if err != nil {
			t.Fatal(err)
		}
		rooms[i] = r.ID
	}
	before := revisionOf(t, hosts[0])
	var wg sync.WaitGroup
	for i, id := range rooms {
		wg.Go(func() {
			for range 3 {
				if err := hosts[i%2].Heartbeat(ctx, q, id, netcode.PublicKey{byte(i + 1)}); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	if after := revisionOf(t, hosts[0]); after != before {
		t.Errorf("%d heartbeats wrote the snapshot %d times", 3*players, after-before)
	}
	other := q
	other.Region = "east"
	for _, c := range []struct {
		name string
		q    Queue
		room uint64
		key  byte
		want error
	}{
		{"another queue", other, rooms[0], 1, ErrNoRoom}, {"no such room", q, 99, 1, ErrNoRoom},
		{"another room", q, rooms[players-1], 1, ErrNotMember}, {"nobody", q, rooms[0], 200, ErrNotMember},
	} {
		if err := hosts[1].Heartbeat(ctx, c.q, c.room, netcode.PublicKey{c.key}); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
	// Who leaves takes the seat along, and gets a new one like anybody else.
	key := netcode.PublicKey{1}
	if err := hosts[0].Leave(ctx, q, rooms[0], key); err != nil {
		t.Fatal(err)
	}
	if err := hosts[1].Heartbeat(ctx, q, rooms[0], key); !errors.Is(err, ErrNotMember) {
		t.Error("renewed a seat that is free:", err)
	}
	if _, err := hosts[1].Join(ctx, q, rooms[0], key); err != nil {
		t.Error(err)
	}
}

// A heartbeat that arrives while another server frees the expired seats keeps
// its seat.
func TestSQLHeartbeatWhileExpiring(t *testing.T) {
	ctx := t.Context()
	file := filepath.Join(t.TempDir(), "lobby.db")
	a, b := sqlHost(t, file), sqlHost(t, file)
	start := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	a.shared.now = func() time.Time { return start }
	b.shared.now = func() time.Time { return start.Add(Lease - time.Second) } // a little slow
	q := Queue{MinPlayers: 1, MaxPlayers: 4}
	late, gone := netcode.PublicKey{1}, netcode.PublicKey{2}
	var room uint64
	for _, key := range []netcode.PublicKey{late, gone} {
		r, err := a.FindOrCreate(ctx, key, q)
		if err != nil {
			t.Fatal(err)
		}
		room = r.ID
	}
	asked := 0
	a.shared.now = func() time.Time { // called when the seats were read
		if asked++; asked == 1 {
			if err := b.Heartbeat(ctx, q, room, late); err != nil {
				t.Error(err)
			}
		}
		return start.Add(Lease)
	}
	r, err := a.Room(ctx, q, room)
	if err != nil || len(r.Members) != 1 || r.Members[0].Key != late {
		t.Fatalf("%+v, %v", r, err)
	}
	if asked != 2 {
		t.Errorf("read the seats %d times, want 2", asked)
	}
	// A slow server never shortens a lease.
	b.shared.now = func() time.Time { return start.Add(time.Second) }
	if err := b.Heartbeat(ctx, q, room, late); err != nil {
		t.Fatal(err)
	}
	a.shared.now = func() time.Time { return start.Add(2*Lease - 2*time.Second) }
	if _, err := a.Room(ctx, q, room); err != nil {
		t.Error(err)
	}
}

// BenchmarkSQLHeartbeat is one heartbeat in a pool where so many players wait.
func BenchmarkSQLHeartbeat(b *testing.B) {
	for _, players := range []int{200, 2000} {
		b.Run(fmt.Sprint(players), func(b *testing.B) {
			ctx := b.Context()
			db, err := sql.Open("sqlite", filepath.Join(b.TempDir(), "lobby.db")+"?_pragma=busy_timeout(5000)&_pragma=synchronous(off)")
			if err != nil {
				b.Fatal(err)
			}
			defer db.Close()
			c, err := NewSQLCluster(ctx, db, "test", players)
			if err != nil {
				b.Fatal(err)
			}
			now := time.Now()
			c.shared.now = func() time.Time { return now }
			q := Queue{MinPlayers: 1, MaxPlayers: 4}
			key := func(i int) netcode.PublicKey { return netcode.PublicKey{31: 1, 0: byte(i), 1: byte(i >> 8)} }
			rooms := make([]uint64, players)
			for i := range rooms {
				r, err := c.FindOrCreate(ctx, key(i), q)
				if err != nil {
					b.Fatal(err)
				}
				rooms[i] = r.ID
			}
			i := 0
			for b.Loop() {
				i = (i + 1) % players
				if err := c.Heartbeat(ctx, q, rooms[i], key(i)); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
