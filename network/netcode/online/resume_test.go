package online_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
	"time"

	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/netcode/online"
	"github.com/trogonengine/trogon/network/netcode/rollback"
)

func restartTable(t *testing.T, restored *uint64, hashes *[2]rollback.Hash) *table {
	b := newTable(t, 2, netcode.Link{})
	b.configure = func(p *player, c *online.Config) {
		c.HistoryTicks = netcode.CommandWindow
		c.SnapshotInterval = 32
		c.SaveSnapshot = func() ([]byte, error) {
			return binary.BigEndian.AppendUint64(nil, p.toy.sum), nil
		}
		c.LoadSnapshot = func(data []byte) error {
			if len(data) != 8 {
				return errors.New("wrong state size")
			}
			p.toy.sum = binary.BigEndian.Uint64(data)
			if c.Local == 1 {
				*restored = p.s.Tick()
			}
			return nil
		}
		c.OnHash = func(h rollback.Hash) {
			if h.Tick == 480 {
				hashes[c.Local] = h
			}
		}
	}
	return b
}

func TestResumeConfirmedHost(t *testing.T) {
	var restored uint64
	var hashes [2]rollback.Hash
	first := restartTable(t, &restored, &hashes)
	h := first.start(0)
	if _, ok := h.g.HostSnapshotAfter(0); ok {
		t.Fatal("new host has a snapshot")
	}
	first.start(1)
	first.must(4 * time.Second)
	saved, ok := h.g.HostSnapshotAfter(0)
	if !ok || saved.Boundary.Tick > h.s.Confirmed() || h.s.Confirmed()-saved.Boundary.Tick >= 32 || saved.Boundary.Tick%32 != 0 {
		t.Fatalf("bad checkpoint %+v at confirmed tick %d", saved.Boundary, h.s.Confirmed())
	}
	if _, ok := h.g.HostSnapshotAfter(saved.Boundary.Tick); ok {
		t.Fatal("same snapshot returned twice")
	}
	want := binary.BigEndian.Uint64(saved.State)
	if want == 0 {
		t.Fatal("empty simulation")
	}
	// Reuse every history slot. A save must own both state and inputs.
	before := bytes.Clone(saved.Inputs)
	first.must(4 * time.Second)
	if !bytes.Equal(saved.Inputs, before) || binary.BigEndian.Uint64(saved.State) != want {
		t.Fatal("save aliases live history")
	}
	hashes = [2]rollback.Hash{}
	second := restartTable(t, &restored, &hashes)
	second.keys, second.public = first.keys, first.public
	host := second.start(0)
	if err := host.g.ResumeHost(saved); err != nil {
		t.Fatal(err)
	}
	if host.s.Tick() != saved.Boundary.Tick || host.toy.sum != want || host.s.Confirmed() != host.s.Tick() {
		t.Fatal("restored wrong host state")
	}
	if err := host.g.ResumeHost(saved); err == nil {
		t.Fatal("resumed twice")
	}
	clear(saved.State)
	clear(saved.Inputs)
	guest := second.start(1)
	second.must(6 * time.Second)
	if restored != saved.Boundary.Tick || !guest.g.Connected(0) || hashes[0].Tick != 480 || hashes[0] != hashes[1] {
		t.Fatalf("guest restored at %d, wanted %d, hashes %v", restored, saved.Boundary.Tick, hashes)
	}
}

func TestResumeRejectsBadHostState(t *testing.T) {
	var restored uint64
	var hashes [2]rollback.Hash
	b := restartTable(t, &restored, &hashes)
	h := b.start(0)
	b.must(time.Second)
	okState, ok := h.g.HostSnapshotAfter(0)
	if !ok {
		t.Fatal("missing save")
	}
	fresh := restartTable(t, &restored, &hashes)
	p := fresh.start(0)
	for _, change := range []func(*online.HostSnapshot){
		func(s *online.HostSnapshot) { s.Boundary.Tick++ },
		func(s *online.HostSnapshot) { s.Boundary.Hash++ },
		func(s *online.HostSnapshot) { s.State = nil },
		func(s *online.HostSnapshot) { s.Inputs = nil },
		func(s *online.HostSnapshot) { s.Inputs = append(s.Inputs, 0) },
		func(s *online.HostSnapshot) { s.State = make([]byte, online.MaxSnapshotBytes+1) },
	} {
		bad := okState
		change(&bad)
		if err := p.g.ResumeHost(bad); err == nil || p.s.Tick() != 0 || p.toy.sum != 0 {
			t.Fatalf("bad save changed live state, tick=%d sum=%d err=%v", p.s.Tick(), p.toy.sum, err)
		}
	}
	if err := p.g.ResumeHost(okState); err != nil {
		t.Fatal(err)
	}
}
