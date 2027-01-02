package gamepreview

import (
	"github.com/trogonengine/trogon/authoring/editor/internal/framepipe"
	"github.com/trogonengine/trogon/authoring/editor/preview/control"
	"testing"
)

func TestWorkerRouting(t *testing.T) {
	h := Host{active: &game{}, status: Status{PID: 11, Workers: []control.Status{{ID: "agent", PID: 22}}}}
	cmd := framepipe.Command{Action: framepipe.Rebuild, Slot: 1, PID: 22}
	if h.Control(12, "agent", cmd) || h.Control(11, "wrong", cmd) {
		t.Fatal("stale preview or wrong ID")
	}
	if !h.Control(11, "agent", cmd) || h.Control(11, "agent", cmd) || h.command != cmd {
		t.Fatal("one command per response")
	}
	h.active = nil
	h.sending = false
	if h.Control(11, "agent", cmd) {
		t.Fatal("no game")
	}
}
