package netcode

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/fnv"
	"math/rand/v2"
	"net/netip"
	"slices"
	"testing"
	"time"
)

// lockstep exchanges ticks commands each way, checks that they arrive
// complete and in order, and returns a digest of what arrived when, with the
// longest time any command took.
func lockstep(t *testing.T, seed uint64, link Link, ticks uint64) (digest uint64, slowest time.Duration, p *pair) {
	t.Helper()
	p = newPair(t, seed, link, nil).connect()
	const first = 1000
	h := fnv.New64a()
	sentAt := make([][2]time.Duration, ticks)
	var next, got [2]uint64
	peers := [2]*Peer{p.a, p.b}
	for frames := uint64(0); got[0] < ticks || got[1] < ticks; frames++ {
		if frames > 3*ticks+1000 {
			t.Fatalf("stuck: sent %v, received %v of %d", next, got, ticks)
		}
		p.step(func() {
			for i, peer := range peers {
				for {
					tick, data, ok := peer.RecvCommand()
					if !ok {
						break
					}
					if tick != first+got[i] {
						t.Fatalf("side %d received tick %d, want %d", i, tick, first+got[i])
					}
					if want := command(byte(1-i), tick); !bytes.Equal(data, want) {
						t.Fatalf("side %d tick %d = %x, want %x", i, tick, data, want)
					}
					slowest = max(slowest, p.now-sentAt[got[i]][1-i])
					got[i]++
					var rec [17]byte
					rec[0] = byte(i)
					binary.BigEndian.PutUint64(rec[1:], tick)
					binary.BigEndian.PutUint64(rec[9:], uint64(p.now))
					h.Write(rec[:])
					h.Write(data)
				}
				if next[i] == ticks {
					continue
				}
				switch err := peer.SendCommand(first+next[i], command(byte(i), first+next[i])); {
				case err == nil:
					sentAt[next[i]][i] = p.now
					next[i]++
				case !errors.Is(err, ErrWindowFull):
					t.Fatal(err)
				}
			}
		})
	}
	return h.Sum64(), slowest, p
}

func TestLockstepOverBadLink(t *testing.T) {
	link := Link{Delay: 100 * time.Millisecond, Loss: 0.05}
	d1, slowest, p := lockstep(t, 7, link, 10_000)
	d2, _, q := lockstep(t, 7, link, 10_000)
	if d1 != d2 || p.ea.Stats() != q.ea.Stats() || p.b.Stats() != q.b.Stats() {
		t.Errorf("the same seed gave digests %x and %x, stats %+v and %+v", d1, d2, p.ea.Stats(), q.ea.Stats())
	}
	if d3, _, _ := lockstep(t, 8, link, 1000); d3 == d1 {
		t.Error("another seed gave the same digest")
	}
	// A command whose packet is lost comes with the next one, a frame later.
	// Five losses in a row happen about once in a hundred runs.
	if limit := link.Delay + 6*frame; slowest > limit {
		t.Errorf("slowest command took %v, want at most %v", slowest, limit)
	}
	s := p.a.Stats()
	if s.RTT < 200*time.Millisecond || s.RTT > 240*time.Millisecond {
		t.Errorf("RTT = %v, want 200 ms and up to two frames", s.RTT)
	}
	if s.Loss < 0.01 || s.Loss > 0.12 {
		t.Errorf("loss = %.3f, want about 0.05", s.Loss)
	}
	t.Logf("slowest command %v, stats %+v", slowest, s)
}

func TestLockstepOverTerribleLink(t *testing.T) {
	link := Link{
		Delay: 60 * time.Millisecond, Jitter: 40 * time.Millisecond,
		Loss: 0.3, Duplicate: 0.2, Corrupt: 0.05,
		Reorder: 0.2, ReorderDelay: 150 * time.Millisecond,
	}
	for seed := range uint64(4) {
		_, slowest, p := lockstep(t, seed, link, 2000)
		s := p.eb.Stats()
		if s.Replayed == 0 || s.Forged == 0 {
			t.Errorf("seed %d: the link did not do its worst: %+v", seed, s)
		}
		t.Logf("seed %d: slowest %v, loss %.2f", seed, slowest, p.a.Stats().Loss)
	}
}

