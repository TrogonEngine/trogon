package rollback_test

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/trogonengine/trogon/network/netcode/rollback"
)

func tickInput(p byte, tick uint64) []byte {
	return binary.LittleEndian.AppendUint64([]byte{p}, tick)
}

// Delay consumption, including the case where a future guest input
// wraps before the host itself crosses the end of the ring.
func TestDelayedNextTick(t *testing.T) {
	for _, tc := range []struct {
		name                string
		ticks, ahead, delay uint64
	}{
		{"host wrap", 600, 0, 0},
		{"guest wraps first", 14, 243, 0},
		{"input delay", 514, 0, 3},
		{"drain before wrap", 200, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, host := join(t, rollback.Config{Players: 2, Delay: tc.delay})
			for i := uint64(1); i <= tc.ticks; i++ {
				tick := i + tc.delay
				if err := h.Receive(1, tick, tickInput(1, tick)); err != nil {
					t.Fatal(err)
				}
				if got, ok, err := h.Step(tickInput(0, tick)); err != nil || !ok || got != tick {
					t.Fatalf("step %d: %d %t %v", tick, got, ok, err)
				}
			}
			for i := tc.ticks + 1; i <= tc.ticks+tc.ahead; i++ {
				if err := h.Receive(1, i, tickInput(1, i)); err != nil {
					t.Fatal(err)
				}
			}
			g, guest := join(t, rollback.Config{Players: 2, Local: 1, Delay: tc.delay})
			wrong := 0
			for i := tc.delay + 1; i <= tc.ticks; i++ {
				tick, c, ok := h.NextTick(nil)
				if !ok || tick != i || len(c) != 2 {
					t.Fatalf("want tick %d, got %d, %t, %v", i, tick, ok, c)
				}
				for p := range c {
					if !bytes.Equal(c[p], tickInput(byte(p), tick)) {
						if wrong == 0 {
							t.Logf("tick %d player %d got %x, want %x", tick, p, c[p], tickInput(byte(p), tick))
						}
						wrong++
					}
				}
				if err := g.Confirm(tick, c); err != nil {
					t.Fatal(err)
				}
				if done, err := g.Follow(10); !done || err != nil {
					t.Fatalf("follow %d: %t %v", tick, done, err)
				}
			}
			if wrong > 0 || *host.state != *guest.state || g.Tick() != h.Tick() {
				t.Errorf("%d mismatched player inputs, host=%+v guest=%+v", wrong, *host.state, *guest.state)
			}
			if _, _, ok := h.NextTick(nil); ok {
				t.Fatal("duplicate tick")
			}
		})
	}
}

// After one confirmed tick there is no guest input. Simulation alone
// will reuse the guest slot, even if Receive never touches it again.
func TestNextTickAfterPrediction(t *testing.T) {
	h, _ := join(t, rollback.Config{Players: 2})
	if err := h.Receive(1, 1, tickInput(1, 1)); err != nil {
		t.Fatal(err)
	}
	for range 300 {
		if _, ok, err := h.Step(nil); err != nil || !ok {
			t.Fatalf("step: %t %v", ok, err)
		}
	}
	for i := uint64(1); i <= h.Confirmed(); i++ {
		tick, c, ok := h.NextTick(nil)
		var want []byte
		if i == 1 {
			want = tickInput(1, 1)
		}
		if !ok || tick != i || len(c) != 2 || !bytes.Equal(c[1], want) {
			t.Fatalf("tick %d: %v, want guest input %x", tick, c, want)
		}
	}
}
