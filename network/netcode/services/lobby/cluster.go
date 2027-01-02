package lobby

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/trogonengine/trogon/network/netcode"
)

// Cluster routes matchmaking requests to a queue owner (NewCluster)
// or a shared transactional directory (NewSQLCluster).
type Cluster struct {
	self      string
	names     []string
	peers     map[string]string
	local     *Directory
	http      http.Client
	authorize func(*http.Request) bool
	shared    *sharedDirectory
}

// NewCluster takes a name -> absolute handler URL map. Mount the returned
// handler only on a private service. authorize must verify the calling host,
// e.g. via mutual TLS. Player authentication belongs at the game gateway.
func NewCluster(self string, peers map[string]string, local *Directory, client *http.Client, authorize func(*http.Request) bool) (*Cluster, error) {
	if local == nil || authorize == nil || peers[self] == "" {
		return nil, errors.New("lobby: missing directory, self or peer authentication")
	}
	for name, addr := range peers {
		u, err := url.Parse(addr)
		if name == "" || err != nil || u.Host == "" || u.User != nil || u.Fragment != "" || (u.Scheme != "https" && u.Scheme != "http") {
			return nil, fmt.Errorf("lobby: invalid peer %q", name)
		}
	}
	var hc http.Client
	if client != nil {
		hc = *client
	}
	if hc.Timeout == 0 {
		hc.Timeout = 5 * time.Second
	}
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Cluster{self: self, names: slices.Sorted(maps.Keys(peers)), peers: maps.Clone(peers),
		local: local, http: hc, authorize: authorize}, nil
}

// Owner uses rendezvous hashing. A room ID is scoped to its owner, so
// retain the queue alongside the room ID for subsequent operations. SQL
// directories have no designated owner and return the empty string.
func (c *Cluster) Owner(q Queue) string {
	data, _ := json.Marshal(q)
	var best [32]byte
	owner := ""
	for _, name := range c.names {
		score := sha256.Sum256(append(data, name...))
		if owner == "" || bytes.Compare(score[:], best[:]) > 0 {
			best, owner = score, name
		}
	}
	return owner
}

type operation struct {
	Op             string
	Queue          Queue
	ID             uint64
	Player, Server netcode.PublicKey
	Ready          bool
}

// Replies hold member keys. One room fits in maxReply, while a list can hold
// every open room of a queue.
const (
	maxReply = 128 << 10
	maxList  = 16 << 20
)

type reply struct {
	Room   Room
	Rooms  []Room
	Roster Roster
	Error  string
}

var clusterErrors = []error{ErrCapacity, ErrQueue, ErrPlayer, ErrAlreadyJoined, ErrNoRoom, ErrFull, ErrNotMember, ErrNotOwner, ErrNotReady, ErrServerPlayer}

func (d *Directory) apply(op operation) (r reply, err error) {
	switch op.Op {
	case "find":
		r.Room, err = d.FindOrCreate(op.Player, op.Queue)
		return
	case "create":
		r.Room, err = d.Create(op.Player, op.Queue)
		return
	case "list":
		r.Rooms = d.List(op.Queue)
		return
	}
	room, err := d.Room(op.ID)
	if err != nil || room.Queue != op.Queue {
		return r, ErrNoRoom
	}
	switch op.Op {
	case "room":
		r.Room = room
	case "join":
		r.Room, err = d.Join(op.ID, op.Player, op.Queue.Match)
	case "ready":
		r.Room, err = d.SetReady(op.ID, op.Player, op.Ready)
	case "heartbeat":
		err = d.Heartbeat(op.ID, op.Player)
	case "leave":
		err = d.Leave(op.ID, op.Player)
	case "start":
		r.Roster, err = d.Start(op.ID, op.Player, op.Server)
	default:
		err = ErrQueue
	}
	return
}

func (c *Cluster) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || c.authorize == nil || !c.authorize(r) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	var op operation
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
	if err != nil || json.Unmarshal(body, &op) != nil || c.Owner(op.Queue) != c.self {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	result, err := c.local.apply(op)
	if err != nil {
		result.Error = err.Error()
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result)
}

func (c *Cluster) call(ctx context.Context, op operation) (reply, error) {
	var out reply
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if !validQueue(op.Queue) {
		return out, ErrQueue
	}
	if c.shared != nil {
		return c.shared.call(ctx, op)
	}
	owner := c.Owner(op.Queue)
	if owner == c.self {
		return c.local.apply(op)
	}
	payload, err := json.Marshal(op)
	if err != nil {
		return out, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.peers[owner], bytes.NewReader(payload))
	if err != nil {
		return out, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return out, fmt.Errorf("lobby: peer %q returned %s", owner, resp.Status)
	}
	limit := maxReply
	if op.Op == "list" {
		limit = maxList
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, int64(limit)+1))
	if err != nil {
		return out, err
	}
	if len(data) > limit {
		return out, fmt.Errorf("lobby: reply of peer %q exceeds %d bytes", owner, limit)
	}
	if err = json.Unmarshal(data, &out); err != nil {
		return reply{}, err
	}
	if out.Error != "" {
		for _, e := range clusterErrors {
			if out.Error == e.Error() {
				return reply{}, e
			}
		}
		return reply{}, errors.New(out.Error)
	}
	return out, nil
}

func (c *Cluster) FindOrCreate(ctx context.Context, p netcode.PublicKey, q Queue) (Room, error) {
	r, err := c.call(ctx, operation{Op: "find", Player: p, Queue: q})
	return r.Room, err
}

// Create opens a separate room even if the queue has open seats.
func (c *Cluster) Create(ctx context.Context, p netcode.PublicKey, q Queue) (Room, error) {
	r, err := c.call(ctx, operation{Op: "create", Player: p, Queue: q})
	return r.Room, err
}

// List returns open rooms for q in the same order as FindOrCreate. An
// unreachable owner or database is an error, never an empty list. Do not
// expose members' public keys to an anonymous browser.
func (c *Cluster) List(ctx context.Context, q Queue) ([]Room, error) {
	r, err := c.call(ctx, operation{Op: "list", Queue: q})
	return r.Rooms, err
}

// Join takes a seat in the selected room after checking the entire queue.
func (c *Cluster) Join(ctx context.Context, q Queue, id uint64, p netcode.PublicKey) (Room, error) {
	r, err := c.call(ctx, operation{Op: "join", Queue: q, ID: id, Player: p})
	return r.Room, err
}

func (c *Cluster) Room(ctx context.Context, q Queue, id uint64) (Room, error) {
	r, err := c.call(ctx, operation{Op: "room", Queue: q, ID: id})
	return r.Room, err
}

func (c *Cluster) SetReady(ctx context.Context, q Queue, id uint64, p netcode.PublicKey, ready bool) (Room, error) {
	r, err := c.call(ctx, operation{Op: "ready", Queue: q, ID: id, Player: p, Ready: ready})
	return r.Room, err
}

func (c *Cluster) Heartbeat(ctx context.Context, q Queue, id uint64, p netcode.PublicKey) error {
	_, err := c.call(ctx, operation{Op: "heartbeat", Queue: q, ID: id, Player: p})
	return err
}

func (c *Cluster) Leave(ctx context.Context, q Queue, id uint64, p netcode.PublicKey) error {
	_, err := c.call(ctx, operation{Op: "leave", Queue: q, ID: id, Player: p})
	return err
}

func (c *Cluster) Start(ctx context.Context, q Queue, id uint64, owner, server netcode.PublicKey) (Roster, error) {
	r, err := c.call(ctx, operation{Op: "start", Queue: q, ID: id, Player: owner, Server: server})
	return r.Roster, err
}