func TestLargestCommandsFit(t *testing.T) {
	p := newPair(t, 3, Link{Delay: 100 * time.Millisecond, Loss: 0.05}, nil).connect()
	p.ta.sent = nil
	cmd := func(tick uint64) []byte { return bytes.Repeat([]byte{byte(tick)}, MaxCommand) }
	sent, got := uint64(0), uint64(0)
	for frames := 0; got < 2000; frames++ {
		if frames > 2600 {
			t.Fatalf("only %d of 2000 ticks after %d frames", got, frames)
		}
		p.step(func() {
			if sent < 2000 && p.a.SendCommand(sent, cmd(sent)) == nil {
				p.a.SendHash(sent, sent)
				sent++
			}
			for tick, data, ok := p.b.RecvCommand(); ok; tick, data, ok = p.b.RecvCommand() {
				if tick != got || !bytes.Equal(data, cmd(tick)) {
					t.Fatalf("tick %d is wrong", tick)
				}
				got++
			}
		})
	}
}

func TestCommandRules(t *testing.T) {
	p := newPair(t, 1, Link{}, nil).connect()
	a := p.a
	check := func(what string, got, want error) {
		t.Helper()
		if !errors.Is(got, want) || (got == nil) != (want == nil) {
			t.Errorf("%s: error %v, want %v", what, got, want)
		}
	}
	check("first tick", a.SendCommand(50, []byte("x")), nil)
	check("same again", a.SendCommand(50, []byte("x")), nil)
	check("changed", a.SendCommand(50, []byte("y")), ErrChanged)
	check("changed length", a.SendCommand(50, nil), ErrChanged)
	check("gap", a.SendCommand(52, nil), ErrTickOrder)
	check("before the start", a.SendCommand(49, nil), ErrTickOrder)
	check("too large", a.SendCommand(51, make([]byte, MaxCommand+1)), ErrTooLarge)
	check("no overflow", new(commandSender).queue(1<<63, nil), ErrTickOrder)
	for range 10 {
		p.step(nil)
	}
	if a.commands.base != 51 {
		t.Fatalf("tick 50 was not acknowledged")
	}
	check("changed after it arrived", a.SendCommand(50, []byte("y")), ErrChanged)

	// Nobody takes them on the other side: the window fills and stays full.
	tick := uint64(51)
	for range 4 * CommandWindow {
		err := a.SendCommand(tick, nil)
		if err == nil {
			tick++
		} else {
			check("window", err, ErrWindowFull)
		}
		p.step(nil)
	}
	if want := uint64(50 + 2*CommandWindow); tick != want {
		t.Errorf("queued up to tick %d, want %d: a window here and one there", tick, want)
	}
	for want := uint64(50); want < 50+CommandWindow; want++ {
		if got, _, ok := p.b.RecvCommand(); !ok || got != want {
			t.Fatalf("RecvCommand = %d, %v, want %d", got, ok, want)
		}
	}
	if _, _, ok := p.b.RecvCommand(); ok {
		t.Error("a command past the window")
	}
	for range 5 {
		p.step(nil)
	}
	check("taking made room", a.SendCommand(tick, nil), nil)
}

func TestMissingTicks(t *testing.T) {
	var r commandReceiver
	rec := func(offsets ...byte) (b []byte) {
		for _, o := range offsets {
			b = append(b, o, 0, 1, o)
		}
		return b
	}
	if !r.accept(10, rec(0, 1, 4, 6)) {
		t.Fatal("refused")
	}
	if got := r.missing(nil); !slices.Equal(got, []uint64{12, 13, 15}) {
		t.Errorf("missing = %v", got)
	}
	if next, have := r.report(); next != 12 || have != 0b1010 {
		t.Errorf("report = %d, %b", next, have)
	}
	for want := uint64(10); want < 12; want++ {
		if tick, _, ok := r.take(); !ok || tick != want {
			t.Fatalf("take = %d, %v, want %d", tick, ok, want)
		}
	}
	if _, _, ok := r.take(); ok {
		t.Fatal("handed out a tick that is missing")
	}
	if r.accept(13, rec(0)) {
		t.Error("accepted a base past what was acknowledged")
	}
	if !r.accept(12, rec(1, 0, 3)) || len(r.missing(nil)) != 0 {
		t.Errorf("missing = %v after everything arrived", r.missing(nil))
	}
}

