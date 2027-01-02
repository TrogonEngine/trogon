package online_test

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"testing"
	"time"

	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/netcode/online"
	"github.com/trogonengine/trogon/network/netcode/rollback"
)

// migrating is a table whose players may choose a new host. It records the
// confirmed hashes of every player.
func migrating(t *testing.T, players int, link netcode.Link) (*table, []map[uint64]uint64) {
	b := newTable(t, players, link)
	b.open = true
	hashes := make([]map[uint64]uint64, players)
	b.configure = func(p *player, cfg *online.Config) {
		i := cfg.Local
		hashes[i] = map[uint64]uint64{}
		cfg.OnHash = func(h rollback.Hash) { hashes[i][h.Tick] = h.Hash }
		cfg.Migrate = &online.Migration{Address: func(p int) (netip.AddrPort, bool) {
			return b.addrs[p], b.addrs[p].IsValid()
		}}
	}
	return b, hashes
}

// same checks that the players agree on every tick they all confirmed, and on
// at least one after from.
func same(t *testing.T, hashes []map[uint64]uint64, from uint64, players ...int) {
	t.Helper()
	common := 0
	for tick, h := range hashes[players[0]] {
		all := true
		for _, p := range players[1:] {
			other, ok := hashes[p][tick]
			if ok && other != h {
				t.Fatalf("players %d and %d differ after tick %d", players[0], p, tick)
			}
			all = all && ok
		}
		if all && tick > from {
			common++
		}
	}
	if common == 0 {
		t.Fatalf("players %v confirmed no tick together after %d", players, from)
	}
}

// settle lets the players do nothing until they have all confirmed the same
// tick, and compares their states.
func (b *table) settle(players ...int) {
	b.t.Helper()
	end := uint64(0)
	for _, i := range players {
		end = max(end, b.players[i].s.Tick()+200)
	}
	for range 10000 {
		b.now += time.Second / 60
		done := 0
		for _, i := range players {
			p := b.players[i]
			if p.s.Confirmed() >= end {
				done++
			}
			if err := p.tick(b.now, nil); err != nil {
				b.t.Fatal(i, err)
			}
		}
		if done == len(players) {
			break
		}
	}
	for _, i := range players[1:] {
		if a, c := b.players[players[0]].toy.sum, b.players[i].toy.sum; a != c {
			b.t.Fatalf("players %d and %d end with %x and %x", players[0], i, a, c)
		}
	}
}

// plays checks that the players have a host in common and go on.
func (b *table) plays(host int, guests ...int) {
	b.t.Helper()
	h := b.players[host]
	if !h.s.Leads() || h.g.Host() != host {
		b.t.Fatalf("player %d does not lead", host)
	}
	tick := h.s.Tick()
	b.must(3 * time.Second)
	if h.s.Tick() < tick+170 {
		b.t.Fatalf("the host stands at tick %d", h.s.Tick())
	}
	for _, i := range guests {
		g := b.players[i]
		if g.s.Leads() || g.g.Host() != host || !g.g.Connected(host) || !h.g.Connected(i) || g.g.Behind() != 0 {
			b.t.Fatalf("player %d: host %d, connected %v, behind %d", i, g.g.Host(), g.g.Connected(host), g.g.Behind())
		}
	}
}

// The host's machine goes off in the middle of a match. The three guests
// choose player 1 and play on, at 100 ms and 5% loss.
func TestHostLeaves(t *testing.T) {
	b, hashes := migrating(t, 4, bad)
	for i := range 4 {
		b.start(i)
	}
	b.must(10 * time.Second)
	b.plays(0, 1, 2, 3)
	at := b.players[0].s.Confirmed()
	b.players[0] = nil
	b.must(8 * time.Second)
	b.plays(1, 2, 3)
	if b.players[1].s.Stats().Decided == 0 {
		t.Error("the new host decided nothing for the old one")
	}
	same(t, hashes, at+60, 1, 2, 3)
	b.settle(1, 2, 3)
}

