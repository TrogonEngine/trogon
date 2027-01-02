package online

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/trogonengine/trogon/foundation/core/saves"
)

// Definition describes an achievement. Games keep them as JSON data.
type Definition struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitzero"`
	// Goal is the value that unlocks it. Zero means 1.
	Goal int64 `json:"goal,omitzero"`
	// Hidden asks the game not to show it before it is unlocked.
	Hidden bool `json:"hidden,omitzero"`
}

// ParseDefinitions reads a JSON list of definitions.
func ParseDefinitions(data []byte) ([]Definition, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	var defs []Definition
	if err := d.Decode(&defs); err != nil {
		return nil, fmt.Errorf("achievements: %w", err)
	}
	if d.More() {
		return nil, errors.New("achievements: more than one JSON value")
	}
	_, err := index(defs)
	return defs, err
}

func index(defs []Definition) (map[string]int, error) {
	m := make(map[string]int, len(defs))
	for i, d := range defs {
		if _, ok := m[d.ID]; ok || d.ID == "" || d.Name == "" || d.Goal < 0 {
			return nil, fmt.Errorf("achievement %d (%q): it needs an ID of its own, a name and a goal of at least 0", i+1, d.ID)
		}
		m[d.ID] = i
	}
	return m, nil
}

// Achievement is a definition and how far the player is.
type Achievement struct {
	Definition
	Value    int64     // at most Goal
	Unlocked time.Time // zero until unlocked
}

type record struct {
	Value    int64     `json:"value"`
	Unlocked time.Time `json:"unlocked,omitzero"`
}

// Achievements holds the player's progress. It counts across all saves of
// the game. Progress only grows and unlocking happens once, so a tick that
// is simulated twice does no harm with [Achievements.Reach]. Its methods are
// safe for concurrent use. All but Flush, Send and Close only touch memory.
type Achievements struct {
	defs  []Definition
	index map[string]int
	store *saves.Store
	now   func() time.Time
	disk  sync.Mutex // held while writing

	mu      sync.Mutex
	list    map[string]record // also of definitions this version lacks
	account string
	sent    map[string]record // what the service of account knows
	fresh   []string          // unlocked and not yet taken by Next
	changed bool
}

type achievementFile struct {
	Progress map[string]record `json:"progress"`
	Account  string            `json:"account,omitzero"`
	Sent     map[string]record `json:"sent,omitzero"`
}

const progressSlot = "progress"

// OpenAchievements reads the player's progress from dir, a folder of its own.
// now is the clock, or nil for time.Now. If the file is damaged it goes on
// with the backup, or from nothing.
func OpenAchievements(dir string, defs []Definition, now func() time.Time) (*Achievements, error) {
	idx, err := index(defs)
	if err != nil {
		return nil, err
	}
	if now == nil {
		now = time.Now
	}
	a := &Achievements{defs: append([]Definition(nil), defs...), index: idx, now: now}
	for i := range a.defs {
		a.defs[i].Goal = max(a.defs[i].Goal, 1)
	}
	if a.store, err = saves.Open(saves.Config{Dir: dir, Now: now}); err != nil {
		return nil, err
	}
	var f achievementFile
	if err := loadJSON(a.store, progressSlot, &f); err != nil {
		return nil, errors.Join(fmt.Errorf("achievements: %w", err), a.store.Close())
	}
	a.list, a.account, a.sent = f.Progress, f.Account, f.Sent
	if a.list == nil {
		a.list = map[string]record{}
	}
	if a.sent == nil {
		a.sent = map[string]record{}
	}
	for _, d := range a.defs { // a goal may be lower than it was
		a.raise(d, a.list[d.ID].Value)
	}
	return a, nil
}

// loadJSON reads a slot into v and leaves v alone if there is no good save.
func loadJSON(s *saves.Store, slot string, v any) error {
	save, err := s.Load(slot)
	if errors.Is(err, saves.ErrDamaged) {
		save, err = s.LoadBackup(slot)
	}
	if errors.Is(err, saves.ErrMissing) || errors.Is(err, saves.ErrDamaged) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(save.Payload, v)
}

func saveJSON(s *saves.Store, slot string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = s.Save(slot, saves.Meta{}, data)
	return err
}

func (a *Achievements) definition(id string) (Definition, error) {
	i, ok := a.index[id]
	if !ok {
		return Definition{}, fmt.Errorf("achievements: there is no %q", id)
	}
	return a.defs[i], nil
}

// raise sets progress to value if that is more. a.mu is held.
func (a *Achievements) raise(d Definition, value int64) {
	old := a.list[d.ID]
	r := old
	r.Value = max(r.Value, min(value, d.Goal))
	if r.Value >= d.Goal && r.Unlocked.IsZero() {
		r.Unlocked = a.now().UTC()
		a.fresh = append(a.fresh, d.ID)
	}
	if r != old {
		a.list[d.ID] = r
		a.changed = true
	}
}

