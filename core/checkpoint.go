package core

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// ResourceCheckpoint belongs to one live world. It is reusable and contains
// no clock or app input. The caller owns the tick boundary and clock rewind.
type ResourceCheckpoint struct {
	world   *World
	version uint64
	restore []func() error
}

type resourceCapture struct {
	name  string
	order uint64
	save  func() (func() error, error)
}

// SetCheckpointResource installs a world resource with a capture routine.
// At a post-flush tick boundary capture must copy mutable data, returning a
// repeatable restore operation. Restores run in registration order.
func (w *World) SetCheckpointResource[T any](v T, capture func() (func() error, error)) {
	if capture == nil {
		panic("core: nil resource capture")
	}
	w.SetResource[T](v)
	if w.manifest == nil {
		w.manifest = make(map[any]resourceCapture)
	}
	w.manifest[resourceKey[T]{}] = resourceCapture{name: typeName[T](), order: w.resourceVersion, save: capture}
}

// SetDerivedResource declares a resource with no independent simulation
// state, such as a second interface to an already captured resource.
func (w *World) SetDerivedResource[T any](v T) {
	w.SetCheckpointResource[T](v, func() (func() error, error) { return nil, nil })
}

// CheckpointResources refuses an incomplete manifest. Plain SetResource
// deliberately invalidates an earlier registration for the same key.
func (w *World) CheckpointResources() (*ResourceCheckpoint, error) {
	if !w.Alive() {
		return nil, fmt.Errorf("checkpoint: world is no longer live")
	}
	var missing []string
	entries := make([]resourceCapture, 0, len(w.resources))
	for k := range w.resources {
		e, ok := w.manifest[k]
		if !ok {
			missing = append(missing, fmt.Sprintf("%T", k))
			continue
		}
		entries = append(entries, e)
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		return nil, fmt.Errorf("checkpoint: undeclared resources: %s", strings.Join(missing, ", "))
	}
	slices.SortFunc(entries, func(a, b resourceCapture) int { return cmp.Compare(a.order, b.order) })
	c := &ResourceCheckpoint{world: w, version: w.resourceVersion}
	for _, e := range entries {
		restore, err := e.save()
		if err != nil {
			return nil, fmt.Errorf("checkpoint %s: %w", e.name, err)
		}
		if restore != nil {
			c.restore = append(c.restore, restore)
		}
	}
	return c, nil
}

// RestoreResources rejects a checkpoint after resource replacement.
func (w *World) RestoreResources(c *ResourceCheckpoint) error {
	if c == nil || c.world != w || !w.Alive() || c.version != w.resourceVersion {
		return fmt.Errorf("checkpoint: world or resources changed")
	}
	// Invalidate queued work before restoring jobs bound to this epoch.
	w.Restarted()
	for _, restore := range c.restore {
		if err := restore(); err != nil {
			return err
		}
	}
	return nil
}
