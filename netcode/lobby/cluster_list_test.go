package lobby

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trogonengine/trogon/netcode"
)

// fillRooms opens, in this order, a room with one member, one with two, a
// full one and one in another queue. It returns the IDs List should give.
func fillRooms(t *testing.T, c *Cluster, q Queue) []uint64 {
	t.Helper()
	other := q
	other.Region = "elsewhere"
	key := byte(0)
	open := func(q Queue, members int) uint64 {
		var id uint64
		for i := range members {
			key++
			var r Room
			var err error
			if i == 0 {
				r, err = c.Create(t.Context(), netcode.PublicKey{key}, q)
				id = r.ID
			} else {
				_, err = c.Join(t.Context(), q, id, netcode.PublicKey{key})
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		return id
	}
	one, two := open(q, 1), open(q, 2)
	open(q, q.MaxPlayers)
	last := open(q, 1)
	open(other, 1)
	return []uint64{two, one, last}
}

func checkList(t *testing.T, c *Cluster, q Queue, want []uint64) []Room {
	t.Helper()
	rooms, err := c.List(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	var got []uint64
	for _, r := range rooms {
		got = append(got, r.ID)
		if r.Queue != q || len(r.Members) == 0 || len(r.Members) >= q.MaxPlayers {
			t.Errorf("listed a room that is not open for the queue: %+v", r)
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("listed rooms %v, want %v", got, want)
	}
	return rooms
}

func TestClusterList(t *testing.T) {
	muxes := map[string]*http.ServeMux{"left": http.NewServeMux(), "right": http.NewServeMux()}
	servers, peers := map[string]*httptest.Server{}, map[string]string{}
	for name, mux := range muxes {
		servers[name] = httptest.NewServer(mux)
		defer servers[name].Close()
		peers[name] = servers[name].URL
	}
	nodes := map[string]*Cluster{}
	for name, mux := range muxes {
		d, err := New(2000)
		if err != nil {
			t.Fatal(err)
		}
		c, err := NewCluster(name, peers, d, nil, func(*http.Request) bool { return true })
		if err != nil {
			t.Fatal(err)
		}
		mux.Handle("/", c)
		nodes[name] = c
	}
	q := Queue{Region: "south", MinPlayers: 2, MaxPlayers: 3}
	owner, remote := nodes["left"], nodes["right"]
	if owner.Owner(q) != "left" {
		owner, remote = remote, owner
	}
	checkList(t, remote, q, nil)
	want := fillRooms(t, remote, q)
	if local, far := checkList(t, owner, q, want), checkList(t, remote, q, want); !reflect.DeepEqual(local, far) {
		t.Fatalf("hosts disagree: %+v and %+v", local, far)
	}
	if rooms, err := remote.List(t.Context(), Queue{}); !errors.Is(err, ErrQueue) || rooms != nil {
		t.Fatal("invalid queue", rooms, err)
	}

	// Far more rooms than one ordinary reply holds.
	q.MaxPlayers = 100
	for q.Match.Build = 1; remote.Owner(q) == remote.self; q.Match.Build++ {
	}
	for i := range 1500 {
		if _, err := owner.Create(t.Context(), netcode.PublicKey{255, byte(i), byte(i >> 8)}, q); err != nil {
			t.Fatal(err)
		}
	}
	if rooms, err := remote.List(t.Context(), q); err != nil || len(rooms) != 1500 {
		t.Fatal("long list", len(rooms), err)
	}

	// The owner's expiry decides which rooms remain.
	owner.local.Advance(Lease)
	checkList(t, remote, q, nil)

	servers[owner.self].Close()
	if rooms, err := remote.List(t.Context(), q); err == nil || rooms != nil {
		t.Fatal("an unreachable owner must not look like an empty queue", rooms, err)
	}
}

func TestClusterListTooLong(t *testing.T) {
	big := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.CopyN(w, zeros{}, maxList+1)
	}))
	defer big.Close()
	d, _ := New(1)
	c, err := NewCluster("self", map[string]string{"self": "http://self.invalid", "big": big.URL}, d, nil, func(*http.Request) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	q := Queue{MinPlayers: 1, MaxPlayers: 2}
	for c.Owner(q) != "big" {
		q.Match.Build++
	}
	if _, err := c.List(t.Context(), q); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatal(err)
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

func TestSQLClusterList(t *testing.T) {
	store := &memoryPools{rows: map[string]poolRow{}}
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	host := func() *Cluster {
		db := sql.OpenDB(store)
		t.Cleanup(func() { db.Close() })
		c, err := NewSQLCluster(t.Context(), db, "test", 32)
		if err != nil {
			t.Fatal(err)
		}
		c.shared.now = func() time.Time { return now }
		return c
	}
	a, b := host(), host()
	q := Queue{Region: "south", MinPlayers: 2, MaxPlayers: 3}
	checkList(t, a, q, nil)
	want := fillRooms(t, a, q)
	revision := store.rows["test"].revision
	if ra, rb := checkList(t, a, q, want), checkList(t, b, q, want); !reflect.DeepEqual(ra, rb) {
		t.Fatalf("servers disagree: %+v and %+v", ra, rb)
	}
	if got := store.rows["test"].revision; got != revision {
		t.Fatalf("listing wrote the pool: revision %d, want %d", got, revision)
	}
	if _, err := b.List(t.Context(), Queue{}); !errors.Is(err, ErrQueue) {
		t.Fatal("invalid queue", err)
	}

	// Renew the oldest room alone. The others expire with no Advance call,
	// and a server with a slow clock cannot list them again.
	now = now.Add(Lease / 2)
	if err := a.Heartbeat(t.Context(), q, want[1], netcode.PublicKey{1}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(Lease / 2)
	checkList(t, b, q, want[1:2])
	now = now.Add(-time.Second)
	checkList(t, a, q, want[1:2])

	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := a.List(cancelled, q); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	store.down = true
	if rooms, err := b.List(t.Context(), q); err == nil || rooms != nil {
		t.Fatal("a database outage must not look like an empty queue", rooms, err)
	}
}

// PostgreSQL refuses to create a table that another server creates at the
// same time. The next try finds it.
func TestSQLClusterCreateRace(t *testing.T) {
	store := &memoryPools{rows: map[string]poolRow{}, busy: 2}
	db := sql.OpenDB(store)
	defer db.Close()
	if _, err := NewSQLCluster(t.Context(), db, "test", 32); err != nil {
		t.Fatal(err)
	}
	store.busy = 100
	if _, err := NewSQLCluster(t.Context(), db, "test", 32); err == nil {
		t.Fatal("ignored a database that never creates the table")
	}
	if tries := 100 - store.busy; tries != 4 {
		t.Fatalf("tried %d times", tries)
	}
}

// memoryPools is a database/sql driver for the few statements the shared
// directory uses outside of Start, so these tests need no database module.
type memoryPools struct {
	mu   sync.Mutex
	rows map[string]poolRow
	down bool
	busy int // table creations to refuse
}

type poolRow struct {
	revision, capacity int64
	snapshot           string
}

func (m *memoryPools) Connect(context.Context) (driver.Conn, error) { return memoryConn{m}, nil }
func (m *memoryPools) Driver() driver.Driver                        { return nil }

type memoryConn struct{ *memoryPools }

func (memoryConn) Prepare(string) (driver.Stmt, error) { return nil, errors.ErrUnsupported }
func (memoryConn) Begin() (driver.Tx, error)           { return nil, errors.ErrUnsupported }
func (memoryConn) Close() error                        { return nil }

func (m memoryConn) ExecContext(_ context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case m.down:
		return nil, errors.New("database is down")
	case strings.HasPrefix(query, "CREATE TABLE") && m.busy > 0:
		m.busy--
		return nil, errors.New("duplicate key value violates unique constraint")
	case strings.HasPrefix(query, "CREATE TABLE"):
		return driver.RowsAffected(0), nil
	case strings.HasPrefix(query, "INSERT INTO trogon_lobby("):
		pool := args[0].Value.(string)
		if _, found := m.rows[pool]; found {
			return driver.RowsAffected(0), nil
		}
		m.rows[pool] = poolRow{capacity: args[1].Value.(int64), snapshot: "{}"}
		return driver.RowsAffected(1), nil
	case query == updatePool:
		pool := args[1].Value.(string)
		row, found := m.rows[pool]
		if !found || row.revision != args[2].Value.(int64) {
			return driver.RowsAffected(0), nil
		}
		row.snapshot = args[0].Value.(string)
		row.revision++
		m.rows[pool] = row
		return driver.RowsAffected(1), nil
	}
	return nil, fmt.Errorf("unexpected statement %q", query)
}

func (m memoryConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.down {
		return nil, errors.New("database is down")
	}
	if !strings.HasPrefix(query, "SELECT revision,capacity,snapshot FROM trogon_lobby ") {
		return nil, fmt.Errorf("unexpected query %q", query)
	}
	row, found := m.rows[args[0].Value.(string)]
	return &memoryRows{row: row, left: found}, nil
}

type memoryRows struct {
	row  poolRow
	left bool
}

func (*memoryRows) Columns() []string { return []string{"revision", "capacity", "snapshot"} }
func (*memoryRows) Close() error      { return nil }

func (r *memoryRows) Next(dest []driver.Value) error {
	if !r.left {
		return io.EOF
	}
	r.left = false
	dest[0], dest[1], dest[2] = r.row.revision, r.row.capacity, r.row.snapshot
	return nil
}