func TestDivergenceNamesFirstTick(t *testing.T) {
	p := newPair(t, 5, Link{Delay: 80 * time.Millisecond, Loss: 0.2, Reorder: 0.1, ReorderDelay: 100 * time.Millisecond}, nil).connect()
	const bad = 777
	hash := func(side int, tick uint64) uint64 {
		if side == 1 && tick >= bad {
			return tick*3 + 1
		}
		return tick * 3
	}
	var next [2]uint64
	var seen [2]int
	for range 1500 {
		p.step(func() {
			for i, peer := range []*Peer{p.a, p.b} {
				// One side hashes every tick, the other every third.
				if i == 1 && next[i]%3 != 0 {
					next[i]++
				} else if err := peer.SendHash(next[i], hash(i, next[i])); err == nil {
					next[i]++
				} else if !errors.Is(err, ErrWindowFull) {
					t.Fatal(err)
				}
			}
		})
		for i, e := range []*Endpoint{p.ea, p.eb} {
			for _, ev := range events(e) {
				if ev.Kind != EventDiverged {
					t.Fatalf("event %v %v", ev.Kind, ev.Err)
				}
				seen[i]++
			}
		}
	}
	if seen != [2]int{1, 1} {
		t.Errorf("diverged events = %v, want one each", seen)
	}
	want := uint64(bad) // a multiple of 3
	if d, ok := p.a.Diverged(); !ok || d != (Divergence{want, hash(0, want), hash(1, want)}) {
		t.Errorf("a: %+v, %v, want tick %d", d, ok, want)
	}
	if d, ok := p.b.Diverged(); !ok || d != (Divergence{want, hash(1, want), hash(0, want)}) {
		t.Errorf("b: %+v, %v, want tick %d", d, ok, want)
	}
}

func TestHashRules(t *testing.T) {
	var x hashExchange
	must := func(err, want error) {
		t.Helper()
		if !errors.Is(err, want) || (err == nil) != (want == nil) {
			t.Errorf("error %v, want %v", err, want)
		}
	}
	must(x.queue(5, 1), nil)
	must(x.queue(9, 2), nil)
	must(x.queue(5, 1), nil)
	must(x.queue(5, 2), ErrChanged)
	must(x.queue(7, 0), ErrTickOrder)
	for tick := uint64(10); x.localEnd < HashWindow; tick++ {
		must(x.queue(tick, 0), nil)
	}
	must(x.queue(5000, 0), ErrWindowFull)
	if x.acknowledge(1) {
		t.Error("acknowledged a hash that was never sent")
	}
	// A peer that never sends hashes must not stop this side.
	for tick := uint64(6000); tick < 7000; tick++ {
		x.append(nil, 1000)
		if !x.acknowledge(x.sent) {
			t.Fatal("refused")
		}
		must(x.queue(tick, 0), nil)
	}
	if x.unmatched == 0 {
		t.Error("hashes that were never compared are not counted")
	}
	pair := func(tick uint64) []byte { return binary.BigEndian.AppendUint64(nil, tick) }
	two := slices.Concat(pair(8), pair(0), pair(8), pair(0))
	if new(hashExchange).accept(0, two) {
		t.Error("accepted ticks that do not increase")
	}
	if new(hashExchange).accept(1, two) {
		t.Error("accepted a gap")
	}
}

