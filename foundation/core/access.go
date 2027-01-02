package core

import (
	"cmp"
	"fmt"
	"slices"
)

// ErrUndeclaredAccess reports a system that touched something it did not
// declare. The concrete error is an *[AccessError] naming the system and the
// key; in checked mode it is the value the system's goroutine panics with.
const ErrUndeclaredAccess Error = "core: undeclared access"

// typeKey[T] identifies the Go type T. Distinct type arguments give distinct,
// comparable zero-size values, so a type is its own key and no reflection is
// needed to compare two of them.
type typeKey[T any] struct{}

// typeName implements typeNamer. It is called only to build messages.
func (typeKey[T]) typeName() string { return typeName[T]() }

// typeNamer is the method set of every typeKey[T].
type typeNamer interface{ typeName() string }

// TypeID identifies a Go type in an access declaration. Get one with [T].
// TypeIDs are comparable: two are equal exactly when they name the same type,
// with the same exactness as the resource registry (a named type and its
// underlying type, or X and *X, are different types).
//
// The zero TypeID names no type and is rejected in a declaration.
type TypeID struct{ key typeNamer }

// T returns the TypeID of X. It does not allocate.
//
//	core.T[Transform]()
func T[X any]() TypeID { return TypeID{typeKey[X]{}} }

// Types collects TypeIDs into a list for a [System] declaration:
//
//	Reads: core.Types(core.T[Velocity](), core.T[Collider]()),
func Types(ids ...TypeID) []TypeID { return ids }

// String returns the Go name of the type, for messages. The name is not a
// stable identifier: nothing is ordered, hashed or saved by it.
func (t TypeID) String() string {
	if t.key == nil {
		return "<no type>"
	}
	return t.key.typeName()
}

// AccessKind says which kind of shared state an [AccessKey] names. Each kind
// is its own namespace: a component of type X and a resource of type X are
// different keys.
type AccessKind uint8

// The kinds of shared state a system can declare. The zero AccessKind is
// invalid.
const (
	// AccessComponent is an ECS component type, declared in System.Reads and
	// System.Writes.
	AccessComponent AccessKind = iota + 1
	// AccessResource is a resource type, declared in System.ReadsRes and
	// System.WritesRes.
	AccessResource
	// AccessEvent is an event type. Reading it means consuming it
	// (System.Consumes); writing it means emitting it (System.Emits). Events
	// are access-checked but never make two systems conflict.
	AccessEvent
)

// String returns "component", "resource" or "event".
func (k AccessKind) String() string {
	switch k {
	case AccessComponent:
		return "component"
	case AccessResource:
		return "resource"
	case AccessEvent:
		return "event"
	}
	return fmt.Sprintf("AccessKind(%d)", uint8(k))
}

// AccessKey names one piece of shared state a system can touch: a component,
// resource or event type. It is the unit of both the scheduler's conflict
// check and the access check, and it is comparable.
//
// Whatever hands shared state to a system (the resource accessors on
// [SystemCtx] today; world views and the event bus later) builds the key for
// what is being touched and passes it to [SystemCtx.CheckRead] or
// [SystemCtx.CheckWrite].
type AccessKey struct {
	Kind AccessKind
	Type TypeID
}

// String returns the kind and the type name, for example
// "resource *nav.Grid".
func (k AccessKey) String() string { return k.Kind.String() + " " + k.Type.String() }

// AccessError reports that System, running in Stage, read or wrote Key
// without declaring it. It matches [ErrUndeclaredAccess] under [errors.Is].
type AccessError struct {
	System string
	Stage  Stage
	Key    AccessKey
	// Write is true when the undeclared access was a write (for an event, an
	// emit) and false when it was a read (for an event, a consume).
	Write bool
}

// Error names the system, what it did, and the System field that should have
// declared it, for example:
//
//	core: undeclared access: system "nav.rebuild" (FixedUpdate) writes resource *nav.Grid; declare it in WritesRes
func (e *AccessError) Error() string {
	return fmt.Sprintf("%s: system %q (%s) %s %s; declare it in %s",
		string(ErrUndeclaredAccess), e.System, e.Stage, accessVerb(e.Key.Kind, e.Write), e.Key, accessField(e.Key.Kind, e.Write))
}

// Is reports whether target is [ErrUndeclaredAccess].
func (e *AccessError) Is(target error) bool { return target == ErrUndeclaredAccess }

// accessVerb returns the verb for an access of the given kind.
func accessVerb(kind AccessKind, write bool) string {
	switch {
	case kind == AccessEvent && write:
		return "emits"
	case kind == AccessEvent:
		return "consumes"
	case write:
		return "writes"
	}
	return "reads"
}

// accessField returns the name of the System field that declares an access
// of the given kind.
func accessField(kind AccessKind, write bool) string {
	switch kind {
	case AccessComponent:
		if write {
			return "Writes"
		}
		return "Reads"
	case AccessResource:
		if write {
			return "WritesRes"
		}
		return "ReadsRes"
	case AccessEvent:
		if write {
			return "Emits"
		}
		return "Consumes"
	}
	return "a declaration"
}

