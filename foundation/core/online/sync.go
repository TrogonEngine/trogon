package online

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/saves"
)

// stateFile is in the folder of the saves. Without it, saves that differ are
// conflicts, so losing it loses no save.
const stateFile = "cloud.json"

// synced is what the last sync of a slot left on both sides.
type synced struct {
	Revision string `json:"revision,omitzero"`
	// Sent is an upload without an answer. The cloud may have it.
	Sent    string `json:"sent,omitzero"`
	Deleted bool   `json:"deleted,omitzero"` // here, by the player
}

// Syncer keeps the saves of a store and their copies in a cloud alike. It
// never replaces or deletes a save that the other side has not seen.
type Syncer struct {
	store *saves.Store
	cloud SaveCloud
	run   sync.Mutex // held by one sync or answer at a time

	mu    sync.Mutex
	state map[string]map[string]synced // by account and slot
}

// Conflict is a slot that changed on both sides since the last sync, or
// whose save is damaged on one. Neither side is touched until the game calls
// [Syncer.KeepLocal], [Syncer.KeepCloud] or [Syncer.KeepBoth].
type Conflict struct {
	Slot         string
	Local, Cloud saves.Info // Err is set on one that cannot be loaded

	account, revision string
	data              []byte
}

// SlotError is a slot that could not be synced.
type SlotError struct {
	Slot string
	Err  error
}

// Report is what a sync did, by slot.
type Report struct {
	Uploaded, Downloaded []string
	Deleted              []string // in the cloud, after Syncer.Delete here
	// Gone lists saves deleted in the cloud, by another computer for
	// example. They stay here and are not uploaded until they change.
	Gone      []string
	Conflicts []Conflict
	Failed    []SlotError // tried again by the next sync
}

// NewSyncer returns a syncer for the saves in store.
func NewSyncer(store *saves.Store, cloud SaveCloud) (*Syncer, error) {
	s := &Syncer{store: store, cloud: cloud, state: map[string]map[string]synced{}}
	data, err := os.ReadFile(s.file())
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("online: %w", err)
	}
	if json.Unmarshal(data, &s.state) != nil || s.state == nil {
		s.state = map[string]map[string]synced{}
	}
	return s, nil
}

func (s *Syncer) file() string { return filepath.Join(s.store.Dir(), stateFile) }

func (s *Syncer) get(account, slot string) synced {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state[account][slot]
}

// change updates the record of a slot and writes it to the disk. If that
// fails, nothing has changed, so that trying again writes it.
func (s *Syncer) change(account, slot string, f func(*synced)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.changeLocked(account, slot, f)
}

func (s *Syncer) changeLocked(account, slot string, f func(*synced)) error {
	old := s.state[account][slot]
	v := old
	if f(&v); v == old {
		return nil
	}
	if s.state[account] == nil {
		s.state[account] = map[string]synced{}
	}
	set := func(v synced) {
		s.state[account][slot] = v
		if v == (synced{}) {
			delete(s.state[account], slot)
		}
	}
	set(v)
	data, err := json.Marshal(s.state)
	if err == nil {
		err = core.WriteFileAtomic(s.file(), data)
	}
	if err != nil {
		set(old)
		return fmt.Errorf("online: %w", err)
	}
	return nil
}

func (s *Syncer) setRevision(account, slot, revision string) error {
	return s.change(account, slot, func(v *synced) { v.Revision, v.Sent = revision, "" })
}

