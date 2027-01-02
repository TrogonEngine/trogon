//go:build agentapi

package agentapi

import (
	"slices"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// TestChangeLogWindow checks the change log against dropping the oldest
// revisions with slices.Delete, past several moves of its window, with
// revisions of one to five changes and a reset in between.
func TestChangeLogWindow(t *testing.T) {
	var ws worldState
	var want []agent.Change
	var floor uint64
	rev := uint64(0)
	for i := range 3*maxLog + 1000 {
		if i == maxLog+500 {
			ws.log, want, ws.floor, floor = ws.log[:0], want[:0], rev, rev // as sim.reset
		}
		if i%(i%5+1) == 0 {
			rev++
		}
		ch := agent.Change{Revision: rev, Batch: uint64(i)}
		ws.append(ch)
		want = append(want, ch)
		if len(want) > maxLog {
			n := len(want) - maxLog
			for n < len(want) && want[n].Revision == want[n-1].Revision {
				n++
			}
			floor = want[n-1].Revision
			want = slices.Delete(want, 0, n)
		}
		if i%997 == 0 || i > 3*maxLog {
			if ws.floor != floor || !slices.EqualFunc(ws.log, want, func(a, b agent.Change) bool { return a.Revision == b.Revision && a.Batch == b.Batch }) {
				t.Fatalf("change %d: floor %d, want %d; %d changes, want %d", i, ws.floor, floor, len(ws.log), len(want))
			}
		}
	}
	if cap(ws.logBuf) != maxLog+logSlack {
		t.Fatal("buffer of", cap(ws.logBuf))
	}
}

// BenchmarkChangeLogAppend appends to a full change log, one change a
// revision, so that every append drops one.
func BenchmarkChangeLogAppend(b *testing.B) {
	var ws worldState
	for i := range maxLog {
		ws.append(agent.Change{Revision: uint64(i + 1)})
	}
	rev := uint64(maxLog)
	b.ResetTimer()
	for range b.N {
		rev++
		ws.append(agent.Change{Revision: rev})
	}
}
