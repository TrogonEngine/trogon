package online

import (
	"bytes"
	"testing"

	"github.com/trogonengine/trogon/netcode"
)

func TestHistoryBound(t *testing.T) {
	const size = netcode.CommandWindow
	h := commandHistory{first: 1, end: 1, slots: make([][]byte, size)}
	cmd := make([]byte, MaxCommand(2))
	initial := 0
	for rotation := range 50 {
		for range size {
			cmd[0] = byte(h.end)
			h.push([][]byte{cmd, cmd})
		}
		retained := 0
		for tick := h.first; tick < h.end; tick++ {
			b := h.at(tick)
			retained += cap(b)
			if len(b) != netcode.MaxCommand-1 || b[1] != byte(tick) {
				t.Fatalf("wrong command for tick %d", tick)
			}
		}
		if rotation == 0 {
			initial = retained
		}
		if retained != initial || h.end-h.first != size {
			t.Fatalf("rotation %d retained %d bytes across %d ticks, expected %d bytes and %d ticks", rotation, retained, h.end-h.first, initial, size)
		}
	}
	t.Logf("50 rotations held %d command bytes plus %d slot headers", initial, len(h.slots))
}

// A slow bulk transfer may outlive the slots it started from.
func TestPendingWelcomeOwnsHistory(t *testing.T) {
	g := Game{start: 1, history: commandHistory{first: 1, end: 1, slots: make([][]byte, 3)}}
	for i := range byte(3) {
		g.history.push([][]byte{{i}, nil})
	}
	q := guest{in: make([]byte, helloSize)}
	g.welcome(1, &q)
	for range 10 {
		g.history.push([][]byte{{42}, nil})
	}
	if q.next != 4 || !bytes.Equal(q.out[welcomeSize:], []byte{1, 0, 0, 1, 1, 0, 1, 2, 0}) {
		t.Fatalf("pending welcome changed: next %d, data %x", q.next, q.out)
	}
}

func TestHistoryLimits(t *testing.T) {
	for _, n := range []int{-1, netcode.CommandWindow - 1, 1<<20 + 1} {
		g := Game{cfg: Config{HistoryTicks: n}}
		if g.initHistory() == nil {
			t.Fatalf("accepted history length %d", n)
		}
	}
}
