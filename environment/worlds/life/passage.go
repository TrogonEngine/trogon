package life

import (
	"fmt"

	"github.com/trogonengine/trogon/environment/procedural"
)

// Destination identifies one side of a door. Building names the interior
// instance, even on the way out. Cell is in the destination's metre grid.
type Destination struct {
	Building string
	Outdoors bool
	Cell     procedural.Cell
	FloorCM  int32
}

// Readiness is a snapshot for one destination. Include the destination
// actually loaded so that a late result for another door cannot admit travel.
type Readiness struct {
	Destination             Destination
	Ground, Collision, Path bool
}

// PassageProbe checks the game's loaded resources on each crossing attempt.
// Read only the given town's world on the app goroutine. For deterministic
// replay, derive readiness from simulation state or record the admission tick.
// A nil probe means the game keeps all destinations permanently resident.
type PassageProbe func(*Town, Destination) Readiness

// PassagePending is returned before any change in player space or custody.
// Load the missing resources and retry from the player's current cell.
// A different destination's readiness is discarded.
type PassagePending struct {
	Readiness
}

func (p *PassagePending) Error() string {
	return fmt.Sprintf("life: destination %+v pending (ground=%t collision=%t path=%t)", p.Destination, p.Ground, p.Collision, p.Path)
}

func (t *Town) checkPassage(dst Destination) error {
	if t.passage == nil {
		return nil
	}
	have := t.passage(t, dst)
	if have.Destination != dst {
		have = Readiness{Destination: dst}
	}
	if !have.Ground || !have.Collision || !have.Path {
		return &PassagePending{have}
	}
	return nil
}