// The host closes its game: the others hear of it at once.
func TestHostQuits(t *testing.T) {
	b, hashes := migrating(t, 3, bad)
	for i := range 3 {
		b.start(i)
	}
	b.must(5 * time.Second)
	b.players[0].end.Close()
	b.players[0] = nil
	b.must(100 * time.Millisecond)
	if b.players[1].g.Connected(0) || b.players[2].g.Connected(0) {
		t.Error("the guests did not hear that the host left")
	}
	b.must(5 * time.Second)
	b.must(time.Second)
	b.plays(1, 2)
	same(t, hashes, 0, 1, 2)
}

// The host goes, then the next one. Three of five remain, a quorum. The first
// new host comes back with a new world and joins the second late.
func TestTwoHostsLeave(t *testing.T) {
	b, hashes := migrating(t, 5, bad)
	for i := range 5 {
		b.start(i)
	}
	b.must(8 * time.Second)
	b.players[0] = nil
	b.must(8 * time.Second)
	b.plays(1, 2, 3, 4)
	b.players[1] = nil
	b.must(8 * time.Second)
	b.plays(2, 3, 4)
	b.start(1)
	b.must(15 * time.Second)
	b.plays(2, 1, 3, 4)
	same(t, hashes, 0, 1, 2, 3, 4)
	b.settle(1, 2, 3, 4)
}

// Too few remain: they wait, and nobody leads.
func TestNoQuorum(t *testing.T) {
	b, _ := migrating(t, 4, bad)
	for i := range 4 {
		b.start(i)
	}
	b.must(5 * time.Second)
	b.players[0], b.players[1] = nil, nil
	b.must(15 * time.Second)
	for _, i := range []int{2, 3} {
		if b.players[i].s.Leads() || b.players[i].g.Connected(0) {
			t.Errorf("player %d leads, or plays", i)
		}
	}
}

// The network splits the host and one guest from the other three. The three
// go on; the host stops for lack of a quorum. When the network is whole
// again, the guest that stayed with the old host has seen ticks the others
// never decided, and is told. With a new world it joins again.
func TestPartition(t *testing.T) {
	b, hashes := migrating(t, 5, bad)
	b.tolerant = true
	for i := range 5 {
		b.start(i)
	}
	b.must(8 * time.Second)
	side := func(p int) bool { return p < 2 }
	b.cut = func(from, to int) bool { return side(from) != side(to) }
	b.must(15 * time.Second)
	if !errors.Is(b.failed[0], online.ErrNoQuorum) {
		t.Fatalf("the old host: %v", b.failed[0])
	}
	b.plays(2, 3, 4)
	if one := b.players[1]; one == nil || one.s.Leads() {
		t.Fatalf("player 1 left the game, or leads: %v", b.failed[1])
	}
	b.cut = nil
	b.must(20 * time.Second)
	if !errors.Is(b.failed[1], online.ErrForked) {
		t.Fatalf("player 1 after the partition: %v", b.failed[1])
	}
	b.plays(2, 3, 4)
	same(t, hashes, 0, 2, 3, 4)
	b.start(1)
	b.must(15 * time.Second)
	b.plays(2, 1, 3, 4)
	b.settle(1, 2, 3, 4)
}

// A guest that knows more ticks than the candidate hands them over, so no
// tick a guest has confirmed is decided again.
func TestHandOver(t *testing.T) {
	b, hashes := migrating(t, 3, bad)
	for i := range 3 {
		b.start(i)
	}
	b.must(5 * time.Second)
	// Player 1 hears nothing from the host for a moment, player 2 does.
	b.cut = func(from, to int) bool { return from+to == 1 }
	b.must(400 * time.Millisecond)
	ahead := b.players[2].s.Known() - b.players[1].s.Known()
	b.players[0] = nil
	b.cut = nil
	b.must(8 * time.Second)
	if ahead < 10 {
		t.Fatalf("player 2 knew only %d ticks more", ahead)
	}
	b.plays(1, 2)
	same(t, hashes, 0, 1, 2)
	b.settle(1, 2)
}

