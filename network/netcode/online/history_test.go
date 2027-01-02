package online

import (
	"bytes"
	"testing"

	"github.com/trogonengine/trogon/network/netcode"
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
			if len(b) != 2*(2+MaxCommand(2)) || b[2] != byte(tick) {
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

func TestSplit(t *testing.T) {
	long := bytes.Repeat([]byte{7}, 200)
	var tick []byte
	for _, cmd := range [][]byte{nil, {1}, bytes.Repeat([]byte{2}, 127), bytes.Repeat([]byte{3}, 128), long} {
		tick = append(appendLength(tick, len(cmd)), cmd...)
	}
	cmds, rest, err := split(nil, append(tick, 9), 5)
	if err != nil || len(cmds) != 5 || !bytes.Equal(rest, []byte{9}) || !bytes.Equal(cmds[4], long) || len(cmds[3]) != 128 || len(cmds[2]) != 127 {
		t.Fatalf("split = %d commands, rest %x, %v", len(cmds), rest, err)
	}
	for n := range len(tick) {
		if _, _, err := split(nil, tick[:n], 5); err != errShort {
			t.Fatalf("cut after %d bytes: %v", n, err)
		}
	}
	for name, b := range map[string][]byte{
		"two bytes for a short length": {0x80, 5, 1, 2, 3, 4, 5},
		"two bytes for zero":           {0x80, 0},
		"over MaxCommand":              append([]byte{0x80 | byte((MaxCommand(1)+1)>>8), byte(MaxCommand(1) + 1)}, make([]byte, MaxCommand(1)+1)...),
		"far over MaxCommand":          {0xff, 0xff},
	} {
		if _, _, err := split(nil, b, 1); err == nil || err == errShort {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, _, err := split(nil, append(appendLength(nil, MaxCommand(1)), make([]byte, MaxCommand(1))...), 1); err != nil {
		t.Errorf("the largest command: %v", err)
	}
}
