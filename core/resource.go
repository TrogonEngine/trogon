package core

import "fmt"

// resourceKey[T] is the registry key for resources of type T. Distinct type
// arguments give distinct, comparable zero-size keys, so the registry needs
// no reflection: the type itself is the key.
type resourceKey[T any] struct{}

// SetResource stores v as the App's resource of type T, replacing any
// previous value of that type. The type argument is usually inferred:
//
//	app.SetResource(&Renderer{...})          // stored under *Renderer
//	app.SetResource[gfx.Device](dev)         // stored under the interface type
//
// Types are matched exactly: a named type and its underlying type, or T and
// *T, are different resources.
//
// The registry is not synchronized. Mutate it only on the goroutine that
// drives the App (normally from Build or Init); concurrent reads with no
// concurrent writes are safe.
func (a *App) SetResource[T any](v T) {
	if a.resources == nil {
		a.resources = make(map[any]any)
	}
	a.resources[resourceKey[T]{}] = v
}

// Resource returns the App's resource of type T and whether one is set. A
// resource explicitly set to a nil value is reported as present.
func (a *App) Resource[T any]() (T, bool) {
	v, ok := a.resources[resourceKey[T]{}]
	if !ok {
		var zero T
		return zero, false
	}
	t, _ := v.(T) // cannot fail except for a nil interface value, which yields the zero T
	return t, true
}

// MustResource returns the App's resource of type T. It panics if none is
// set: a plugin that Requires the capability providing T may rely on it from
// Init onwards, so a missing resource there is a programmer error.
func (a *App) MustResource[T any]() T {
	v, ok := a.Resource[T]()
	if !ok {
		panic(fmt.Sprintf("core: no resource of type %s", typeName[T]()))
	}
	return v
}

// HasResource reports whether a resource of type T is set.
func (a *App) HasResource[T any]() bool {
	_, ok := a.resources[resourceKey[T]{}]
	return ok
}

// RemoveResource deletes the App's resource of type T and reports whether one
// was set.
func (a *App) RemoveResource[T any]() bool {
	_, ok := a.resources[resourceKey[T]{}]
	delete(a.resources, resourceKey[T]{})
	return ok
}

// typeName returns T's name for messages. Formatting a typed nil pointer
// works for interface types too, where a zero T would print as <nil>.
func typeName[T any]() string {
	return fmt.Sprintf("%T", (*T)(nil))[1:]
}
