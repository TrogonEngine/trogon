package steam

import (
	"fmt"

	"github.com/trogonengine/trogon/foundation/core/online"
)

// Result is an error that Steam gave, an EResult. The ones that mean a missing
// connection match [online.ErrOffline].
type Result int32

const resultOK Result = 1

// Results a game may want to handle.
const (
	ResultInvalid       Result = 8  // a wrong parameter
	ResultNotFound      Result = 9  // no such file or item
	ResultDenied        Result = 15 // no permission
	ResultLimitExceeded Result = 25 // too much of something, or no room
	ResultRateLimit     Result = 84 // too many calls
)

func (r Result) offline() bool {
	switch r {
	case 3, 16, 20, 21, 35, 38, 48, 55, 131:
		return true
	}
	return false
}

// Error returns a text for the log.
func (r Result) Error() string {
	text := map[Result]string{
		2: "failed", 3: "no connection", ResultInvalid: "invalid parameter", ResultNotFound: "not found",
		10: "busy", 11: "invalid state", ResultDenied: "access denied", 16: "timeout",
		20: "service unavailable", 21: "not logged on", ResultLimitExceeded: "limit exceeded",
		29: "duplicate request", 33: "locked", 37: "input or output failed", 40: "blocked", 52: "cancelled",
		54: "disk full", ResultRateLimit: "too many calls", 112: "limited account",
	}[r]
	if text == "" {
		text = "see EResult in the SDK"
	}
	return fmt.Sprintf("steam: result %d: %s", int32(r), text)
}

// Is implements the match with [online.ErrOffline].
func (r Result) Is(target error) bool { return target == online.ErrOffline && r.offline() }

// result turns an EResult into an error, nil for success.
func result(r int32) error {
	if Result(r) == resultOK {
		return nil
	}
	return Result(r)
}