// A new host can welcome a latecomer at once after a match longer than its
// history: it kept the last snapshot as a guest, also if it joined with one.
func TestNewHostHasSnapshot(t *testing.T) {
	for _, late := range []bool{false, true} {
		t.Run(fmt.Sprint("late ", late), func(t *testing.T) {
			b, hashes := migrating(t, 4, bad)
			migrate := b.configure
			b.configure = func(p *player, cfg *online.Config) {
				migrate(p, cfg)
				cfg.Migrate.Quorum = 2
				cfg.HistoryTicks = 1024
				cfg.SaveSnapshot = func() ([]byte, error) { return binary.BigEndian.AppendUint64(nil, p.toy.sum), nil }
				cfg.LoadSnapshot = func(data []byte) error { p.toy.sum = binary.BigEndian.Uint64(data); return nil }
			}
			b.start(0)
			b.start(2)
			if !late {
				b.start(1)
			}
			b.must(20 * time.Second)
			if late {
				b.start(1)
				b.must(3 * time.Second)
			}
			b.players[0].end.Close()
			b.players[0] = nil
			for range 600 {
				if b.must(time.Second / 60); b.players[1].s.Leads() {
					break
				}
			}
			b.start(3)
			b.must(5 * time.Second)
			b.plays(1, 2, 3)
			same(t, hashes, 0, 1, 2, 3)
			b.settle(1, 2, 3)
		})
	}
}

// snapshots gives the players of a table snapshots of size bytes and a history
// of so many ticks.
func (b *table) snapshots(size, history int, every uint64) {
	configure := b.configure
	b.configure = func(p *player, cfg *online.Config) {
		configure(p, cfg)
		cfg.HistoryTicks, cfg.SnapshotInterval = history, every
		cfg.SaveSnapshot = func() ([]byte, error) {
			return binary.BigEndian.AppendUint64(make([]byte, size-8, size), p.toy.sum), nil
		}
		cfg.LoadSnapshot = func(data []byte) error {
			p.toy.sum = binary.BigEndian.Uint64(data[len(data)-8:])
			return nil
		}
	}
}

// A snapshot takes far longer than a guest waits for an answer. As long as
// some of it arrives, the guest does not look for another host.
func TestSlowSnapshot(t *testing.T) {
	b, hashes := migrating(t, 3, netcode.Link{Delay: 40 * time.Millisecond, Bandwidth: 128 << 10})
	b.snapshots(1<<20, 1024, 0)
	b.start(0)
	b.start(1)
	b.must(20 * time.Second)
	b.start(2)
	b.must(20 * time.Second)
	b.plays(0, 1, 2)
	same(t, hashes, 0, 0, 1, 2)
}

// The host leaves when player 1 is just back from longer than the others keep
// ticks. As the candidate it takes a snapshot from one of them, or drops out
// if they have none. Either way the others go on.
func TestCandidateLongAway(t *testing.T) {
	for _, snapshots := range []bool{true, false} {
		t.Run(fmt.Sprint("snapshots ", snapshots), func(t *testing.T) {
			b, hashes := migrating(t, 4, netcode.Link{Delay: 20 * time.Millisecond})
			b.snapshots(100<<10, netcode.CommandWindow, 0)
			configure := b.configure
			b.configure = func(p *player, cfg *online.Config) {
				configure(p, cfg)
				cfg.Migrate.Quorum = 2
				if !snapshots {
					cfg.SaveSnapshot, cfg.LoadSnapshot = nil, nil
				}
			}
			b.tolerant = true
			for i := range 4 {
				b.start(i)
			}
			b.must(5 * time.Second)
			one := b.players[1]
			b.players[1] = nil
			b.must(10 * time.Second)
			at := b.players[0].s.Known()
			b.players[0].end.Close()
			b.players[0], b.players[1] = nil, one
			b.must(15 * time.Second)
			if snapshots {
				b.plays(1, 2, 3)
				same(t, hashes, at, 1, 2, 3)
				b.settle(1, 2, 3)
				return
			}
			if !errors.Is(b.failed[1], online.ErrHistoryExpired) {
				t.Errorf("player 1: %v", b.failed[1])
			}
			b.plays(2, 3)
			same(t, hashes, at, 2, 3)
		})
	}
}

