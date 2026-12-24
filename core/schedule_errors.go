package core

import (
	"fmt"
	"strings"
)

// Sentinel errors returned (wrapped) when [App.Start] builds the schedule,
// and by [App.RunStage].
const (
	// ErrInvalidSystem reports a system with an empty name, no Run function,
	// a zero TypeID in a declaration, or an empty name in After or Before.
	ErrInvalidSystem Error = "core: invalid system"
	// ErrInvalidStage reports a Stage value that is not one of the frame
	// stages.
	ErrInvalidStage Error = "core: invalid stage"
	// ErrDuplicateSystem reports two systems with the same name. Names are
	// unique across all stages.
	ErrDuplicateSystem Error = "core: duplicate system name"
	// ErrUnknownSystem reports an After or Before entry naming a system that
	// is not registered in the same stage.
	ErrUnknownSystem Error = "core: order names an unknown system"
	// ErrSystemCycle reports After and Before constraints that form a cycle.
	// The concrete error is a *[SystemCycleError] carrying the chain.
	ErrSystemCycle Error = "core: system order cycle"
	// ErrSystemConflict reports two systems of one stage whose declarations
	// conflict and that no After or Before constraint orders. The concrete
	// error is a *[ConflictError] naming the pair and the keys.
	ErrSystemConflict Error = "core: unordered conflicting systems"
)

// SystemCycleError reports a cycle in the order constraints of one stage. It
// matches [ErrSystemCycle] under [errors.Is].
//
// Systems is a closed loop: each system must run after the next one, and the
// last must run after the first. The chain starts at the smallest name in
// the cycle. A system ordered against itself is a chain of one.
type SystemCycleError struct {
	Stage   Stage
	Systems []string
}

// Error prints the chain, for example:
//
//	core: system order cycle in FixedUpdate: a after b after c after a
func (e *SystemCycleError) Error() string {
	var b strings.Builder
	b.WriteString(string(ErrSystemCycle))
	b.WriteString(" in ")
	b.WriteString(e.Stage.String())
	b.WriteString(": ")
	for _, name := range e.Systems {
		b.WriteString(name)
		b.WriteString(" after ")
	}
	if len(e.Systems) > 0 {
		b.WriteString(e.Systems[0])
	}
	return b.String()
}

// Is reports whether target is [ErrSystemCycle].
func (e *SystemCycleError) Is(target error) bool { return target == ErrSystemCycle }

// ConflictError reports two systems of one stage whose declarations conflict
// while no After or Before constraint, direct or through other systems,
// orders them. It matches [ErrSystemConflict] under [errors.Is].
type ConflictError struct {
	Stage Stage
	// Systems is the pair, smaller name first.
	Systems [2]string
	// Keys lists the components and resources the two systems conflict on:
	// each is written by one and read or written by the other. It is ordered
	// by kind, then type name. It is empty when the conflict is that one of
	// the systems is Exclusive.
	Keys []AccessKey
}

// Error names the pair and what they conflict on, for example:
//
//	core: unordered conflicting systems: "ai.steer" and "physics.integrate" in FixedUpdate conflict on component game.Velocity; order them with After or Before
func (e *ConflictError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %q and %q in %s conflict ", string(ErrSystemConflict), e.Systems[0], e.Systems[1], e.Stage)
	if len(e.Keys) == 0 {
		b.WriteString("because one is Exclusive")
	} else {
		b.WriteString("on ")
		for i, k := range e.Keys {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(k.String())
		}
	}
	b.WriteString("; order them with After or Before")
	return b.String()
}

// Is reports whether target is [ErrSystemConflict].
func (e *ConflictError) Is(target error) bool { return target == ErrSystemConflict }
