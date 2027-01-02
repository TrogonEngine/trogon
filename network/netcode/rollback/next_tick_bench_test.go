package rollback_test

import (
	"testing"

	"github.com/trogonengine/trogon/network/netcode/rollback"
)

// Keep the payload, number of players and number of simulated ticks the
// same. Only the interval between draining confirmed inputs changes.
func BenchmarkNextTickDrain(b *testing.B) {
	for _, tc := range []struct {
		name  string
		every uint64
	}{{"each", 1}, {"delayed", 600}} {
		b.Run(tc.name, func(b *testing.B) {
			h, _ := join(b, rollback.Config{Players: 2})
			out := make([][]byte, 0, 2)
			input := make([]byte, 9)
			b.ReportAllocs()
			for b.Loop() {
				tick := h.Tick() + 1
				input[0] = byte(tick)
				if err := h.Receive(1, tick, input); err != nil {
					b.Fatal(err)
				}
				if _, ok, err := h.Step(input); err != nil || !ok {
					b.Fatalf("step %t %v", ok, err)
				}
				if tick%tc.every == 0 {
					for {
						_, cmds, ok := h.NextTick(out[:0])
						out = cmds
						if !ok {
							break
						}
					}
				}
				for _, ok := h.NextHash(); ok; _, ok = h.NextHash() {
				}
			}
		})
	}
}