// Player 2 has just joined with a snapshot, whose hash is of a tick that
// player 1 has none of, when the host leaves. Player 1 does not wait for one.
func TestHostLeavesAfterSnapshot(t *testing.T) {
	for late := range 30 {
		b, _ := migrating(t, 3, netcode.Link{Delay: 20 * time.Millisecond})
		b.snapshots(8, netcode.CommandWindow, 100)
		b.start(0)
		b.start(1)
		b.must(10*time.Second + time.Duration(late)*50*time.Millisecond)
		two := b.start(2)
		for !two.g.Connected(0) || two.g.Behind() > 0 {
			b.must(b.frame)
		}
		b.must(100 * time.Millisecond)
		b.players[0].end.Close()
		b.players[0] = nil
		b.must(5 * time.Second)
		b.plays(1, 2)
	}
}

// The first host crashes and comes back with a new world, as a guest. It joins
// the match that player 1 leads, and so does a player who comes later. As a
// guest it finds the host again after an outage in which it was a candidate,
// and goes on when that one leaves too.
func TestFirstHostReturns(t *testing.T) {
	b, hashes := migrating(t, 5, bad)
	for i := range 4 {
		b.start(i)
	}
	b.must(5 * time.Second)
	b.players[0] = nil
	b.must(8 * time.Second)
	b.guest = true
	b.start(0)
	b.must(3 * time.Second)
	b.start(4)
	b.must(10 * time.Second)
	b.plays(1, 0, 2, 3, 4)
	b.cut = func(from, to int) bool { return from == 0 || to == 0 }
	b.must(12 * time.Second)
	b.cut = nil
	b.must(10 * time.Second)
	b.plays(1, 0, 2, 3, 4)
	at := b.players[1].s.Known()
	b.players[1].end.Close()
	b.players[1] = nil
	b.must(8 * time.Second)
	b.plays(2, 0, 3, 4)
	same(t, hashes, at, 0, 2, 3, 4)
	b.settle(0, 2, 3, 4)
}

// The migrations above on 20 more networks.
func TestMigrationSeeds(t *testing.T) {
	if testing.Short() {
		t.Skip("plays 120 matches")
	}
	defer func() { tableSeed = 7 }()
	for seed := range uint64(20) {
		tableSeed = 100 + seed
		for name, f := range map[string]func(*testing.T){"leaves": TestHostLeaves, "quits": TestHostQuits,
			"two": TestTwoHostsLeave, "partition": TestPartition, "handover": TestHandOver, "noquorum": TestNoQuorum} {
			t.Run(fmt.Sprint(name, seed), f)
		}
	}
}

