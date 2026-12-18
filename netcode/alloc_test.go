package netcode

import (
	"testing"
	"time"
)

// busy returns a connected pair and one frame of everything: commands both
// ways, hashes, bulk data.
func busy(t testing.TB, link Link) (p *pair, frameOfWork func()) {
	p = newPair(t, 1, link, nil).connect()
	data := make([]byte, 64<<10)
	buf := make([]byte, 64<<10)
	var tick uint64
	missing := make([]uint64, 0, CommandWindow)
	work := func() {
		for _, q := range [2]*Peer{p.a, p.b} {
			for _, _, ok := q.RecvCommand(); ok; _, _, ok = q.RecvCommand() {
			}
			missing = q.Missing(missing[:0])
			if err := q.SendCommand(tick, data[:24]); err != nil {
				t.Fatal(err)
			}
			if err := q.SendHash(tick, tick); err != nil {
				t.Fatal(err)
			}
			q.SendBulk(data)
			q.RecvBulk(buf)
		}
		tick++
	}
	frameOfWork = func() { p.step(work) }
	for range 2000 {
		frameOfWork()
	}
	return p, frameOfWork
}

func TestRunningAllocatesNothing(t *testing.T) {
	for name, link := range map[string]Link{
		"good link": {},
		"bad link":  {Delay: 60 * time.Millisecond, Jitter: 10 * time.Millisecond, Loss: 0.05, Duplicate: 0.05, Corrupt: 0.02},
	} {
		t.Run(name, func(t *testing.T) {
			p, frameOfWork := busy(t, link)
			before := p.eb.Stats().Received
			if n := testing.AllocsPerRun(500, frameOfWork); n != 0 {
				t.Errorf("%v allocations a frame", n)
			}
			if got := p.eb.Stats().Received - before; got < 1000 {
				t.Errorf("only %d packets", got)
			}
		})
	}
}

// BenchmarkFrame is one frame of both sides: commands, hashes and bulk data
// in both directions over a simulated link.
func BenchmarkFrame(b *testing.B) {
	p, frameOfWork := busy(b, Link{Delay: 50 * time.Millisecond, Loss: 0.05})
	b.ReportAllocs()
	before := p.a.Stats()
	for b.Loop() {
		frameOfWork()
	}
	after := p.a.Stats()
	b.ReportMetric(float64(after.Sent+after.Received-before.Sent-before.Received)/float64(b.N), "packets/op")
}

// BenchmarkCommandPacket is one command from SendCommand to RecvCommand.
func BenchmarkCommandPacket(b *testing.B) {
	p := newPair(b, 1, Link{}, nil).connect()
	cmd := make([]byte, 24)
	var tick uint64
	work := func() {
		if err := p.a.SendCommand(tick, cmd); err != nil {
			b.Fatal(err)
		}
		tick++
		for _, _, ok := p.b.RecvCommand(); ok; _, _, ok = p.b.RecvCommand() {
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		p.step(work)
	}
}

// BenchmarkHello is the cost of one datagram of a handshake flood.
func BenchmarkHello(b *testing.B) {
	e, err := NewEndpoint(new(count), Config{Key: GenerateKey(), Authorize: anyone})
	if err != nil {
		b.Fatal(err)
	}
	hello := make([]byte, helloSize)
	hello[0], hello[1] = kindHello, wireVersion
	b.ReportAllocs()
	for b.Loop() {
		inject(e, addrC, hello)
	}
}