// Sync brings both sides up to date. It returns early, with what it did so
// far, when the service is offline or ctx ends. What is left is done by the
// next sync.
func (s *Syncer) Sync(ctx context.Context) (Report, error) {
	s.run.Lock()
	defer s.run.Unlock()
	var r Report
	account := s.cloud.Account()
	if account == "" {
		return r, fmt.Errorf("%w: nobody is signed in", ErrOffline)
	}
	remote, err := s.cloud.List(ctx)
	if err != nil {
		return r, fmt.Errorf("list the cloud's saves: %w", err)
	}
	local, err := s.store.List()
	if err != nil {
		return r, err
	}
	there, here := map[string]string{}, map[string]saves.Info{}
	var slots []string
	for _, c := range remote {
		there[c.Slot] = c.Revision
		slots = append(slots, c.Slot)
	}
	for _, i := range local {
		here[i.Slot] = i
		slots = append(slots, i.Slot)
	}
	s.mu.Lock()
	for slot := range s.state[account] {
		slots = append(slots, slot)
	}
	s.mu.Unlock()
	slices.Sort(slots)
	for _, slot := range slices.Compact(slots) {
		if err := ctx.Err(); err != nil {
			return r, err
		}
		info, ok := here[slot]
		err := s.slot(ctx, &r, account, slot, info, ok, there[slot])
		if err == nil {
			continue
		}
		if ctx.Err() != nil || errors.Is(err, ErrOffline) {
			return r, fmt.Errorf("slot %s: %w", slot, err)
		}
		r.Failed = append(r.Failed, SlotError{slot, err})
	}
	return r, nil
}

// slot syncs one slot. remote is the cloud's revision or "".
func (s *Syncer) slot(ctx context.Context, r *Report, account, slot string, info saves.Info, here bool, remote string) error {
	last := s.get(account, slot)
	if last.Sent != "" && last.Sent == remote {
		// The upload arrived and only its answer was lost.
		if err := s.setRevision(account, slot, remote); err != nil {
			return err
		}
		last.Revision = remote
	}
	if here && last.Deleted {
		// The player has made a new save since, or has deleted this one after
		// the sync listed it.
		err := s.change(account, slot, func(v *synced) {
			_, _, err := s.store.Export(slot)
			here = !errors.Is(err, saves.ErrMissing)
			v.Deleted = !here
		})
		if err != nil {
			return err
		}
		if !here {
			info = saves.Info{}
		}
	}
	switch {
	case here && errors.Is(info.Err, saves.ErrDamaged):
		if remote == "" {
			return info.Err
		}
		return s.conflict(ctx, r, account, info, remote)
	case here && info.Revision == "":
		return info.Err // the file cannot be opened
	case info.Revision == remote:
		if remote == "" {
			return s.change(account, slot, func(v *synced) { *v = synced{} })
		}
		return s.setRevision(account, slot, remote)
	case remote == "" && info.Revision == last.Revision:
		r.Gone = append(r.Gone, slot)
		return nil
	case !here && last.Deleted && remote == last.Revision:
		if err := s.cloud.Delete(ctx, slot, remote); err != nil {
			return err
		}
		r.Deleted = append(r.Deleted, slot)
		return s.change(account, slot, func(v *synced) { *v = synced{} })
	case here && (remote == "" || remote == last.Revision):
		revision, err := s.upload(ctx, account, slot, remote)
		if damage := s.damage(slot, err); damage != nil && remote != "" {
			info.Err = damage
			return s.conflict(ctx, r, account, info, remote)
		}
		if err != nil {
			return err
		}
		r.Uploaded = append(r.Uploaded, slot)
		return s.setRevision(account, slot, revision)
	case !here || info.Revision == last.Revision:
		data, err := s.cloud.Download(ctx, slot)
		if err != nil {
			return err
		}
		// The game may have saved during the download. That is a conflict,
		// which the next sync finds.
		got, err := s.store.Import(slot, data, info.Revision)
		damage := s.damage(slot, err)
		if damage != nil || errors.Is(err, saves.ErrDamaged) {
			info.Slot, info.Err = slot, cmp.Or(damage, info.Err)
			return s.conflictWith(r, account, info, remote, data)
		}
		if err != nil {
			return err
		}
		r.Downloaded = append(r.Downloaded, slot)
		return s.change(account, slot, func(v *synced) { *v = synced{Revision: got.Revision} })
	default:
		return s.conflict(ctx, r, account, info, remote)
	}
}

// damage says whether err came from a payload here that is damaged, which a
// listing does not notice.
func (s *Syncer) damage(slot string, err error) error {
	if errors.Is(err, saves.ErrDamaged) || errors.Is(err, saves.ErrChanged) {
		if _, _, err := s.store.Export(slot); errors.Is(err, saves.ErrDamaged) {
			return err
		}
	}
	return nil
}

