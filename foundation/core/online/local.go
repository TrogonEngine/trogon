package online

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/trogonengine/trogon/foundation/core/saves"
)

// Local is a [SaveCloud] and an [AchievementService] in a folder. It needs no
// network, so a game can be built and tested without a store. SetOffline and
// SetDelay show how the game copes with a bad connection.
type Local struct {
	account string
	saves   *saves.Store
	players *saves.Store // achievements

	mu      sync.Mutex
	offline bool
	delay   time.Duration
}

// OpenLocal opens the service in dir with account signed in, "player" for
// example. One process at a time can open it.
func OpenLocal(dir, account string) (*Local, error) {
	if account == "" || strings.Trim(account, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" {
		return nil, fmt.Errorf("online: invalid account %q: use a-z, 0-9 and -", account)
	}
	dir = filepath.Join(dir, account)
	// The cloud keeps saves of any version of the game.
	store, err := saves.Open(saves.Config{Dir: filepath.Join(dir, "saves"), Schema: math.MaxInt})
	if err != nil {
		return nil, err
	}
	players, err := saves.Open(saves.Config{Dir: filepath.Join(dir, "achievements")})
	if err != nil {
		return nil, errors.Join(err, store.Close())
	}
	return &Local{account: account, saves: store, players: players}, nil
}

// Close closes the folder.
func (l *Local) Close() error { return errors.Join(l.saves.Close(), l.players.Close()) }

// SetOffline makes every call fail with [ErrOffline], or work again.
func (l *Local) SetOffline(offline bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.offline = offline
}

// SetDelay makes every call take at least d.
func (l *Local) SetDelay(d time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.delay = d
}

// begin waits and then takes the lock for one call.
func (l *Local) begin(ctx context.Context) error {
	l.mu.Lock()
	delay := l.delay
	l.mu.Unlock()
	if delay > 0 {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	l.mu.Lock()
	if l.offline {
		l.mu.Unlock()
		return ErrOffline
	}
	return nil
}

// Account implements [SaveCloud] and [AchievementService].
func (l *Local) Account() string { return l.account }

// List implements [SaveCloud].
func (l *Local) List(ctx context.Context) ([]CloudSave, error) {
	if err := l.begin(ctx); err != nil {
		return nil, err
	}
	defer l.mu.Unlock()
	infos, err := l.saves.List()
	var list []CloudSave
	for _, i := range infos {
		if i.Err != nil {
			return nil, i.Err
		}
		list = append(list, CloudSave{i.Slot, i.Revision})
	}
	return list, err
}

// Download implements [SaveCloud].
func (l *Local) Download(ctx context.Context, slot string) ([]byte, error) {
	if err := l.begin(ctx); err != nil {
		return nil, err
	}
	defer l.mu.Unlock()
	data, _, err := l.saves.Export(slot)
	return data, err
}

// Upload implements [SaveCloud].
func (l *Local) Upload(ctx context.Context, slot, _ string, data []byte, replaces string) error {
	if err := l.begin(ctx); err != nil {
		return err
	}
	defer l.mu.Unlock()
	_, err := l.saves.Import(slot, data, replaces)
	return err
}

// Delete implements [SaveCloud].
func (l *Local) Delete(ctx context.Context, slot, revision string) error {
	if err := l.begin(ctx); err != nil {
		return err
	}
	defer l.mu.Unlock()
	if _, info, err := l.saves.Export(slot); err != nil || info.Revision != revision {
		return errors.Join(saves.ErrChanged, err)
	}
	return l.saves.Delete(slot)
}

// Report implements [AchievementService].
func (l *Local) Report(ctx context.Context, changed []Progress) ([]Progress, error) {
	if err := l.begin(ctx); err != nil {
		return nil, err
	}
	defer l.mu.Unlock()
	known := map[string]Progress{}
	if err := loadJSON(l.players, progressSlot, &known); err != nil {
		return nil, err
	}
	for _, p := range changed {
		k := known[p.ID]
		p.Value = max(p.Value, k.Value)
		if !k.Unlocked.IsZero() {
			p.Unlocked = k.Unlocked
		}
		known[p.ID] = p
	}
	if len(changed) > 0 {
		if err := saveJSON(l.players, progressSlot, known); err != nil {
			return nil, err
		}
	}
	var list []Progress
	for _, id := range slices.Sorted(maps.Keys(known)) {
		list = append(list, known[id])
	}
	return list, nil
}
