package lobby

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/trogonengine/trogon/netcode"
)

// One row per matchmaking pool. Each update is conditional on the exact
// revision read, including after a server restart. Only committed replies
// reach the game. No leader, peer discovery or lease timer is required.
type sharedDirectory struct {
	db       *sql.DB
	pool     string
	capacity int
	now      func() time.Time
}

type savedDirectory struct {
	LastID  uint64
	Updated time.Time
	Rooms   []savedRoom
}

type savedRoom struct {
	Room
	Remaining []time.Duration
}

// NewSQLCluster lets any game server handle the next request in pool.
// Use a common writable PostgreSQL or SQLite database, synchronized host
// clocks and the same maxRooms across servers. The caller owns db. The
// database driver is chosen by the application. The SQL mode does not
// expose an HTTP handler and does not use Directory.Advance.
func NewSQLCluster(ctx context.Context, db *sql.DB, pool string, maxRooms int) (*Cluster, error) {
	if db == nil || pool == "" || len(pool) > 128 || !utf8.ValidString(pool) {
		return nil, errors.New("lobby: invalid shared database or pool name")
	}
	if maxRooms < 1 {
		return nil, ErrCapacity
	}
	for _, table := range []string{createPools, createReceipts} {
		if err := createTable(ctx, db, table); err != nil {
			return nil, err
		}
	}
	if _, err := execute(ctx, db, `INSERT INTO trogon_lobby(pool,capacity,revision,snapshot)
		VALUES ($1,$2,0,'{}') ON CONFLICT(pool) DO NOTHING`, pool, maxRooms); err != nil {
		return nil, err
	}
	s := &sharedDirectory{db: db, pool: pool, capacity: maxRooms, now: time.Now}
	if _, _, _, err := s.read(ctx); err != nil {
		return nil, err
	}
	return &Cluster{shared: s}, nil
}

const createPools = `CREATE TABLE IF NOT EXISTS trogon_lobby (
	pool TEXT PRIMARY KEY, capacity BIGINT NOT NULL,
	revision BIGINT NOT NULL, snapshot TEXT NOT NULL)`

// createTable runs a CREATE TABLE IF NOT EXISTS. PostgreSQL refuses it when
// another server creates the same table at that moment, so it tries again.
func createTable(ctx context.Context, db *sql.DB, query string) error {
	const retries = 3
	for attempt := 0; ; attempt++ {
		_, err := execute(ctx, db, query)
		if err == nil || attempt == retries {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(20 * time.Millisecond << attempt):
		}
	}
}

// whenUnlocked runs fn, and again for some seconds while another connection
// has the SQLite file: unless the application sets a busy timeout, SQLite
// does not wait but fails, and has done nothing then.
func whenUnlocked(ctx context.Context, fn func() error) error {
	const retries = 500
	for attempt := 0; ; attempt++ {
		err := fn()
		if attempt == retries || !locked(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(pause(attempt)):
		}
	}
}

// locked goes by the text, as each driver has error types of its own.
func locked(err error) bool {
	return err != nil && (strings.Contains(err.Error(), "database is locked") ||
		strings.Contains(err.Error(), "database table is locked"))
}

// pause is how long to wait before another attempt.
func pause(attempt int) time.Duration { return time.Millisecond * time.Duration(min(attempt+1, 10)) }

func execute(ctx context.Context, db *sql.DB, query string, args ...any) (res sql.Result, err error) {
	err = whenUnlocked(ctx, func() error {
		res, err = db.ExecContext(ctx, query, args...)
		return err
	})
	return res, err
}

var errSnapshot = errors.New("lobby: invalid shared directory snapshot")

func (s *sharedDirectory) read(ctx context.Context) (*Directory, int64, time.Time, error) {
	var revision int64
	var capacity int
	var raw string
	err := whenUnlocked(ctx, func() error {
		return s.db.QueryRowContext(ctx, `SELECT revision,capacity,snapshot FROM trogon_lobby WHERE pool=$1`, s.pool).Scan(&revision, &capacity, &raw)
	})
	if err != nil {
		return nil, 0, time.Time{}, err
	}
	if capacity != s.capacity {
		return nil, 0, time.Time{}, fmt.Errorf("lobby: capacity of %q is %d, requested %d", s.pool, capacity, s.capacity)
	}
	var saved savedDirectory
	if json.Unmarshal([]byte(raw), &saved) != nil || len(saved.Rooms) > capacity || revision < 0 ||
		revision > 0 && (saved.Updated.IsZero() || saved.LastID == 0) {
		return nil, 0, time.Time{}, errSnapshot
	}
	d, _ := New(capacity)
	d.lastID = saved.LastID
	for i := range saved.Rooms {
		item := &saved.Rooms[i]
		r := &item.Room
		if r.ID == 0 || r.ID > d.lastID || d.rooms[r.ID] != nil || !validQueue(r.Queue) ||
			len(r.Members) == 0 || len(r.Members) > r.Queue.MaxPlayers || len(item.Remaining) != len(r.Members) {
			return nil, 0, time.Time{}, errSnapshot
		}
		d.rooms[r.ID] = r
		for j, m := range r.Members {
			left := item.Remaining[j]
			if m.Key == (netcode.PublicKey{}) || d.leases[m.Key] != 0 || left <= 0 || left > Lease {
				return nil, 0, time.Time{}, errSnapshot
			}
			d.leases[m.Key] = left
		}
	}
	return d, revision, saved.Updated, nil
}

func (d *Directory) encodeSnapshot(now time.Time) ([]byte, error) {
	out := savedDirectory{LastID: d.lastID, Updated: now}
	for _, id := range slices.Sorted(maps.Keys(d.rooms)) {
		r := d.rooms[id]
		item := savedRoom{Room: *r, Remaining: make([]time.Duration, len(r.Members))}
		for i, m := range r.Members {
			item.Remaining[i] = d.leases[m.Key]
		}
		out.Rooms = append(out.Rooms, item)
	}
	return json.Marshal(out)
}

func (s *sharedDirectory) call(ctx context.Context, op operation) (reply, error) {
	for attempt := 0; attempt < 64; attempt++ {
		d, rev, updated, err := s.read(ctx)
		if err != nil {
			return reply{}, err
		}
		// Clamp a slow host to the committed time. Persist expired seats
		// even on a read so another host cannot revive a closed room.
		now := s.now().UTC()
		if now.Before(updated) {
			now = updated
		}
		expired := d.Advance(now.Sub(updated))
		result, opErr := d.apply(op)
		if expired == 0 && (opErr != nil || op.Op == "room" || op.Op == "list") {
			return result, opErr
		}
		raw, err := d.encodeSnapshot(now)
		if err != nil {
			return reply{}, err
		}
		var committed bool
		if op.Op == "start" && opErr == nil {
			err = whenUnlocked(ctx, func() (err error) {
				committed, err = s.commitStart(ctx, rev, string(raw), op, result.Roster, now)
				return err
			})
		} else {
			var res sql.Result
			res, err = execute(ctx, s.db, updatePool, string(raw), s.pool, rev)
			if err == nil {
				var n int64
				n, err = res.RowsAffected()
				committed = n == 1
			}
		}
		if err != nil {
			return reply{}, err
		}
		if committed {
			return result, opErr
		}
		// Another host won the revision. Re-evaluate the operation against
		// the new membership and votes, not the stale local result.
		select {
		case <-ctx.Done():
			return reply{}, ctx.Err()
		case <-time.After(pause(attempt)):
		}
	}
	return reply{}, errors.New("lobby: shared directory busy")
}