// TestHashRingsOverrun sends far more hashes than the other side compares.
func TestHashRingsOverrun(t *testing.T) {
	var x hashExchange
	for i := range uint64(1000) {
		rec := binary.BigEndian.AppendUint64(nil, i)
		if !x.accept(i, binary.BigEndian.AppendUint64(rec, i)) {
			t.Fatal("refused")
		}
	}
	if err := x.queue(999, 0); err != nil {
		t.Fatal(err)
	}
	if d, ok := x.first, x.diverged; !ok || d.Tick != 999 {
		t.Errorf("divergence = %+v, %v", d, ok)
	}
}

func TestBulkBesideCommands(t *testing.T) {
	blob := make([]byte, 8<<20)
	seeded(9, 9).Read(blob)
	for _, tt := range []struct {
		name  string
		link  Link
		limit time.Duration // for the slowest command, in all
		took  time.Duration // for the blob
	}{
		{"delay and loss", Link{Delay: 100 * time.Millisecond, Loss: 0.05}, 250 * time.Millisecond, 20 * time.Second},
		// A line of 4 Mbit/s with a queue that could hold a whole second.
		{"thin line", Link{Delay: 30 * time.Millisecond, Bandwidth: 500_000, Queue: time.Second}, 250 * time.Millisecond, 40 * time.Second},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p := newPair(t, 11, tt.link, nil).connect()
			start := p.now
			var received []byte
			buf := make([]byte, 64<<10)
			rest := blob
			var sentAt []time.Duration
			var slowest, total time.Duration
			got := 0
			for len(received) < len(blob) {
				if p.now-start > 3*tt.took {
					t.Fatalf("%d of %d bytes after %v, stats %+v", len(received), len(blob), p.now-start, p.a.Stats())
				}
				p.step(func() {
					rest = rest[p.a.SendBulk(rest):]
					for n := p.b.RecvBulk(buf); n > 0; n = p.b.RecvBulk(buf) {
						received = append(received, buf[:n]...)
					}
					if err := p.a.SendCommand(uint64(len(sentAt)), command(0, uint64(len(sentAt)))); err != nil {
						t.Fatal(err)
					}
					sentAt = append(sentAt, p.now)
					for tick, _, ok := p.b.RecvCommand(); ok; tick, _, ok = p.b.RecvCommand() {
						slowest = max(slowest, p.now-sentAt[tick])
						total += p.now - sentAt[tick]
						got++
					}
				})
			}
			if !bytes.Equal(received, blob) {
				t.Fatal("the blob arrived changed")
			}
			if took := p.now - start; took > tt.took {
				t.Errorf("the blob took %v, want at most %v", took, tt.took)
			}
			if slowest > tt.limit {
				t.Errorf("slowest command took %v, want at most %v", slowest, tt.limit)
			}
			for range 60 {
				p.step(nil)
			}
			if n := p.a.BulkQueued(); n != 0 {
				t.Errorf("%d bytes still queued", n)
			}
			t.Logf("blob in %v, commands %v on average, slowest %v, stats %+v", p.now-start, total/time.Duration(got), slowest, p.a.Stats())
		})
	}
}

func TestBulkStopsWhenNobodyReads(t *testing.T) {
	p := newPair(t, 2, Link{Delay: 10 * time.Millisecond, Loss: 0.1}, nil).connect()
	data := make([]byte, 3*BulkBuffer)
	seeded(1, 1).Read(data)
	rest := data
	for range 600 {
		p.step(func() { rest = rest[p.a.SendBulk(rest):] })
	}
	if took := len(data) - len(rest); took != 2*BulkBuffer {
		t.Errorf("took %d bytes with nobody reading, want a buffer on each side, %d", took, 2*BulkBuffer)
	}
	// Odd reads, so chunks are taken in parts.
	var got []byte
	buf := make([]byte, 777)
	for range 3000 {
		p.step(func() {
			rest = rest[p.a.SendBulk(rest):]
			for range 20 {
				got = append(got, buf[:p.b.RecvBulk(buf)]...)
			}
		})
	}
	if !bytes.Equal(got, data) {
		t.Errorf("received %d bytes of %d, or changed", len(got), len(data))
	}
}