// accessMode is the set of things a system may do with one key.
type accessMode uint8

const (
	accessRead  accessMode = 1 << iota // read a component or resource; consume an event
	accessWrite                        // write a component or resource; emit an event
)

// accessEntry is one declared key with what the system may do with it.
type accessEntry struct {
	key  AccessKey
	mode accessMode
}

// accessSet is a system's declarations in the form the scheduler and the
// access check use: one entry per key, in a fixed order.
type accessSet struct {
	exclusive bool
	entries   []accessEntry
}

// newAccessSet normalizes s's declarations. A component or resource in a
// write list may also be read. Emitting and consuming an event are separate
// permissions: neither implies the other.
func newAccessSet(s *System) accessSet {
	set := accessSet{exclusive: s.Exclusive}
	set.add(AccessComponent, s.Reads, accessRead)
	set.add(AccessComponent, s.Writes, accessRead|accessWrite)
	set.add(AccessResource, s.ReadsRes, accessRead)
	set.add(AccessResource, s.WritesRes, accessRead|accessWrite)
	set.add(AccessEvent, s.Consumes, accessRead)
	set.add(AccessEvent, s.Emits, accessWrite)
	// Kind, then type name: an order that does not depend on how the lists
	// were written, so conflict reports list keys the same way every time.
	slices.SortStableFunc(set.entries, func(a, b accessEntry) int {
		if c := cmp.Compare(a.key.Kind, b.key.Kind); c != 0 {
			return c
		}
		return cmp.Compare(a.key.Type.String(), b.key.Type.String())
	})
	return set
}

// add merges ids into the set with the given mode.
func (s *accessSet) add(kind AccessKind, ids []TypeID, mode accessMode) {
	for _, id := range ids {
		key := AccessKey{Kind: kind, Type: id}
		if i := s.index(key); i >= 0 {
			s.entries[i].mode |= mode
			continue
		}
		s.entries = append(s.entries, accessEntry{key: key, mode: mode})
	}
}

// index returns the position of key in the set, or -1. Sets are small, so a
// scan beats a map and needs no hashing.
func (s *accessSet) index(key AccessKey) int {
	for i := range s.entries {
		if s.entries[i].key == key {
			return i
		}
	}
	return -1
}

// allows reports whether the set permits the access.
func (s *accessSet) allows(key AccessKey, mode accessMode) bool {
	if s.exclusive {
		return true
	}
	i := s.index(key)
	return i >= 0 && s.entries[i].mode&mode == mode
}

// touchesWorld reports whether the set declares anything an exclusive system
// conflicts with: exclusivity itself, or any component or resource.
func (s *accessSet) touchesWorld() bool {
	return s.exclusive || slices.ContainsFunc(s.entries, func(e accessEntry) bool { return e.key.Kind != AccessEvent })
}

// conflictsWith reports whether two systems' declarations conflict, meaning
// their relative order can change what either of them computes, and on which
// keys.
//
// Two systems conflict on a component or resource when one writes it and the
// other reads or writes it. An exclusive system conflicts with every system
// that is exclusive or declares a component or a resource; keys is then nil.
//
// Events never conflict. An event is visible only in the tick after the one
// that emitted it (see [EventBus]), so the order of an emitter and a consumer
// within a tick changes nothing, and two emitters of one event append to its
// queue in canonical order.
func (s *accessSet) conflictsWith(o *accessSet) (keys []AccessKey, conflict bool) {
	if s.exclusive || o.exclusive {
		return nil, s.touchesWorld() && o.touchesWorld()
	}
	for _, e := range s.entries {
		if e.key.Kind == AccessEvent {
			continue
		}
		i := o.index(e.key)
		if i < 0 {
			continue
		}
		if (e.mode|o.entries[i].mode)&accessWrite != 0 {
			keys = append(keys, e.key)
		}
	}
	return keys, len(keys) > 0
}

// alone reports whether the set makes its system run by itself in a
// parallel batch: it is exclusive, or it declares nothing at all, so
// nothing is known about what it touches.
func (s *accessSet) alone() bool { return s.exclusive || len(s.entries) == 0 }

// overlaps reports whether two systems may not run at the same time: they
// conflict (see conflictsWith), or both emit one event type, whose queue
// takes events in the order the emitters run. It does not allocate.
func (s *accessSet) overlaps(o *accessSet) bool {
	if s.alone() || o.alone() {
		return true
	}
	for _, e := range s.entries {
		i := o.index(e.key)
		if i < 0 {
			continue
		}
		if (e.mode|o.entries[i].mode)&accessWrite != 0 && (e.key.Kind != AccessEvent || e.mode&o.entries[i].mode&accessWrite != 0) {
			return true
		}
	}
	return false
}
