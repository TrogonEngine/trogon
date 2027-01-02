package together_test

import (
	"testing"

	"github.com/trogonengine/trogon/cmd/internal/together"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/testing/trogontest"
)

// A late walk replaces three predicted ticks of standing still. Physics
// catches up in one frame, but the displayed character takes several.
func TestRemoteCorrection(t *testing.T) {
	m := newParty(t, 42, 2, netcode.Link{}).turnOn(0)
	local, remote := together.Person(0), together.Person(1)
	packets := m.app.MustResource[*gfx.Packets]()
	idle := together.Command{}.Append(nil)
	walk := together.Command{Forward: 127}.Append(nil)
	send := idle
	if err := m.app.SetTickDriver(func(_ int, ticks core.Ticks) error {
		if send != nil {
			if err := m.s.Receive(1, m.s.Known()+1, send); err != nil {
				return err
			}
		}
		_, _, err := m.s.Step(ticks, walk)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	step := func() float32 {
		t.Helper()
		was := m.game.Feet(0)[2]
		if err := m.app.Frame(frame); err != nil {
			t.Fatal(err)
		}
		pk, _ := packets.Front()
		var torso, visor, here float32
		for _, inst := range pk.Instances {
			switch inst.Entity {
			case remote.Torso:
				torso = inst.Transform[14]
			case remote.Visor:
				visor = inst.Transform[14]
			case local.Torso:
				here = inst.Transform[14]
			}
		}
		if d := visor - torso; d < 0.269 || d > 0.271 {
			t.Fatalf("visor detached from torso: %f m ahead", d)
		}
		if d := here - (was + pk.Alpha*(m.game.Feet(0)[2]-was)); d < -0.001 || d > 0.001 {
			t.Fatalf("local torso shifted by %f m", d)
		}
		return torso
	}
	// Let the renderer upload the player meshes. They load on other
	// goroutines, so wait until both players are drawn, after at least
	// the 30 frames this always ran.
	frames := 0
	trogontest.FrameUntil(t, m.app, frame, "both players drawn", func() bool {
		frames++
		pk, _ := packets.Front()
		var drawn int
		for _, inst := range pk.Instances {
			switch inst.Entity {
			case remote.Torso, remote.Visor, local.Torso:
				drawn++
			}
		}
		return frames >= 30 && drawn == 3
	})
	send = nil
	for range 4 {
		step()
	}
	before := step()
	send = walk
	shown := step()
	at := m.game.Feet(1)[2]
	if m.s.Stats().Rollbacks != 1 || at-before < 0.3 || shown <= before || shown-before >= (at-before)/2 {
		t.Fatalf("after late walk: before %f, shown %f, simulated %f, %+v", before, shown, at, m.s.Stats())
	}
	for range 10 {
		next := step()
		if next <= shown {
			t.Fatalf("remote player stopped at %f (was %f)", next, shown)
		}
		shown = next
	}
	// Once settled, only the renderer's ordinary one-tick interpolation remains.
	if lag := m.game.Feet(1)[2] - shown; lag < 0 || lag > 0.085 {
		t.Errorf("after ten frames, still %f m behind", lag)
	}
}