// TestBulkSlowFrames: the bulk channel finds the speed of the link even if the
// program that sends runs slowly, and makes no long queue there either.
func TestBulkSlowFrames(t *testing.T) {
	const size = 3 << 20
	data, buf := make([]byte, size), make([]byte, 64<<10)
	for _, test := range []struct {
		name string
		link Link
		slow time.Duration // the most that 3 MiB may take, for frames of 100 ms
	}{
		{"good", Link{Delay: 20 * time.Millisecond}, 7 * time.Second},
		{"jitter", Link{Delay: 40 * time.Millisecond, Jitter: 30 * time.Millisecond}, 8 * time.Second},
		{"narrow", Link{Delay: 20 * time.Millisecond, Bandwidth: 500_000, Queue: time.Second}, 12 * time.Second},
	} {
		for _, every := range []time.Duration{16, 50, 80, 100, 200} {
			p := newPair(t, 3, test.link, nil).connect()
			start, sent, got := p.now, 0, 0
			most := test.slow * max(100, every) / 100
			for ms := time.Duration(1); got < size && p.now-start < 2*most; ms++ {
				p.now += time.Millisecond
				if ms%every == 0 {
					p.ea.Poll(p.now)
					sent += p.a.SendBulk(data[sent:])
					p.ea.Flush(p.now)
				}
				if ms%16 == 0 {
					p.eb.Poll(p.now)
					for n := p.b.RecvBulk(buf); n > 0; n = p.b.RecvBulk(buf) {
						got += n
					}
					p.eb.Flush(p.now)
				}
			}
			took := p.now - start
			t.Logf("%s, frames of %d ms: %v, %+v", test.name, every, took, p.a.Stats())
			if got < size || took > most {
				t.Errorf("%s, frames of %d ms: %d bytes in %v, want %d in %v", test.name, every, got, took, size, most)
			}
			if rtt := p.a.Stats().RTT; rtt > 250*time.Millisecond+2*every*time.Millisecond {
				t.Errorf("%s, frames of %d ms: a round trip of %v", test.name, every, rtt)
			}
		}
	}
}

// TestSlowBulkRate: a rate far below a byte for each Flush still adds up.
func TestSlowBulkRate(t *testing.T) {
	const rate, size = 500, 8000
	p := newPair(t, 1, Link{}, func(a, _ *Config) { a.BulkRate = rate }).connect()
	if n := p.a.SendBulk(make([]byte, size)); n != size {
		t.Fatalf("took %d bytes", n)
	}
	start, got := p.now, 0
	buf := make([]byte, size)
	for got < size && p.now < start+time.Minute {
		p.now += time.Millisecond
		p.ea.Poll(p.now)
		p.eb.Poll(p.now)
		got += p.b.RecvBulk(buf)
		p.ea.Flush(p.now)
		p.eb.Flush(p.now)
	}
	// The first two packets may go at once, and every packet has a header.
	if took := p.now - start; got < size || took < 10*time.Second || took > 18*time.Second {
		t.Errorf("%d of %d bytes in %v at %d bytes a second", got, size, took, rate)
	}
}

func TestBulkSmallWrites(t *testing.T) {
	p := newPair(t, 4, Link{Delay: 30 * time.Millisecond, Loss: 0.2, Duplicate: 0.1}, nil).connect()
	rng := rand.New(rand.NewPCG(1, 1))
	var want, got []byte
	buf := make([]byte, 5000)
	for i := range 2000 {
		p.step(func() {
			if i < 1000 {
				b := bytes.Repeat([]byte{byte(i)}, rng.IntN(60))
				if n := p.a.SendBulk(b); n != len(b) {
					t.Fatalf("took %d of %d bytes", n, len(b))
				}
				want = append(want, b...)
			}
			got = append(got, buf[:p.b.RecvBulk(buf)]...)
		})
	}
	if !bytes.Equal(got, want) {
		t.Errorf("received %d bytes of %d, or changed", len(got), len(want))
	}
}

