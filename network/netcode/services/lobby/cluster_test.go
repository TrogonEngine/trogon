package lobby

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/trogonengine/trogon/network/netcode"
)

func TestCluster(t *testing.T) {
	a, b := http.NewServeMux(), http.NewServeMux()
	left, right := httptest.NewServer(a), httptest.NewServer(b)
	defer left.Close()
	defer right.Close()
	peers := map[string]string{"left": left.URL, "right": right.URL}
	launch := func(name string, mux *http.ServeMux) *Cluster {
		d, _ := New(32)
		c, err := NewCluster(name, peers, d, nil, func(r *http.Request) bool { return r.RemoteAddr != "" })
		if err != nil {
			t.Fatal(err)
		}
		mux.Handle("/", c)
		return c
	}
	nodes := []*Cluster{launch("left", a), launch("right", b)}
	var queues [2]Queue
	for i := 1; i < 128; i++ {
		q := Queue{MinPlayers: 2, MaxPlayers: 8}
		q.Match.Build = uint64(i)
		if nodes[0].Owner(q) == "left" {
			queues[0] = q
		} else {
			queues[1] = q
		}
	}
	ctx := t.Context()
	for i, q := range queues {
		var wg sync.WaitGroup
		for j := range 8 {
			wg.Go(func() {
				r, err := nodes[j%2].FindOrCreate(ctx, netcode.PublicKey{byte(j + 1)}, q)
				if err != nil || r.ID != 1 {
					t.Errorf("placement %v %v", r, err)
				}
			})
		}
		wg.Wait()
		remote := nodes[1-i]
		r, err := remote.Room(ctx, q, 1)
		if err != nil || len(r.Members) != 8 {
			t.Fatal(err, r)
		}
		if _, err = remote.FindOrCreate(ctx, r.Members[0].Key, q); !errors.Is(err, ErrAlreadyJoined) {
			t.Fatal(err)
		}
		for j, m := range r.Members {
			if _, err = nodes[j%2].SetReady(ctx, q, r.ID, m.Key, true); err != nil {
				t.Fatal(err)
			}
		}
		roster, err := remote.Start(ctx, q, r.ID, r.Members[0].Key, netcode.PublicKey{55})
		if err != nil || len(roster.Keys) != 9 || roster.Match != q.Match {
			t.Fatal(roster, err)
		}
		if _, err = remote.Room(ctx, q, r.ID); !errors.Is(err, ErrNoRoom) {
			t.Fatal(err)
		}
	}
	remote := nodes[1]
	q := queues[0]
	invite, err := remote.Create(ctx, netcode.PublicKey{1}, q)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = remote.Join(ctx, q, invite.ID, netcode.PublicKey{2}); err != nil {
		t.Fatal(err)
	}
	if err = remote.Heartbeat(ctx, q, invite.ID, netcode.PublicKey{2}); err != nil {
		t.Fatal(err)
	}
	if err = remote.Leave(ctx, q, invite.ID, netcode.PublicKey{1}); err != nil {
		t.Fatal(err)
	}
	left.Close()
	if _, err := nodes[1].FindOrCreate(ctx, netcode.PublicKey{1}, queues[0]); err == nil || len(nodes[1].local.List(queues[0])) > 0 {
		t.Fatal("duplicated unavailable queue")
	}
}
