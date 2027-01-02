package agent_test

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

func TestPlayLog(t *testing.T) {
	var none *agent.PlayLog
	none.Add(1, "x", "")
	if ev, missed := none.Since(0); ev != nil || missed != 0 {
		t.Error("a nil log has events")
	}
	l := new(agent.PlayLog)
	for i := range uint64(300) {
		l.Add(i, "step", "")
	}
	ev, missed := l.Since(10)
	if l.Total() != 300 || missed != 34 || len(ev) != 256 || ev[0].Tick != 44 || ev[255].Tick != 299 {
		t.Errorf("%d events from tick %d, %d missed", len(ev), ev[0].Tick, missed)
	}
	if ev, _ := l.Since(298); len(ev) != 2 {
		t.Errorf("%d events since 298", len(ev))
	}
	if ev, _ := l.Since(300); ev != nil {
		t.Error("events after the last")
	}
}
