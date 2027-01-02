package steam

import (
	"context"

	"github.com/trogonengine/trogon/network/steam/internal/steamlib"
)

// Leaderboard is a list of the players' best scores.
type Leaderboard struct {
	client *Client
	handle uint64
}

// Order says which score is the best.
type Order int32

// The orders.
const (
	LowestFirst  Order = 1 // times, for example
	HighestFirst Order = 2
)

// Format is how Steam's pages show a score.
type Format int32

// The formats.
const (
	FormatNumber       Format = 1
	FormatSeconds      Format = 2
	FormatMilliseconds Format = 3
)

// Leaderboard finds a leaderboard. It fails with [ResultNotFound] if there is
// none of the name.
func (c *Client) Leaderboard(ctx context.Context, name string) (*Leaderboard, error) {
	return c.leaderboard(ctx, "UserStats.FindLeaderboard", name)
}

// CreateLeaderboard finds a leaderboard or creates it. Every player's game can
// do that, so better create the boards of a finished game in the app's
// settings.
func (c *Client) CreateLeaderboard(ctx context.Context, name string, order Order, format Format) (*Leaderboard, error) {
	return c.leaderboard(ctx, "UserStats.FindOrCreateLeaderboard", name, int(order), int(format))
}

func (c *Client) leaderboard(ctx context.Context, name string, args ...any) (*Leaderboard, error) {
	found, err := call[steamlib.LeaderboardFound](ctx, c.Session, func() uint64 { return c.lib.Call(name, args...).Uint64() }, nil)
	if err != nil {
		return nil, err
	}
	if found.Found == 0 {
		return nil, ResultNotFound
	}
	return &Leaderboard{c, found.Board}, nil
}

// Score is one line of a leaderboard.
type Score struct {
	Player  ID
	Rank    int // from 1
	Score   int32
	Details []int32 // what the game sent with it
}

const maxDetails = 64

// Submit sends a score. Steam keeps the player's best one, or this one if
// replace is set. details are up to 64 numbers of the game's own, such as the
// level. It returns the new rank and whether this score is the one on the
// board. Players can send made-up scores.
func (l *Leaderboard) Submit(ctx context.Context, score int32, replace bool, details ...int32) (rank int, kept bool, err error) {
	method := 1
	if replace {
		method = 2
	}
	sent, err := call[steamlib.LeaderboardUpload](ctx, l.client.Session, func() uint64 {
		return l.client.lib.Call("UserStats.UploadLeaderboardScore", l.handle, method, score, details, len(details)).Uint64()
	}, nil)
	if err == nil && sent.Success == 0 {
		err = ErrRefused
	}
	return int(sent.Rank), sent.Changed != 0, err
}

// Count returns how many players are on the board, as of the last call that
// asked Steam.
func (l *Leaderboard) Count() int {
	return get(l.client.Session, func() int {
		return l.client.lib.Call("UserStats.GetLeaderboardEntryCount", l.handle).Int()
	})
}

// Top returns the scores from one rank to another, counted from 1.
func (l *Leaderboard) Top(ctx context.Context, from, to int) ([]Score, error) {
	return l.scores(ctx, 0, from, to)
}

// Around returns the player's score with some before and after it. It is
// empty if the player has none.
func (l *Leaderboard) Around(ctx context.Context, before, after int) ([]Score, error) {
	return l.scores(ctx, 1, -before, after)
}

// Friends returns the scores of the player and all friends.
func (l *Leaderboard) Friends(ctx context.Context) ([]Score, error) { return l.scores(ctx, 2, 0, 0) }

func (l *Leaderboard) scores(ctx context.Context, request, from, to int) ([]Score, error) {
	lib := l.client.lib
	var list []Score
	_, err := call(ctx, l.client.Session, func() uint64 {
		return lib.Call("UserStats.DownloadLeaderboardEntries", l.handle, request, from, to).Uint64()
	}, func(v steamlib.LeaderboardScores) error {
		for i := range int(v.Count) {
			entry, details := make([]byte, steamlib.Size[steamlib.LeaderboardEntry]()), make([]int32, maxDetails)
			if !lib.Call("UserStats.GetDownloadedLeaderboardEntry", v.Entries, i, entry, details, len(details)).Bool() {
				return ErrRefused
			}
			e, err := steamlib.Decode[steamlib.LeaderboardEntry](entry)
			if err != nil {
				return err
			}
			list = append(list, Score{ID(e.User), int(e.Rank), e.Score, details[:min(max(e.Details, 0), maxDetails)]})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return list, nil
}
