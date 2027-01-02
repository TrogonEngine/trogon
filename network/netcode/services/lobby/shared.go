package lobby

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/trogonengine/trogon/network/netcode"
)

// One row per matchmaking pool. Each update is conditional on the exact
// revision read, including after a server restart. Only committed replies
// reach the game. No leader, peer discovery or lease timer is required.
//
// Each seat's lease has a row of its own. A heartbeat changes only that, so it
// costs the same in a large pool and no revision. Seats come and go together
// with a revision of the pool.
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
	ID      uint64
	Queue   Queue
	Members []savedMember
}

// savedMember has the key as a slice, which JSON writes as base64.
type savedMember struct {
	Key   []byte
	Ready bool `json:",omitzero"`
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
	for _, table := range []string{createPools, createLeases, createReceipts} {
		if err := createTable(ctx, db, table); err != nil {
			return nil, err
		}
	}
	if _, err := execute(ctx, db, `INSERT INTO trogon_lobby(pool,capacity,revision,snapshot)
		VALUES ($1,$2,0,'{}') ON CONFLICT(pool) DO NOTHING`, pool, maxRooms); err != nil {
		return nil, err
	}
	s := &sharedDirectory{db: db, pool: pool, capacity: maxRooms, now: time.Now}
	if _, _, _, _, err := s.read(ctx); err != nil {
		return nil, err
	}
	return &Cluster{shared: s}, nil
}

const createPools = `CREATE TABLE IF NOT EXISTS trogon_lobby (
	pool TEXT PRIMARY KEY, capacity BIGINT NOT NULL,
	revision BIGINT NOT NULL, snapshot TEXT NOT NULL)`

// The queue is there for a heartbeat to check without a look at the room.
const createLeases = `CREATE TABLE IF NOT EXISTS trogon_lobby_leases (
	pool TEXT NOT NULL, player TEXT NOT NULL, room TEXT NOT NULL,
	queue TEXT NOT NULL, expires BIGINT NOT NULL, PRIMARY KEY(pool,player))`

// renewLease never shortens a lease, whatever the clock of the server says.
const renewLease = `UPDATE trogon_lobby_leases SET expires=CASE WHEN expires<$1 THEN $1 ELSE expires END
	WHERE pool=$2 AND player=$3 AND room=$4 AND queue=$5 AND expires>$6`

// readPool is one statement, so that the seats fit the rooms. The first
// column is -1 for a seat.
const readPool = `SELECT revision,capacity,snapshot FROM trogon_lobby WHERE pool=$1
	UNION ALL SELECT -1,expires,player FROM trogon_lobby_leases WHERE pool=$1`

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

// read returns the pool as it is now, without the seats whose lease is over, and
// how many those were.
func (s *sharedDirectory) read(ctx context.Context) (d *Directory, revision int64, now time.Time, expired int, err error) {
	fail := func(err error) (*Directory, int64, time.Time, int, error) { return nil, 0, time.Time{}, 0, err }
	var capacity int64
	var raw string
	var leases map[string]int64
	err = whenUnlocked(ctx, func() error {
		revision, leases = -1, map[string]int64{}
		rows, err := s.db.QueryContext(ctx, readPool, s.pool)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var kind, number int64
			var text string
			if err := rows.Scan(&kind, &number, &text); err != nil {
				return err
			}
			if kind < 0 {
				leases[text] = number
			} else {
				revision, capacity, raw = kind, number, text
			}
		}
		return rows.Err()
	})
	if err != nil {
		return fail(err)
	}
	if revision < 0 {
		return fail(sql.ErrNoRows)
	}
	if capacity != int64(s.capacity) {
		return fail(fmt.Errorf("lobby: capacity of %q is %d, requested %d", s.pool, capacity, s.capacity))
	}
	var saved savedDirectory
	if json.Unmarshal([]byte(raw), &saved) != nil || len(saved.Rooms) > s.capacity ||
		revision > 0 && (saved.Updated.IsZero() || saved.LastID == 0) {
		return fail(errSnapshot)
	}
	// Clamp a slow host to the committed time, so that it does not give back
	// a seat that another one has freed.
	if now = s.now().UTC(); now.Before(saved.Updated) {
		now = saved.Updated
	}
	d, _ = New(s.capacity)
	d.lastID = saved.LastID
	for _, item := range saved.Rooms {
		if item.ID == 0 || item.ID > d.lastID || d.rooms[item.ID] != nil || !validQueue(item.Queue) ||
			len(item.Members) == 0 || len(item.Members) > item.Queue.MaxPlayers {
			return fail(errSnapshot)
		}
		r := &Room{ID: item.ID, Queue: item.Queue, Members: make([]Member, len(item.Members))}
		d.rooms[r.ID] = r
		for i, m := range item.Members {
			if len(m.Key) != len(netcode.PublicKey{}) {
				return fail(errSnapshot)
			}
			key := netcode.PublicKey(m.Key)
			until, leased := leases[key.String()]
			if _, twice := d.leases[key]; twice || !leased || key == (netcode.PublicKey{}) {
				return fail(errSnapshot)
			}
			r.Members[i] = Member{Key: key, Ready: m.Ready}
			d.leases[key] = time.Duration(until-now.UnixMilli()) * time.Millisecond
		}
	}
	if len(leases) != len(d.leases) {
		return fail(errSnapshot)
	}
	return d, revision, now, d.expire(), nil
}

