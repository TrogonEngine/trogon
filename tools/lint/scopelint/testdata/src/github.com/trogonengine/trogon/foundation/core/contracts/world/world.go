package world

// Store is one world's entity storage.
//
//god3:world
type Store interface{ Len() int }

// View reads one component of a world.
//
//god3:world
type View[T any] struct{ s Store }

// Types is the app's component registry, shared by every world.
type Types struct{ names []string }