func TestCloseAndTimeout(t *testing.T) {
	t.Run("close", func(t *testing.T) {
		p := newPair(t, 1, Link{Delay: 20 * time.Millisecond}, nil).connect()
		p.b.SendCommand(0, []byte("last"))
		for range 5 {
			p.step(nil)
		}
		p.b.Close()
		p.b.Close()
		for range 5 {
			p.step(nil)
		}
		if ev := events(p.ea); len(ev) != 1 || ev[0].Kind != EventClosed || ev[0].Err != ErrPeerLeft || ev[0].Peer != p.a {
			t.Errorf("events = %v", ev)
		}
		if ev := events(p.eb); len(ev) != 1 || ev[0].Err != ErrClosed {
			t.Errorf("events at the closing side = %v", ev)
		}
		if _, data, ok := p.a.RecvCommand(); !ok || string(data) != "last" {
			t.Error("what had arrived is gone")
		}
		if err := p.a.SendCommand(0, nil); err != ErrNotConnected {
			t.Errorf("SendCommand after the end: %v", err)
		}
		if err := p.a.SendHash(0, 0); err != ErrNotConnected {
			t.Errorf("SendHash after the end: %v", err)
		}
		if p.a.SendBulk([]byte("x")) != 0 {
			t.Error("SendBulk after the end")
		}
		if len(p.ea.peers)+len(p.ea.index)+len(p.eb.peers)+len(p.eb.index) != 0 {
			t.Error("a closed session was kept")
		}
	})
	t.Run("idle", func(t *testing.T) {
		p := newPair(t, 1, Link{Delay: 20 * time.Millisecond}, nil).connect()
		for range 60 * 30 {
			p.step(nil)
		}
		if !p.a.Connected() || !p.b.Connected() {
			t.Error("a session with nothing to say ended")
		}
		if n := p.a.Stats().Sent; n > 100 {
			t.Errorf("%d packets in 30 s of nothing", n)
		}
	})
	t.Run("timeout", func(t *testing.T) {
		p := newPair(t, 1, Link{}, nil).connect()
		if err := p.net.SetLink(Link{Loss: 1}); err != nil {
			t.Fatal(err)
		}
		start := p.now
		for p.a.Err() == nil && p.now < start+time.Minute {
			p.step(nil)
		}
		if p.a.Err() != ErrTimeout {
			t.Errorf("err = %v", p.a.Err())
		}
		if took := p.now - start; took < DefaultTimeout-keepalive || took > DefaultTimeout+frame {
			t.Errorf("gave up after %v", took)
		}
	})
}

func TestReconnectRetriesAtCapacity(t *testing.T) {
	p := newPair(t, 1, Link{}, func(a, b *Config) { b.MaxPeers = 1 }).connect()
	key := wrapKey(p.ea.key)
	for i := range 2 {
		// Abandon each attempt after the answer, before confirming it.
		prev := p.eb.pending(p.ea.public)
		addr := netip.AddrPortFrom(addrA.Addr(), uint16(4100+i))
		e, err := newEndpoint(p.net.Port(addr), Config{Key: key, Protocol: "test"}, seeded(1, byte(i+3)))
		if err != nil {
			t.Fatal(err)
		}
		p.ea = e
		if _, err := e.Dial(p.now, addrB, p.eb.public); err != nil {
			t.Fatal(err)
		}
		for range 20 {
			p.step(nil)
			if p.eb.pending(e.public) != prev {
				break
			}
		}
		if q := p.eb.pending(e.public); q == nil || q == prev || !p.b.Connected() || len(p.eb.peers) != 2 {
			t.Fatalf("attempt %d failed to replace just the pending peer, stats %+v", i, p.eb.Stats())
		}
	}
}

