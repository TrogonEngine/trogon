package scripting

import (
	"errors"
	"maps"
	"slices"

	"github.com/trogonengine/trogon/foundation/core"
)

// StateDigest covers the program, private variables and paused state of each binding.
func (b *Bindings) StateDigest() uint64 {
	h := core.NewStateHasher(0)
	b.hash(&h)
	return h.Sum64()
}

func copyInstances(items []binding) []binding {
	out := slices.Clone(items)
	for i, item := range items {
		e := item.instance
		out[i].instance = &Entity{script: e.script, state: maps.Clone(e.state), fields: make(Values, 4)}
	}
	return out
}

// Checkpoint wraps a manual host's world restore with the private state of
// its scripts. Validate the program identities before touching the world.
// Rebind by stable ID afterwards, without running lifecycle handlers.
func (b *Bindings) Checkpoint(restoreWorld func() error) func() error {
	saved := copyInstances(b.items)
	return func() error {
		if b.store == nil || !slices.EqualFunc(b.items, saved, func(a, c binding) bool {
			return a.id == c.id && a.instance.script == c.instance.script
		}) {
			return errors.New("scripts changed since checkpoint")
		}
		if err := restoreWorld(); err != nil {
			return err
		}
		return b.restore(saved)
	}
}

// SceneCheckpoint restores scripts into a recreated scene, using the
// original immutable programs even after the previous world has closed.
func (b *Bindings) SceneCheckpoint() func(*Bindings) error {
	saved := copyInstances(b.items)
	return func(dst *Bindings) error { return dst.restore(saved) }
}

// The scheduled plugin registers after the store, so its saved bindings
// can directly follow the entities restored by the world.
func (b *Bindings) capture() (func() error, error) {
	saved := copyInstances(b.items)
	return func() error { return b.restore(saved) }, nil
}

func (b *Bindings) restore(saved []binding) error {
	items := copyInstances(saved)
	for i, item := range items {
		h, ok := b.store.Lookup(item.id)
		if !ok || b.position(h) == nil {
			return errors.New("checkpoint missing scripted entity")
		}
		items[i].handle = h
	}
	b.items = items
	return nil
}