// Reach raises the progress of an achievement to value and unlocks it at its
// goal. A lower value than before changes nothing.
func (a *Achievements) Reach(id string, value int64) error {
	d, err := a.definition(id)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.raise(d, value)
	return nil
}

// Unlock reaches the goal of an achievement.
func (a *Achievements) Unlock(id string) error { return a.Reach(id, math.MaxInt64) }

// Add adds n, at least 0, to the progress. Unlike Reach it counts a tick that
// is simulated twice double.
func (a *Achievements) Add(id string, n int64) error {
	d, err := a.definition(id)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	value := min(a.list[id].Value, d.Goal)
	a.raise(d, value+min(max(n, 0), d.Goal-value))
	return nil
}

func (a *Achievements) at(i int) Achievement {
	d := a.defs[i]
	r := a.list[d.ID]
	v := min(r.Value, d.Goal)
	if !r.Unlocked.IsZero() {
		v = d.Goal
	}
	return Achievement{d, v, r.Unlocked}
}

// All returns every achievement in the order of the definitions.
func (a *Achievements) All() []Achievement {
	a.mu.Lock()
	defer a.mu.Unlock()
	all := make([]Achievement, len(a.defs))
	for i := range all {
		all[i] = a.at(i)
	}
	return all
}

// Next returns an achievement unlocked since the last calls, for a message to
// the player. Each is returned once.
func (a *Achievements) Next() (Achievement, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.fresh) == 0 {
		return Achievement{}, false
	}
	id := a.fresh[0]
	a.fresh = a.fresh[1:]
	return a.at(a.index[id]), true
}

// Pending reports whether there is progress the service has not got.
func (a *Achievements) Pending() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.unsent()) > 0
}

func (a *Achievements) unsent() []Progress {
	var list []Progress
	for _, d := range a.defs {
		r, sent := a.list[d.ID], a.sent[d.ID]
		if r.Value > sent.Value || !r.Unlocked.IsZero() && sent.Unlocked.IsZero() {
			list = append(list, Progress{d.ID, r.Value, d.Goal, r.Unlocked})
		}
	}
	return list
}

// Flush writes changes to the disk.
func (a *Achievements) Flush() error {
	a.disk.Lock()
	defer a.disk.Unlock()
	a.mu.Lock()
	if !a.changed {
		a.mu.Unlock()
		return nil
	}
	f := achievementFile{maps.Clone(a.list), a.account, maps.Clone(a.sent)}
	a.changed = false
	a.mu.Unlock()
	err := saveJSON(a.store, progressSlot, f)
	if err != nil {
		a.mu.Lock()
		a.changed = true
		a.mu.Unlock()
		return fmt.Errorf("achievements: %w", err)
	}
	return nil
}

func (a *Achievements) dirty() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.changed
}

// Send reports progress to the service and takes over what the player reached
// on another computer, which Next does not return. An achievement that is at its
// goal there and not unlocked, such as one whose statistic grew in another way,
// is unlocked here, and the next Send reports it. The same goes for one that is
// unlocked here and still locked there. On an error everything stays
// queued that the service did not take.
func (a *Achievements) Send(ctx context.Context, service AchievementService) error {
	account := service.Account()
	if account == "" {
		return fmt.Errorf("%w: nobody is signed in", ErrOffline)
	}
	a.mu.Lock()
	if a.account != account {
		a.account, a.sent, a.changed = account, map[string]record{}, true
	}
	list := a.unsent()
	a.mu.Unlock()

	known, failed := service.Report(ctx, list)
	if failed != nil && len(known) == 0 {
		return failed
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, p := range list {
		if failed != nil && !slices.ContainsFunc(known, func(k Progress) bool { return k.ID == p.ID }) {
			continue
		}
		a.sent[p.ID] = record{p.Value, p.Unlocked}
	}
	for _, p := range known {
		d, err := a.definition(p.ID)
		if err != nil {
			continue // of another version of the game
		}
		r := a.list[p.ID]
		r.Value = max(r.Value, min(p.Value, d.Goal))
		if r.Unlocked.IsZero() {
			r.Unlocked = p.Unlocked
		}
		if !r.Unlocked.IsZero() {
			r.Value = d.Goal
		}
		if r != (record{}) {
			a.list[p.ID] = r
			a.raise(d, r.Value)
		}
		// What the service says about unlocking counts, not what it was sent:
		// it may have dropped an ID that it did not know then, or been reset.
		s := record{max(a.sent[p.ID].Value, p.Value), p.Unlocked}
		if s != (record{}) {
			a.sent[p.ID] = s
		}
	}
	a.changed = a.changed || len(list)+len(known) > 0
	return failed
}

// Close writes changes and closes the folder.
func (a *Achievements) Close() error { return errors.Join(a.Flush(), a.store.Close()) }
