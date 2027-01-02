package life

import (
	"errors"
	"slices"
)

// AbandonItem relinquishes ownership of a settled item, revokes outstanding
// permissions and lets the first collector claim it. Journal references,
// including completed requests retained for cooldown, protect the instance.
func (t *Town) AbandonItem(owner, id string) error {
	if !t.opts.PersistentDrops {
		return ErrDisabled
	}
	it := t.item(id)
	if it == nil || owner == "" || it.Owner != owner || it.Holder != "" || it.Protected || t.Airborne(id) {
		return errors.New("life: cannot abandon item")
	}
	for _, job := range t.data.Jobs {
		if job.ItemID == id {
			return errors.New("life: item referenced by errand")
		}
	}
	if t.cleanupSeconds != 0 {
		deadline := t.data.Second + uint64(t.cleanupSeconds)
		if deadline <= t.data.Second {
			return errors.New("life: cleanup deadline overflows")
		}
		it.CleanupAt = deadline
		t.objects.schedule(deadline)
	}
	if list := t.objects.byOwner[owner]; len(list) != 0 {
		i := slices.Index(list, t.objects.byID[id])
		t.objects.byOwner[owner] = slices.Delete(list, i, i+1)
	}
	it.Owner, it.PickupBy, it.Abandoned = "", "", true
	t.markItem(id)
	return nil
}

func (idx *objectIndex) schedule(deadline uint64) {
	if deadline != 0 && (idx.nextCleanup == 0 || deadline < idx.nextCleanup) {
		idx.nextCleanup = deadline
	}
}

// A claim can cancel the earliest timer. Recompute on its original deadline
// instead of scanning the population on every pickup or fixed update.
func (t *Town) cleanup(end uint64) {
	if due := t.objects.nextCleanup; due == 0 || due > end {
		return
	}
	t.objects.nextCleanup = 0
	items := t.data.Objects
	live := slices.DeleteFunc(items, func(it Item) bool {
		if it.CleanupAt != 0 && it.CleanupAt <= end {
			return true
		}
		t.objects.schedule(it.CleanupAt)
		return false
	})
	if len(live) == len(items) {
		return
	}
	if len(live) == 0 {
		live = nil
	}
	t.data.Objects = live
	t.objects = objectIndex{}
	for i := range live {
		t.indexObject(i)
	}
	// Reconcile visible roots by ID and rebuild the admission queue before
	// the next projection can read any stale physical slot indices.
	t.itemsDirty = true
}