func TestReconnect(t *testing.T) {
	p := newPair(t, 1, Link{Delay: 50 * time.Millisecond, Loss: 0.1}, nil).connect()
	old := p.b
	old.SendCommand(0, nil)
	// The same identity comes back from another address, as after a crash.
	ea, err := newEndpoint(p.net.Port(addrC), Config{Key: wrapKey(p.ea.key), Protocol: "test"}, seeded(1, 3))
	if err != nil {
		t.Fatal(err)
	}
	p.ea, p.b = ea, nil
	p.connect()
	if p.b == old || old.Err() != ErrReplaced {
		t.Errorf("old session: %v", old.Err())
	}
	if len(p.eb.peers) != 1 || len(p.eb.index) != 1 {
		t.Errorf("%d sessions kept", len(p.eb.peers))
	}
	// A new session starts from nothing.
	if err := p.b.SendCommand(900, []byte("back")); err != nil {
		t.Fatal(err)
	}
	for range 60 {
		p.step(nil)
	}
	if tick, data, ok := p.a.RecvCommand(); !ok || tick != 900 || string(data) != "back" {
		t.Errorf("RecvCommand = %d %q %v", tick, data, ok)
	}
}

// TestBothDial dials from both sides with every offset between them.
func TestBothDial(t *testing.T) {
	for offset := -15; offset <= 15; offset++ {
		p := newPair(t, 6, Link{Delay: 40 * time.Millisecond}, func(a, b *Config) { a.Authorize = anyone })
		up := [2]*Peer{}
		for i := range 200 {
			if i == 20 {
				p.ea.Dial(p.now, addrB, p.eb.public)
			}
			if i == 20+offset {
				p.eb.Dial(p.now, addrA, p.ea.public)
			}
			p.step(nil)
			for side, e := range []*Endpoint{p.ea, p.eb} {
				for _, ev := range events(e) {
					switch {
					case ev.Kind == EventConnected:
						if up[side] != nil {
							t.Fatalf("offset %d: side %d connected twice", offset, side)
						}
						up[side] = ev.Peer
					case ev.Err != ErrReplaced:
						t.Fatalf("offset %d: %v", offset, ev.Err)
					}
				}
			}
		}
		if up[0] == nil || up[1] == nil || !up[0].Connected() || !up[1].Connected() {
			t.Fatalf("offset %d: not connected", offset)
		}
		if up[0].localIndex != up[1].remoteIndex || up[1].localIndex != up[0].remoteIndex {
			t.Fatalf("offset %d: the sides hold different sessions", offset)
		}
	}
}

func TestThreePeers(t *testing.T) {
	network, _ := NewNetwork(1, Link{Delay: 30 * time.Millisecond, Loss: 0.1})
	var ends [3]*Endpoint
	for i := range ends {
		r := seeded(1, byte(10+i))
		var err error
		ends[i], err = newEndpoint(network.Port([]netip.AddrPort{addrA, addrB, addrC}[i]), Config{Key: testKey(t, randomKey(r)), Authorize: anyone}, r)
		if err != nil {
			t.Fatal(err)
		}
	}
	for i := range ends {
		for j := range i {
			if _, err := ends[i].Dial(0, []netip.AddrPort{addrA, addrB, addrC}[j], ends[j].public); err != nil {
				t.Fatal(err)
			}
		}
	}
	got := map[[2]PublicKey]uint64{}
	var tick uint64
	for f := range 900 {
		now := time.Duration(f) * frame
		ready := true
		for _, e := range ends {
			e.Poll(now)
			events(e)
			n := 0
			for _, p := range e.peers {
				if p.Connected() {
					n++
				}
			}
			ready = ready && n == 2
		}
		for _, e := range ends {
			for _, p := range e.peers {
				for at, data, ok := p.RecvCommand(); ok; at, data, ok = p.RecvCommand() {
					k := [2]PublicKey{e.public, p.key}
					if at != got[k] || !bytes.Equal(data, p.key[:8]) {
						t.Fatalf("tick %d of %v: %x", at, p, data)
					}
					got[k]++
				}
				if ready {
					if err := p.SendCommand(tick, e.public[:8]); err != nil {
						t.Fatal(err)
					}
				}
			}
			e.Flush(now)
		}
		if ready {
			tick++
		}
	}
	if len(got) != 6 {
		t.Fatalf("%d streams, want 6", len(got))
	}
	for k, n := range got {
		if n+20 < tick {
			t.Errorf("stream %v stopped at %d of %d", k, n, tick)
		}
	}
}
