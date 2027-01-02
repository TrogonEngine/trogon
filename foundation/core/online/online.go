// Package online connects a game to optional services: a copy of the saves in
// a cloud, and achievements. A store such as Steam plugs in by implementing
// [SaveCloud] and [AchievementService]. [Local] implements both without a
// network. Everything also works offline and is sent later.
package online

import (
	"context"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

const (
	// ErrOffline reports a service that cannot be reached or an account
	// that is not signed in. Providers wrap it.
	ErrOffline core.Error = "online: the service cannot be reached"
	// ErrFull reports a save that does not fit into the player's share of
	// the cloud. Providers wrap it. Other slots are still synced.
	ErrFull core.Error = "online: the cloud has no room for the save"
	// ErrOff reports a game without the service.
	ErrOff core.Error = "online: the game has no such service"
)

// CloudSave is a save in the cloud.
type CloudSave struct{ Slot, Revision string }

// SaveCloud keeps copies of saves for the signed-in player. Calls come from
// a goroutine beside the frame loop, one at a time, and may block. A library
// that answers through callbacks in the frame loop can wait for them there.
// They return soon after ctx ends, set their own network timeouts and wrap
// [ErrOffline] when there is no connection.
type SaveCloud interface {
	// Account identifies the signed-in player. It is known offline too, and
	// "" when nobody is signed in. It does not block.
	Account() string
	List(ctx context.Context) ([]CloudSave, error)
	Download(ctx context.Context, slot string) ([]byte, error)
	// Upload stores data under slot together with its revision, in one step.
	// It fails with [saves.ErrChanged] unless the cloud's save has the
	// revision replaces, which is "" for none.
	Upload(ctx context.Context, slot, revision string, data []byte, replaces string) error
	// Delete removes a save. It fails like Upload if the revision differs.
	Delete(ctx context.Context, slot, revision string) error
}

// Progress is how far a player is with an achievement.
type Progress struct {
	ID          string
	Value, Goal int64
	Unlocked    time.Time // zero until unlocked
}

// AchievementService keeps the achievements of the signed-in player. The
// rules for [SaveCloud] calls apply.
type AchievementService interface {
	Account() string
	// Report sends changed progress, which may be none, and returns all the
	// service knows. Values are totals, so sending one twice does no harm.
	// An achievement that comes back locked is sent again if the player has
	// it, so leave out those that the service cannot keep.
	// The service never lowers a value.
	//
	// If it cannot take some of them, it returns an error together with the
	// list of what it knows of the others. Those that are not in the list then
	// stay queued. With an error and no list, all do.
	Report(ctx context.Context, changed []Progress) ([]Progress, error)
}