// The network splits, and the new host leaves as soon as it is whole again.
// The next candidate knows less than the others of its side, and a guest that
// stayed with the old host comes to it with many more ticks. Those are of
// another way: the candidate refuses that guest before it takes any.
func TestHandOverAfterPartition(t *testing.T) {
	b, hashes := migrating(t, 7, netcode.Link{Delay: 20 * time.Millisecond})
	b.tolerant = true
	for i := range 7 {
		b.start(i)
	}
	b.must(8 * time.Second)
	side := func(p int) bool { return p == 0 || p == 6 }
	b.cut = func(from, to int) bool { return side(from) != side(to) }
	b.must(5 * time.Second)
	b.cut = func(from, to int) bool { return side(from) != side(to) || from+to == 3 }
	b.must(300 * time.Millisecond)
	two, three, six := b.players[2].s.Known(), b.players[3].s.Known(), b.players[6].s.Known()
	if two >= three || three >= six {
		t.Fatalf("players 2, 3 and 6 know %d, %d and %d", two, three, six)
	}
	b.players[1].end.Close()
	b.players[0], b.players[1], b.cut = nil, nil, nil
	b.must(40 * time.Second)
	for i := 2; i < 6; i++ {
		if b.failed[i] != nil {
			t.Fatalf("player %d: %v", i, b.failed[i])
		}
	}
	if !errors.Is(b.failed[6], online.ErrForked) {
		t.Errorf("player 6: %v", b.failed[6])
	}
	b.plays(2, 3, 4, 5)
	same(t, hashes, three, 2, 3, 4, 5)
	b.settle(2, 3, 4, 5)
}

// Player 3 holds the others as a candidate for a moment, until it reaches
// player 2, who hears later that the host left. It sends them there: they
// need not look for a host from the start.
func TestCandidateSendsOn(t *testing.T) {
	b, _ := migrating(t, 7, netcode.Link{Delay: 20 * time.Millisecond})
	b.tolerant = true
	for i := range 7 {
		b.start(i)
	}
	b.must(8 * time.Second)
	side := func(p int) bool { return p == 0 || p == 6 }
	b.cut = func(from, to int) bool { return side(from) != side(to) }
	b.must(5 * time.Second)
	b.cut = func(from, to int) bool { return side(from) != side(to) || from+to == 3 }
	b.must(300 * time.Millisecond)
	b.players[1].end.Close()
	b.players[0], b.players[1], b.players[6], b.cut = nil, nil, nil, nil
	b.must(10 * time.Second)
	b.plays(2, 3, 4, 5)
}

// A guest that claims to know a later host does not end the match of this one:
// neither a stranger to the match nor one that has played in it.
func TestHostileEpoch(t *testing.T) {
	for _, migrate := range []bool{false, true} {
		for _, played := range []bool{false, true} {
			t.Run(fmt.Sprintf("migrate %v, played %v", migrate, played), func(t *testing.T) {
				b := newTable(t, 3, netcode.Link{})
				if migrate {
					b, _ = migrating(t, 3, netcode.Link{})
				}
				host := b.start(0)
				b.start(1)
				b.must(time.Second)
				end, err := netcode.NewEndpoint(b.net.Port(address(9)), netcode.Config{Key: b.keys[2], Protocol: "toy"})
				if err != nil {
					t.Fatal(err)
				}
				// say sends a hello, and returns the first bytes of the answer.
				say := func(h []byte) []byte {
					p, err := end.Dial(b.now, address(1), b.public[0])
					if err != nil {
						t.Fatal(err)
					}
					var answer []byte
					for range 60 {
						end.Poll(b.now)
						for e, ok := end.NextEvent(); ok; e, ok = end.NextEvent() {
							if e.Kind == netcode.EventConnected {
								p.SendBulk(h)
							}
						}
						var in [256]byte
						answer = append(answer, in[:p.RecvBulk(in[:])]...)
						end.Flush(b.now)
						b.must(time.Second / 60)
					}
					p.Close()
					return answer
				}
				h := make([]byte, 16+8+24+8+1+16)
				binary.BigEndian.PutUint64(h[16:], 2) // the delay
				if played {
					copy(h, say(h)[:16])
				}
				h[16+8+24+7] = 9
				say(h)
				if migrate && played && host.g.Connected(2) {
					t.Error("the host welcomed a guest of a later host")
				}
				end.Close()
				b.start(2)
				b.must(4 * time.Second)
				b.plays(0, 1, 2)
			})
		}
	}
}