// upload sends the save of a slot. The caller records the revision after it.
func (s *Syncer) upload(ctx context.Context, account, slot, replaces string) (revision string, err error) {
	data, info, err := s.store.Export(slot)
	if err != nil {
		return "", err
	}
	// Written down first, as the answer may be lost.
	if err := s.change(account, slot, func(v *synced) { v.Sent = info.Revision }); err != nil {
		return "", err
	}
	return info.Revision, s.cloud.Upload(ctx, slot, info.Revision, data, replaces)
}

func (s *Syncer) conflict(ctx context.Context, r *Report, account string, info saves.Info, remote string) error {
	data, err := s.cloud.Download(ctx, info.Slot)
	if err != nil {
		return err
	}
	return s.conflictWith(r, account, info, remote, data)
}

func (s *Syncer) conflictWith(r *Report, account string, info saves.Info, remote string, data []byte) error {
	cloud, err := s.store.Inspect(data)
	cloud.Slot, cloud.Err = info.Slot, cmp.Or(err, cloud.Err)
	r.Conflicts = append(r.Conflicts, Conflict{info.Slot, info, cloud, account, remote, data})
	return nil
}

// Delete deletes a save here now and in the cloud with the next sync, unless
// the cloud's save has changed by then: that one comes back. It needs no
// connection. After a plain [saves.Store.Delete] the cloud's save comes back.
func (s *Syncer) Delete(slot string) error {
	account := s.cloud.Account()
	// A sync that sees the mark must not find the save still there.
	s.mu.Lock()
	defer s.mu.Unlock()
	if account != "" && s.state[account][slot] != (synced{}) {
		if err := s.changeLocked(account, slot, func(v *synced) { v.Deleted = true }); err != nil {
			return err
		}
	}
	return s.store.Delete(slot)
}

func (s *Syncer) answer(c Conflict) error {
	s.run.Lock()
	if s.cloud.Account() != c.account {
		s.run.Unlock()
		return fmt.Errorf("slot %s: %w: another account is signed in", c.Slot, saves.ErrChanged)
	}
	return nil
}

// KeepCloud answers a conflict with the cloud's save. The local one becomes
// the slot's backup. It needs no connection.
func (s *Syncer) KeepCloud(c Conflict) error {
	if err := s.answer(c); err != nil {
		return err
	}
	defer s.run.Unlock()
	info, err := s.store.Import(c.Slot, c.data, saves.Any)
	if err != nil {
		return err
	}
	return s.setRevision(c.account, c.Slot, info.Revision)
}

// KeepLocal answers a conflict with the save here, also if the game has saved
// again since. The cloud's becomes the slot's backup.
func (s *Syncer) KeepLocal(ctx context.Context, c Conflict) error {
	if err := s.answer(c); err != nil {
		return err
	}
	defer s.run.Unlock()
	return s.keepLocal(ctx, c, func() error {
		if errors.Is(c.Cloud.Err, saves.ErrDamaged) {
			return nil
		}
		return s.store.ImportBackup(c.Slot, c.data)
	})
}

// KeepBoth answers a conflict by putting the cloud's save into the empty slot
// other. The save here stays where it is.
func (s *Syncer) KeepBoth(ctx context.Context, c Conflict, other string) error {
	if err := s.answer(c); err != nil {
		return err
	}
	defer s.run.Unlock()
	return s.keepLocal(ctx, c, func() error {
		// Going on after a lost connection finds the copy already there.
		if _, info, err := s.store.Export(other); err == nil && info.Revision == c.Cloud.Revision {
			return nil
		}
		_, err := s.store.Import(other, c.data, "")
		return err
	})
}

// keepLocal uploads the local save once keep has put the cloud's away.
func (s *Syncer) keepLocal(ctx context.Context, c Conflict, keep func() error) error {
	if _, _, err := s.store.Export(c.Slot); err != nil {
		return err
	}
	if err := keep(); err != nil {
		return err
	}
	revision, err := s.upload(ctx, c.account, c.Slot, c.revision)
	if err != nil {
		return err
	}
	return s.setRevision(c.account, c.Slot, revision)
}
