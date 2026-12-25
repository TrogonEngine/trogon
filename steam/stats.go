package steam

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"time"

	"github.com/trogonengine/trogon/core/online"
	"github.com/trogonengine/trogon/steam/internal/steamlib"
)

// answerTime limits a call of the online plugin, which has no limit itself.
const answerTime = 20 * time.Second

// Stat returns a statistic of the type INT. ok is false if the app has none
// of the name.
func (c *Client) Stat(name string) (value int32, ok bool) {
	_ = c.do(func() { ok = c.lib.Call("UserStats.GetStatInt32", name, &value).Bool() })
	return value, ok
}

// SetStat sets a statistic of the type INT. [Client.StoreStats] sends it.
func (c *Client) SetStat(name string, value int32) error {
	return c.ask("UserStats.SetStatInt32", name, value)
}

// StatFloat returns a statistic of the type FLOAT.
func (c *Client) StatFloat(name string) (value float32, ok bool) {
	_ = c.do(func() { ok = c.lib.Call("UserStats.GetStatFloat", name, &value).Bool() })
	return value, ok
}

// SetStatFloat sets a statistic of the type FLOAT.
func (c *Client) SetStatFloat(name string, value float32) error {
	return c.ask("UserStats.SetStatFloat", name, value)
}

// StoreStats sends statistics to Steam and waits for the answer. Call it at
// the end of a round or level, not more often than about once a minute.
func (c *Client) StoreStats(ctx context.Context) error {
	return c.storeStats(ctx, func() error { return nil })
}

// storeStats runs change and stores, in one go.
func (c *Client) storeStats(ctx context.Context, change func() error) error {
	stored, err := expect(ctx, c.Session, steamlib.IDStatsStored, func() error {
		if err := change(); err != nil {
			return err
		}
		if !c.lib.Call("UserStats.StoreStats").Bool() {
			return fmt.Errorf("%w: UserStats.StoreStats", ErrRefused)
		}
		return nil
	}, func(v steamlib.StatsStored) bool { return AppID(v.Game&0xffffff) == c.app })
	if err != nil {
		return err
	}
	return result(stored.Result)
}

// ResetStats sets all statistics back, and the achievements too if wanted. It
// is for tests during development.
func (c *Client) ResetStats(achievements bool) error {
	return c.ask("UserStats.ResetAllStats", achievements)
}

// AchievementName is what an achievement is called in the app's settings.
type AchievementName struct {
	Achievement string // the API name
	// Stat is the API name of a statistic of the type INT with the progress,
	// or "" if Steam only knows whether the achievement is unlocked.
	Stat string
}

// Achievements returns the service for [online.Config]. names has the API
// names in Steam by the ID in the game's definitions. Achievements without an
// entry stay on the computer.
func (c *Client) Achievements(names map[string]AchievementName) online.AchievementService {
	return &achievements{c, maps.Clone(names)}
}

type achievements struct {
	client *Client
	names  map[string]AchievementName
}

// Account implements [online.AchievementService].
func (a *achievements) Account() string { return a.client.account() }

func (c *Client) account() string {
	if id := c.ID(); id != 0 {
		return id.String()
	}
	return ""
}

// Report implements [online.AchievementService].
func (a *achievements) Report(ctx context.Context, changed []online.Progress) ([]online.Progress, error) {
	ctx, cancel := context.WithTimeout(ctx, answerTime)
	defer cancel()
	changed = slices.DeleteFunc(slices.Clone(changed), func(p online.Progress) bool {
		_, ok := a.names[p.ID]
		return !ok
	})
	if len(changed) > 0 {
		if err := a.client.storeStats(ctx, func() error { return a.set(changed) }); err != nil {
			return nil, err
		}
	}
	var known []online.Progress
	var err error
	if e := a.client.do(func() { known, err = a.known() }); e != nil {
		return nil, e
	}
	return known, err
}

func (a *achievements) set(changed []online.Progress) error {
	lib := a.client.lib
	for _, p := range changed {
		name := a.names[p.ID]
		if name.Stat != "" {
			var old int32
			if !lib.Call("UserStats.GetStatInt32", name.Stat, &old).Bool() {
				return fmt.Errorf("%w: the app has no statistic %q of the type INT", ErrRefused, name.Stat)
			}
			if value := int32(min(p.Value, math.MaxInt32)); value > old && !lib.Call("UserStats.SetStatInt32", name.Stat, value).Bool() {
				return fmt.Errorf("%w: statistic %q", ErrRefused, name.Stat)
			}
		}
		if !p.Unlocked.IsZero() && !lib.Call("UserStats.SetAchievement", name.Achievement).Bool() {
			return fmt.Errorf("%w: the app has no achievement %q", ErrRefused, name.Achievement)
		}
	}
	return nil
}

func (a *achievements) known() ([]online.Progress, error) {
	var list []online.Progress
	for _, id := range slices.Sorted(maps.Keys(a.names)) {
		name, p := a.names[id], online.Progress{ID: id}
		var unlocked bool
		var at uint32
		if !a.client.lib.Call("UserStats.GetAchievementAndUnlockTime", name.Achievement, &unlocked, &at).Bool() {
			return nil, fmt.Errorf("%w: the app has no achievement %q", ErrRefused, name.Achievement)
		}
		if unlocked {
			// Steam has no time for some old ones.
			p.Unlocked = time.Unix(int64(max(at, 1)), 0).UTC()
		}
		if name.Stat != "" {
			var value int32
			a.client.lib.Call("UserStats.GetStatInt32", name.Stat, &value)
			p.Value = int64(value)
		}
		list = append(list, p)
	}
	return list, nil
}
