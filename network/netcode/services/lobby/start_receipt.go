package lobby

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/trogonengine/trogon/network/netcode"
)

// StartRetention bounds how long an unacknowledged roster can be recovered.
const StartRetention = 10 * time.Minute

// ErrNoSharedStore means the cluster uses HTTP queue owners without a
// durable SQL directory.
var ErrNoSharedStore = errors.New("lobby: start recovery requires a SQL cluster")

const createReceipts = `CREATE TABLE IF NOT EXISTS trogon_lobby_starts (
	pool TEXT NOT NULL, room TEXT NOT NULL, request TEXT NOT NULL,
	roster TEXT NOT NULL, expires BIGINT NOT NULL, PRIMARY KEY(pool,room))`

// addReceipt stores the roster of a start in the transaction that removes the
// room.
func (s *sharedDirectory) addReceipt(ctx context.Context, tx *sql.Tx, c change) error {
	request, err := json.Marshal(c.op)
	if err != nil {
		return err
	}
	data, err := json.Marshal(c.result.Roster)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM trogon_lobby_starts WHERE pool=$1 AND expires<=$2`, s.pool, c.now.UnixMilli()); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO trogon_lobby_starts(pool,room,request,roster,expires) VALUES($1,$2,$3,$4,$5)`,
		s.pool, roomName(c.op.ID), string(request), string(data), c.now.Add(StartRetention).UnixMilli())
	return err
}

// RecoverStart reads the roster of a committed Start after a lost reply.
// Supply the original authenticated owner, server key, queue and room ID.
// This is a read. Use pool and room ID to deduplicate game launches.
func (c *Cluster) RecoverStart(ctx context.Context, q Queue, id uint64, owner, server netcode.PublicKey) (Roster, error) {
	s := c.shared
	if s == nil {
		return Roster{}, ErrNoSharedStore
	}
	op := operation{Op: "start", Queue: q, ID: id, Player: owner, Server: server}
	if !validQueue(q) {
		return Roster{}, ErrQueue
	}
	request, err := json.Marshal(op)
	if err != nil {
		return Roster{}, err
	}
	var data string
	err = whenUnlocked(ctx, func() error {
		return s.db.QueryRowContext(ctx, `SELECT roster FROM trogon_lobby_starts
			WHERE pool=$1 AND room=$2 AND request=$3 AND expires>$4`, s.pool, roomName(id), string(request), s.now().UnixMilli()).Scan(&data)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return Roster{}, ErrNoRoom
	}
	if err != nil {
		return Roster{}, err
	}
	var roster Roster
	if json.Unmarshal([]byte(data), &roster) != nil || roster.Match != q.Match {
		return Roster{}, errSnapshot
	}
	first := 0
	if server != (netcode.PublicKey{}) {
		if len(roster.Keys) == 0 || roster.Keys[0] != server {
			return Roster{}, errSnapshot
		}
		first = 1
	}
	if n := len(roster.Keys) - first; n < q.MinPlayers || n > q.MaxPlayers || roster.Keys[first] != owner {
		return Roster{}, errSnapshot
	}
	seen := make(map[netcode.PublicKey]bool, len(roster.Keys))
	for _, k := range roster.Keys {
		if k == (netcode.PublicKey{}) || seen[k] {
			return Roster{}, errSnapshot
		}
		seen[k] = true
	}
	return roster, nil
}

// ConfirmStart forgets the receipt after the game durably accepts the roster.
// Repeated confirmations are harmless. Other starts cannot be removed.
func (c *Cluster) ConfirmStart(ctx context.Context, q Queue, id uint64, owner, server netcode.PublicKey) error {
	s := c.shared
	if s == nil {
		return ErrNoSharedStore
	}
	if !validQueue(q) {
		return ErrQueue
	}
	request, err := json.Marshal(operation{Op: "start", Queue: q, ID: id, Player: owner, Server: server})
	if err != nil {
		return err
	}
	_, err = execute(ctx, s.db, `DELETE FROM trogon_lobby_starts WHERE pool=$1 AND room=$2 AND request=$3`, s.pool, roomName(id), string(request))
	return err
}
