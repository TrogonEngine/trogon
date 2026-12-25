package agent

import (
	"encoding/json"
	"image"

	"github.com/trogonengine/trogon/core"
)

// Playing the project's own game, as a person does: through its controls,
// seeing what its player sees.
const (
	// MethodPlayLook describes the game now, without advancing it.
	MethodPlayLook = "play.look"
	// MethodPlayDo holds and taps controls for exact ticks.
	MethodPlayDo = "play.do"
	// MethodPlayMark keeps the state of the game to come back to.
	MethodPlayMark = "play.mark"
	// MethodPlayBack returns the game to a mark.
	MethodPlayBack = "play.back"
	// MethodPlayRelease gives the controls back to the person at the game.
	MethodPlayRelease = "play.release"
)

// playMethods are the methods this file adds; [Methods] lists them.
func playMethods() []MethodInfo {
	return []MethodInfo{
		{MethodPlayLook, AccessRead, false, "The running game as its player sees it: what it is about, its actions, its state now and what happened since your last call. picture adds a PNG (needs capture)."},
		{MethodPlayDo, AccessSim, true, "Play: each step holds or taps actions by name for exact ticks, or until the state meets a test. Stops at the first event named in stop. The game waits between your calls."},
		{MethodPlayMark, AccessSim, false, "Keep the state of the game, to try something and come back; the oldest of too many is dropped."},
		{MethodPlayBack, AccessSim, true, "Return the game to a mark, let go of everything and play one tick."},
		{MethodPlayRelease, AccessSim, true, "Stop playing: the game runs on and takes the person's keys again. Closing the session does this too."},
	}
}

// Playable is what a game offers to agents that play it. The game sets a
// *Playable as a resource of its App, with [core.App.SetResource], in Build
// or Init. It costs nothing until an agent asks. All functions run between
// frames, on the goroutine that drives the App.
type Playable struct {
	// About says in a few sentences what the game is and how to win. It is
	// the only help an agent gets, so name the coordinates and the units
	// that See uses.
	About string
	// Controls are the game's own actions. Agents press the buttons bound to
	// them, so menus and rebound keys work as for a person.
	Controls *core.ActionMap
	// See returns what a player can know now, as a value that encodes to
	// JSON: the screen or menu shown, places, health, the score. Leave out
	// what the game hides from its player.
	See func() any
	// Events, if set, is where the game writes down what happens.
	Events *PlayLog
	// Mark, if set, saves the state of the game and returns a function that
	// brings it back, which may be called any number of times.
	Mark func() (restore func() error, err error)
	// Overlay, if set, is what the game draws over its picture, such as a
	// menu, with premultiplied colours. Nil or an empty picture is nothing.
	Overlay func() *image.RGBA
}

// PlayEvent is something that happened in the game.
type PlayEvent struct {
	Tick   uint64 `json:"tick"`
	Name   string `json:"name"`
	Detail string `json:"detail,omitempty"`
}

// maxPlayEvents is how many events a [PlayLog] keeps.
const maxPlayEvents = 256

// PlayLog keeps the last events of a game. The zero value is ready to use.
// It is not safe for use by systems that run at the same time.
type PlayLog struct {
	ring  [maxPlayEvents]PlayEvent
	total uint64
}

// Add writes down an event. Keep names few and fixed, such as "hit": agents
// wait for them. What differs goes in detail. A nil log ignores it.
func (l *PlayLog) Add(tick uint64, name, detail string) {
	if l == nil {
		return
	}
	l.ring[l.total%maxPlayEvents] = PlayEvent{tick, name, detail}
	l.total++
}

// Total is the number of events ever added.
func (l *PlayLog) Total() uint64 {
	if l == nil {
		return 0
	}
	return l.total
}

// Since returns the events after the first n, oldest first, and how many of
// them the log no longer has.
func (l *PlayLog) Since(n uint64) (events []PlayEvent, missed uint64) {
	total := l.Total()
	if n >= total {
		return nil, 0
	}
	if total-n > maxPlayEvents {
		missed = total - n - maxPlayEvents
	}
	for i := n + missed; i < total; i++ {
		events = append(events, l.ring[i%maxPlayEvents])
	}
	return events, missed
}

// PlayLookParams are play.look's parameters.
type PlayLookParams struct {
	Picture bool `json:"picture,omitempty"`
	// Width of the picture; its height follows the game's. 0 is 640.
	Width int `json:"width,omitempty"`
}

// PlayTest compares one value of the state.
type PlayTest struct {
	// At is a JSON pointer into the state, such as /player/hp or /shades/0/x.
	At string `json:"at"`
	// Op is eq, ne, lt, le, gt or ge. The last four compare numbers.
	Op    string          `json:"op"`
	Value json.RawMessage `json:"value"`
}

// PlayStep is one thing to do. Everything it does not hold is let go.
type PlayStep struct {
	Hold []string `json:"hold,omitempty"` // actions held during the step
	Tap  []string `json:"tap,omitempty"`  // actions pressed for its first tick only
	// Ticks is how long the step takes: 0 is 1, or 2 after a tap so that the
	// next tap counts as a new one.
	Ticks int `json:"ticks,omitempty"`
	// Until ends the step early, once the test holds. If it never does within
	// Ticks, the steps after it are not played.
	Until *PlayTest `json:"until,omitempty"`
}

// PlayDoParams are play.do's parameters.
type PlayDoParams struct {
	Steps []PlayStep `json:"steps"`
	// Stop names events that end the call at once, such as "hit".
	Stop    []string `json:"stop,omitempty"`
	Picture bool     `json:"picture,omitempty"`
	Width   int      `json:"width,omitempty"`
}

// PlayBackParams are play.back's parameters.
type PlayBackParams struct {
	Mark string `json:"mark"`
}

// Why a play.do ended.
const (
	PlayDone  = "done"  // all steps were played
	PlayEnded = "event" // an event named in stop happened
	PlayUnmet = "unmet" // a step ran out of ticks before its test held
	PlayTime  = "time"  // the call ran out of time; call again to go on
)

// PlayAction is something the player can do.
type PlayAction struct {
	Name string `json:"name"`
	// Off is set when the action does nothing now.
	Off bool `json:"off,omitempty"`
}

// PlayResult is the result of the play methods.
type PlayResult struct {
	Tick uint64 `json:"tick"`
	// About, Actions and TickRate come with play.look.
	About    string       `json:"about,omitempty"`
	Actions  []PlayAction `json:"actions,omitempty"`
	TickRate int          `json:"tick_rate,omitempty"`
	// Ended says why play.do ended, Steps how many steps it finished and Ran
	// how many ticks it played.
	Ended string `json:"ended,omitempty"`
	Steps int    `json:"steps,omitempty"`
	Ran   int    `json:"ran,omitempty"`
	Note  string `json:"note,omitempty"`
	Mark  string `json:"mark,omitempty"`
	// Dropped is the mark that made room for this one.
	Dropped string   `json:"dropped,omitempty"`
	Held    []string `json:"held,omitempty"` // still held
	// Events happened since your last call, oldest first. Missed counts those
	// that were too many to keep.
	Events []PlayEvent     `json:"events,omitempty"`
	Missed uint64          `json:"missed,omitempty"`
	State  json.RawMessage `json:"state,omitempty"`
	PNG    []byte          `json:"png,omitempty"` // base64 in JSON
	Width  int             `json:"width,omitempty"`
	Height int             `json:"height,omitempty"`
	Meta
}
