package core

import "strings"

// Error is the type of this package's sentinel errors. Because it is a string
// type the sentinels are constants: they cannot be reassigned, so the package
// keeps no mutable state. Match them with [errors.Is]; the errors returned by
// this package wrap them with context.
type Error string

// Error implements the error interface.
func (e Error) Error() string { return string(e) }

// Sentinel errors returned (wrapped) by plugin resolution and the App
// lifecycle.
const (
	// ErrInvalidPlugin reports a nil plugin, an empty plugin ID or an empty
	// capability name.
	ErrInvalidPlugin Error = "core: invalid plugin"
	// ErrDuplicatePluginID reports two plugins with the same ID.
	ErrDuplicatePluginID Error = "core: duplicate plugin ID"
	// ErrDuplicateProvider reports a capability provided by more than one
	// plugin.
	ErrDuplicateProvider Error = "core: capability has more than one provider"
	// ErrMissingProvider reports a required capability that no plugin
	// provides.
	ErrMissingProvider Error = "core: required capability has no provider"
	// ErrCycle reports a dependency cycle. The concrete error is a
	// *[CycleError] carrying the full chain.
	ErrCycle Error = "core: plugin dependency cycle"
	// ErrLifecycle reports a lifecycle method called in the wrong state, such
	// as Start called twice.
	ErrLifecycle Error = "core: invalid lifecycle transition"
)

// CycleLink is one edge of a dependency cycle: plugin From depends on
// Capability, which plugin To provides.
type CycleLink struct {
	From       string
	To         string
	Capability Capability
	// Optional is true when the edge comes from OptionalAfter rather than
	// Requires.
	Optional bool
}

// CycleError reports a dependency cycle with its full chain. It matches
// [ErrCycle] under [errors.Is].
//
// Links form a closed loop: Links[i].To == Links[i+1].From, and the last
// link's To is the first link's From. The chain starts at the plugin with the
// smallest ID in the cycle.
type CycleError struct {
	Links []CycleLink
}

// Error prints the chain, for example:
//
//	core: plugin dependency cycle: a --requires x--> b --after y--> a
func (e *CycleError) Error() string {
	var b strings.Builder
	b.WriteString(string(ErrCycle))
	b.WriteString(": ")
	for i, l := range e.Links {
		if i == 0 {
			b.WriteString(l.From)
		}
		if l.Optional {
			b.WriteString(" --after ")
		} else {
			b.WriteString(" --requires ")
		}
		b.WriteString(string(l.Capability))
		b.WriteString("--> ")
		b.WriteString(l.To)
	}
	return b.String()
}

// Is reports whether target is [ErrCycle].
func (e *CycleError) Is(target error) bool { return target == ErrCycle }