func (d *Directory) encodeSnapshot(now time.Time) ([]byte, error) {
	out := savedDirectory{LastID: d.lastID, Updated: now}
	for _, id := range slices.Sorted(maps.Keys(d.rooms)) {
		r := d.rooms[id]
		item := savedRoom{ID: r.ID, Queue: r.Queue, Members: make([]savedMember, len(r.Members))}
		for i, m := range r.Members {
			item.Members[i] = savedMember{Key: m.Key[:], Ready: m.Ready}
		}
		out.Rooms = append(out.Rooms, item)
	}
	return json.Marshal(out)
}

func roomName(id uint64) string { return strconv.FormatUint(id, 10) }

func queueName(q Queue) (string, error) {
	b, err := json.Marshal(q)
	return string(b), err
}

// heartbeat renews a lease without a look at the pool. It reports false if
// there is none to renew.
func (s *sharedDirectory) heartbeat(ctx context.Context, op operation) (bool, error) {
	queue, err := queueName(op.Queue)
	if err != nil {
		return false, err
	}
	now := s.now()
	res, err := execute(ctx, s.db, renewLease, now.Add(Lease).UnixMilli(), s.pool, op.Player.String(), roomName(op.ID), queue, now.UnixMilli())
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func (s *sharedDirectory) call(ctx context.Context, op operation) (reply, error) {
	if op.Op == "heartbeat" {
		if ok, err := s.heartbeat(ctx, op); ok || err != nil {
			return reply{}, err
		}
		// The room or the seat is gone. The pool tells which.
	}
	for attempt := 0; attempt < 64; attempt++ {
		d, rev, now, expired, err := s.read(ctx)
		if err != nil {
			return reply{}, err
		}
		// Persist expired seats even on a read so another host cannot
		// revive a closed room.
		result, opErr := d.apply(op)
		if expired == 0 && (opErr != nil || op.Op == "room" || op.Op == "list") {
			return result, opErr
		}
		raw, err := d.encodeSnapshot(now)
		if err != nil {
			return reply{}, err
		}
		c := change{rev: rev, snapshot: string(raw), now: now, expired: expired}
		if opErr == nil {
			c.op, c.result = op, result
		}
		var committed bool
		err = whenUnlocked(ctx, func() (err error) {
			committed, err = s.commit(ctx, c)
			return err
		})
		if err != nil {
			return reply{}, err
		}
		if committed {
			return result, opErr
		}
		// Another host won the revision, or a player renewed a seat that was
		// about to expire. Re-evaluate the operation against the new
		// membership and votes, not the stale local result.
		select {
		case <-ctx.Done():
			return reply{}, ctx.Err()
		case <-time.After(pause(attempt)):
		}
	}
	return reply{}, errors.New("lobby: shared directory busy")
}

// change is what a call does to the pool that it read.
type change struct {
	rev      int64
	snapshot string
	now      time.Time
	expired  int       // seats
	op       operation // empty if only seats expired
	result   reply
}

const updatePool = `UPDATE trogon_lobby SET snapshot=$1,revision=revision+1
	WHERE pool=$2 AND revision=$3`

// commit writes the rooms, the seats and the receipt of a start, or nothing.
// Losing the revision race must leave the winner's change untouched. It reports
// false then, and also if a seat that expired was renewed meanwhile.
func (s *sharedDirectory) commit(ctx context.Context, c change) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	// do runs a statement and reports whether it changed so many rows.
	do := func(rows int, query string, args ...any) (bool, error) {
		res, err := tx.ExecContext(ctx, query, args...)
		if err != nil {
			return false, err
		}
		n, err := res.RowsAffected()
		return n == int64(rows), err
	}
	if ok, err := do(1, updatePool, c.snapshot, s.pool, c.rev); !ok || err != nil {
		return false, err
	}
	if c.expired > 0 {
		ok, err := do(c.expired, `DELETE FROM trogon_lobby_leases WHERE pool=$1 AND expires<=$2`, s.pool, c.now.UnixMilli())
		if !ok || err != nil {
			return false, err
		}
	}
	player, until := c.op.Player.String(), c.now.Add(Lease).UnixMilli()
	queue, err := queueName(c.op.Queue)
	if err != nil {
		return false, err
	}
	ok := true
	switch c.op.Op {
	case "find", "create", "join":
		ok, err = do(1, `INSERT INTO trogon_lobby_leases(pool,player,room,queue,expires) VALUES($1,$2,$3,$4,$5)`,
			s.pool, player, roomName(c.result.Room.ID), queue, until)
	case "ready", "heartbeat":
		ok, err = do(1, renewLease, until, s.pool, player, roomName(c.op.ID), queue, c.now.UnixMilli())
	case "leave":
		ok, err = do(1, `DELETE FROM trogon_lobby_leases WHERE pool=$1 AND player=$2`, s.pool, player)
	case "start":
		players := len(c.result.Roster.Keys)
		if c.op.Server != (netcode.PublicKey{}) {
			players--
		}
		ok, err = do(players, `DELETE FROM trogon_lobby_leases WHERE pool=$1 AND room=$2`, s.pool, roomName(c.op.ID))
		if ok && err == nil {
			err = s.addReceipt(ctx, tx, c)
		}
	}
	if !ok || err != nil {
		return false, err
	}
	return true, tx.Commit()
}
