package lobby_test

import (
	"math"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/netcode/online"
	"github.com/trogonengine/trogon/network/netcode/services/lobby"
)

var queue = lobby.Queue{
	Match:  online.Match{Build: 1, Rules: 2, Content: 3},
	Region: "south", MinPlayers: 2, MaxPlayers: 3,
}

func directory(t *testing.T, size int) *lobby.Directory {
	t.Helper()
	d, err := lobby.New(size)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func create(t *testing.T, d *lobby.Directory, key netcode.PublicKey) uint64 {
	t.Helper()
	r, err := d.Create(key, queue)
	if err != nil {
		t.Fatal(err)
	}
	return r.ID
}

func ready(t *testing.T, d *lobby.Directory, id uint64, keys ...netcode.PublicKey) {
	t.Helper()
	for _, k := range keys {
		if _, err := d.SetReady(id, k, true); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMatchmakingAndBrowser(t *testing.T) {
	d := directory(t, 3)
	a, b, c, e := netcode.PublicKey{1}, netcode.PublicKey{2}, netcode.PublicKey{3}, netcode.PublicKey{4}
	first, second := create(t, d, a), create(t, d, b)
	other := queue
	other.Region = "north"
	if _, err := d.Create(e, other); err != nil {
		t.Fatal(err)
	}
	rooms := d.List(queue)
	if len(rooms) != 2 || rooms[0].ID != first || rooms[1].ID != second {
		t.Fatalf("expected the oldest eligible room first, got %v", rooms)
	}
	// No operation may lend the caller a live member slice.
	rooms[0].Members[0].Ready = true
	rooms[1].Members[0].Key = a
	r, err := d.Room(first)
	if err != nil || r.Members[0].Ready {
		t.Fatal("browser changed readiness", r, err)
	}
	r.Members[0].Key = b
	r, err = d.Join(second, c, queue.Match)
	if err != nil || r.Members[0].Key != b {
		t.Fatal("second room", r, err)
	}
	r.Members[1].Key = a
	if rooms := d.List(queue); len(rooms) != 2 || rooms[0].ID != second || rooms[0].Members[1].Key != c {
		t.Fatalf("expected the fuller room first, got %v", rooms)
	}
	r, err = d.FindOrCreate(netcode.PublicKey{5}, queue)
	if err != nil || r.ID != second {
		t.Fatal("matching should fill the second room", r, err)
	}
	if rooms := d.List(queue); len(rooms) != 1 || rooms[0].ID != first || rooms[0].Members[0].Key != a {
		t.Fatal("a full room is not joinable", rooms)
	}
	if _, err = d.Join(second, netcode.PublicKey{6}, queue.Match); err != lobby.ErrFull {
		t.Fatalf("full room: %v", err)
	}
	r, err = d.FindOrCreate(netcode.PublicKey{6}, queue)
	if err != nil || r.ID != first {
		t.Fatal("failed join kept a reservation", r, err)
	}
	if err := d.Leave(second, c); err != nil {
		t.Fatal(err)
	}
	r, err = d.FindOrCreate(c, queue)
	if err != nil || r.ID != first {
		t.Fatal("tie should select the first room", r, err)
	}
}

func TestDedicatedStart(t *testing.T) {
	d := directory(t, 1)
	a, b, host := netcode.GenerateKey().Public(), netcode.GenerateKey().Public(), netcode.GenerateKey().Public()
	id := create(t, d, a)
	ready(t, d, id, a)
	if _, err := d.Start(id, a, host); err != lobby.ErrNotReady {
		t.Fatalf("below minimum: %v", err)
	}
	r, err := d.Join(id, b, queue.Match)
	if err != nil || r.Members[0].Ready {
		t.Fatal("join must reset votes", r, err)
	}
	ready(t, d, id, a, b)
	if _, err := d.SetReady(id, b, false); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Start(id, a, host); err != lobby.ErrNotReady {
		t.Fatalf("not ready: %v", err)
	}
	ready(t, d, id, b)
	if _, err := d.Start(id, b, host); err != lobby.ErrNotOwner {
		t.Fatalf("guest started game: %v", err)
	}
	if _, err := d.Start(id, a, b); err != lobby.ErrServerPlayer {
		t.Fatalf("duplicate server slot: %v", err)
	}
	got, err := d.Start(id, a, host)
	if err != nil || got.Match != queue.Match || !slices.Equal(got.Keys, []netcode.PublicKey{host, a, b}) {
		t.Fatal("unexpected dedicated roster", got, err)
	}
	if _, err := d.Start(id, a, host); err != lobby.ErrNoRoom {
		t.Fatalf("room started twice: %v", err)
	}
	if _, err := d.Join(id, b, queue.Match); err != lobby.ErrNoRoom {
		t.Fatalf("join from stale browser: %v", err)
	}
	next := create(t, d, b)
	if next == id {
		t.Fatal("reused old ID")
	}
	if _, err := d.Join(next, a, queue.Match); err != nil {
		t.Fatal("start kept a reservation", err)
	}
	if err := d.Leave(id, a); err != lobby.ErrNoRoom {
		t.Fatalf("stale leave: %v", err)
	}
	ready(t, d, next, a, b)
	got, err = d.Start(next, b, netcode.PublicKey{})
	if err != nil || !slices.Equal(got.Keys, []netcode.PublicKey{b, a}) {
		t.Fatal("unexpected player-hosted roster", got, err)
	}
}

func TestLeaveAndExpiry(t *testing.T) {
	d := directory(t, 2)
	a, b, c := netcode.PublicKey{1}, netcode.PublicKey{2}, netcode.PublicKey{3}
	id := create(t, d, a)
	for _, k := range []netcode.PublicKey{b, c} {
		if _, err := d.Join(id, k, queue.Match); err != nil {
			t.Fatal(err)
		}
	}
	ready(t, d, id, a, b, c)
	if err := d.Leave(id, a); err != nil {
		t.Fatal(err)
	}
	r, err := d.Room(id)
	if err != nil || !slices.Equal(r.Members, []lobby.Member{{Key: b}, {Key: c}}) {
		t.Fatal("expected new owner and cleared votes", r, err)
	}
	other := create(t, d, a)
	if d.Advance(-time.Second) != 0 || d.Advance(lobby.Lease-time.Nanosecond) != 0 {
		t.Fatal("released too early")
	}
	if err := d.Heartbeat(other, c); err != lobby.ErrNotMember {
		t.Fatal("wrong-room heartbeat", err)
	}
	if err := d.Heartbeat(id, c); err != nil {
		t.Fatal(err)
	}
	ready(t, d, other, a)
	if d.Advance(time.Nanosecond) != 1 {
		t.Fatal("incorrect number of expirations")
	}
	if err := d.Heartbeat(id, b); err != lobby.ErrNotMember {
		t.Fatal("revived expired member", err)
	}
	r, err = d.Join(id, b, queue.Match)
	if err != nil || !slices.Equal(r.Members, []lobby.Member{{Key: c}, {Key: b}}) {
		t.Fatal("incorrect order on rejoin", r, err)
	}
	if d.Advance(lobby.Lease) != 3 || len(d.List(queue)) != 0 {
		t.Fatal("empty rooms retained after expiry")
	}
	id = create(t, d, c)
	if err := d.Leave(id, c); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Room(id); err != lobby.ErrNoRoom {
		t.Fatal("empty room retained", err)
	}
}

func TestInvalidRequests(t *testing.T) {
	if _, err := lobby.New(0); err != lobby.ErrCapacity {
		t.Fatal(err)
	}
	d := directory(t, 1)
	a, b := netcode.PublicKey{1}, netcode.PublicKey{2}
	for _, q := range []lobby.Queue{
		{}, {MinPlayers: 2, MaxPlayers: 1}, {MinPlayers: 1, MaxPlayers: 256},
		{MinPlayers: 1, MaxPlayers: math.MaxInt}, {MinPlayers: 1, MaxPlayers: 2, Region: strings.Repeat("a", 65)},
		{MinPlayers: 1, MaxPlayers: 2, Region: "\xff"},
	} {
		if _, err := d.FindOrCreate(a, q); err != lobby.ErrQueue {
			t.Fatalf("queue %v: %v", q, err)
		}
	}
	if _, err := d.Create(netcode.PublicKey{}, queue); err != lobby.ErrPlayer {
		t.Fatal("zero player", err)
	}
	id := create(t, d, a)
	if _, err := d.FindOrCreate(a, queue); err != lobby.ErrAlreadyJoined {
		t.Fatal("duplicate membership", err)
	}
	if _, err := d.Join(id, a, queue.Match); err != lobby.ErrAlreadyJoined {
		t.Fatal("duplicate join", err)
	}
	if _, err := d.SetReady(id, b, true); err != lobby.ErrNotMember {
		t.Fatal("outsider voted", err)
	}
	if err := d.Leave(id, b); err != lobby.ErrNotMember {
		t.Fatal("outsider left", err)
	}
	for _, change := range []func(*lobby.Queue){
		func(q *lobby.Queue) { q.Match.Build++ },
		func(q *lobby.Queue) { q.Match.Rules++ },
		func(q *lobby.Queue) { q.Match.Content++ },
		func(q *lobby.Queue) { q.Region += "-east" },
		func(q *lobby.Queue) { q.MaxPlayers++ },
		func(q *lobby.Queue) { q.MinPlayers-- },
	} {
		q := queue
		change(&q)
		if len(d.List(q)) != 0 {
			t.Fatal("incompatible room listed")
		}
		if _, err := d.FindOrCreate(b, q); err != lobby.ErrCapacity {
			t.Fatal("directory capacity bypassed", err)
		}
		if q.Match != queue.Match {
			if _, err := d.Join(id, b, q.Match); err != online.ErrMatchMismatch {
				t.Fatal("incompatible game admitted", err)
			}
		}
	}
	if _, err := d.Join(id, b, queue.Match); err != nil {
		t.Fatal("failed requests changed membership", err)
	}
}

func TestConcurrentMatchingAndStart(t *testing.T) {
	d := directory(t, 1)
	owner := netcode.PublicKey{1}
	q := queue
	q.MaxPlayers = 2
	r, err := d.FindOrCreate(owner, q)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range 32 {
		wg.Go(func() {
			_ = d.List(q)
			if _, err := d.FindOrCreate(netcode.PublicKey{byte(i + 2)}, q); err != nil && err != lobby.ErrCapacity {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	room, err := d.Room(r.ID)
	if err != nil || len(room.Members) != 2 {
		t.Fatal(room, err)
	}
	ready(t, d, room.ID, owner, room.Members[1].Key)
	results := make(chan error, 32)
	for range cap(results) {
		wg.Go(func() {
			_, err := d.Start(room.ID, owner, netcode.PublicKey{})
			results <- err
		})
	}
	wg.Wait()
	close(results)
	wins := 0
	for err := range results {
		switch err {
		case nil:
			wins++
		case lobby.ErrNoRoom:
		default:
			t.Error(err)
		}
	}
	if wins != 1 || d.Advance(lobby.Lease) != 0 {
		t.Fatalf("%d games started or seats leaked", wins)
	}
}
