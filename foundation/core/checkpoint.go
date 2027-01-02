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
	world    *World
	version  uint64
	revision uint64 // observer revision at capture
	// captures are by entry of the sorted manifest, nil where a resource
	// has nothing to restore.
	captures []Capture
	// queuedBatch spans index these copies. A restore must not consume the
	// checkpoint, as rollback can replay from the same boundary repeatedly.
	queue []queuedBatch
	cmds  []Command
	pre   []Precondition
}

// Capture is the state of one resource at a checkpoint. Restore puts it
// back, as often as asked.
type Capture interface{ Restore() error }

// restoreFunc is the Capture of a [World.SetCheckpointResource] routine.
type restoreFunc func() error

func (f restoreFunc) Restore() error { return f() }

type resourceCapture struct {
	name  string
	order uint64
	save  func(reuse Capture) (Capture, error)
}

// SetCheckpointResource installs a world resource with a capture routine.
// At a post-flush tick boundary capture must copy mutable data, returning a
// repeatable restore operation. Restores run in registration order.
func (w *World) SetCheckpointResource[T any](v T, capture func() (func() error, error)) {
	if capture == nil {
		panic("core: nil resource capture")
	}
	w.SetCheckpointCapture[T](v, func(Capture) (Capture, error) {
		restore, err := capture()
		if restore == nil {
			return nil, err
		}
		return restoreFunc(restore), err
	})
}

// SetCheckpointCapture is [World.SetCheckpointResource] for a capture that
// can reuse the storage of an earlier one. reuse is nil, or a Capture this
// routine returned for a checkpoint that [World.CheckpointResourcesInto] now
// takes again: nothing restores it any more, and capture may overwrite and
// return it.
func (w *World) SetCheckpointCapture[T any](v T, capture func(reuse Capture) (Capture, error)) {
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

// CheckpointResources captures pending command batches and refuses an
// incomplete manifest. Plain SetResource deliberately invalidates an
// earlier registration for the same key.
func (w *World) CheckpointResources() (*ResourceCheckpoint, error) {
	return w.CheckpointResourcesInto(nil)
}

// CheckpointResourcesInto is [World.CheckpointResources] into the storage of
// c, a checkpoint of this world that is no longer needed, or nil for a new
// one. It returns the checkpoint. Resources registered with
// [World.SetCheckpointCapture] reuse their captures in c, unless the world's
// resources have changed since. On error c can no longer be restored.
func (w *World) CheckpointResourcesInto(c *ResourceCheckpoint) (*ResourceCheckpoint, error) {
	if !w.Alive() {
		return nil, fmt.Errorf("checkpoint: world is no longer live")
	}
	if w.bus.busy {
		return nil, fmt.Errorf("%w: checkpoint during command dispatch", ErrLifecycle)
	}
	entries, err := w.captureOrder()
	if err != nil {
		return nil, err
	}
	if c == nil {
		c = &ResourceCheckpoint{}
	}
	reuse := c.world == w && c.version == w.resourceVersion && len(c.captures) == len(entries)
	if !reuse {
		clear(c.captures)
		c.captures = c.captures[:0]
	}
	c.world, c.version = w, w.resourceVersion
	if n := len(w.bus.queue); n < len(c.queue) {
		clear(c.queue[n:])
	}
	c.revision = w.bus.revision
	c.queue = append(c.queue[:0], w.bus.queue...)
	c.cmds = append(c.cmds[:0], w.bus.cmdBuf...)
	c.pre = append(c.pre[:0], w.bus.preBuf...)
	for i, e := range entries {
		var old Capture
		if reuse {
			old = c.captures[i]
		}
		capture, err := e.save(old)
		if err != nil {
			c.world = nil
			return nil, fmt.Errorf("checkpoint %s: %w", e.name, err)
		}
		if reuse {
			c.captures[i] = capture
		} else {
			c.captures = append(c.captures, capture)
		}
	}
	return c, nil
}

// captureOrder returns the manifest in registration order, or names the
// resources that have none. The order is kept until the resources change.
func (w *World) captureOrder() ([]resourceCapture, error) {
	if w.captures != nil && w.capturesVersion == w.resourceVersion {
		return w.captures, nil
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
	w.captures, w.capturesVersion = entries, w.resourceVersion
	return entries, nil
}

// RestoreResources rejects a checkpoint after resource replacement.
// If a capture fails, resources can be partially restored. Queued commands
// and jobs from that attempt are invalidated before returning the error.
// Queued preconditions on revisions beyond the checkpoint follow the
// same number of subsequent successful writes. If the rebased revision
// cannot fit in uint64 the restore fails before changing the world.
func (w *World) RestoreResources(c *ResourceCheckpoint) error {
	if c == nil || c.world != w || !w.Alive() || c.version != w.resourceVersion {
		return fmt.Errorf("checkpoint: world or resources changed")
	}
	if w.bus.busy {
		return fmt.Errorf("%w: restore during command dispatch", ErrLifecycle)
	}
	// Queued preconditions on future writes refer to their distance
	// from this boundary. A rewind keeps the observer counter monotonic.
	// Check representability before invalidating the live epoch.
	delta := w.bus.revision - c.revision
	if delta != 0 {
		for _, p := range c.pre {
			if p.Revision > c.revision && p.Revision > ^uint64(0)-delta {
				return fmt.Errorf("checkpoint: future command revision would overflow")
			}
		}
	}
	// Invalidate queued work before restoring jobs bound to this epoch.
	w.Restarted()
	// Keep the ID allocator and observer revisions monotonic across rewinds.
	w.bus.queue = append(w.bus.queue, c.queue...)
	w.bus.cmdBuf = append(w.bus.cmdBuf, c.cmds...)
	w.bus.preBuf = append(w.bus.preBuf, c.pre...)
	// Rebase the working copy only. Observed revisions at the boundary
	// remain literal and the checkpoint may be replayed again.
	if delta != 0 {
		for i, p := range w.bus.preBuf {
			if p.Revision > c.revision {
				w.bus.preBuf[i].Revision += delta
			}
		}
	}
	for _, capture := range c.captures {
		if capture == nil {
			continue
		}
		if err := capture.Restore(); err != nil {
			w.Restarted()
			return err
		}
	}
	return nil
}
