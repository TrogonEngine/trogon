package agent

import (
	"encoding/json"
	"image"

	"github.com/trogonengine/trogon/foundation/core"
)

// Playing the project's own game, as a person does: through its controls,
// seeing what its player sees.
const (
	// MethodPlayLook describes the game now, without advancing it.
	MethodPlayLook    = "play.look"
	MethodPlayHistory = "play.history"
	MethodPlayProfile = "play.profile"
	MethodPlayEdit    = "play.edit"
	// MethodPlayDo holds and taps controls for exact ticks.
	MethodPlayDo = "play.do"
	// MethodPlayMark keeps the state of the game to come back to.
	MethodPlayMark = "play.mark"
	// MethodPlayBack returns the game to a mark.
	MethodPlayBack = "play.back"
	// MethodPlayTry plays several plans from the same place and compares them.
	MethodPlayTry = "play.try"
	// MethodPlaySave writes the run so far as a test of the game.
	MethodPlaySave = "play.save"
	// MethodPlayRelease gives the controls back to the person at the game.
	MethodPlayRelease = "play.release"
)

// playMethods are the methods this file adds; [Methods] lists them.
func playMethods() []MethodInfo {
	return []MethodInfo{
		{MethodPlayProfile, AccessRead, false, "Rank objects by RAM, GPU uploads or logic time. Live 3D includes ray_tracing.traversal when available."},
		{MethodPlayHistory, AccessRead, false, "Recent actions, clients and performance."},
		{MethodPlayEdit, AccessSim, true, "Move a live object by ID in local metres."},
		{MethodPlayLook, AccessRead, false, "Game, controls, state and events. picture adds a PNG."},
		{MethodPlayDo, AccessSim, true, "Hold or tap for ticks or until a condition. stop on events, film for frames."},
		{MethodPlayMark, AccessSim, false, "Save a checkpoint."},
		{MethodPlayBack, AccessSim, true, "Restore a checkpoint."},
		{MethodPlayTry, AccessSim, true, "Try plans and restore the game."},
		{MethodPlaySave, AccessSim, true, "Save the run as a project test with a final expect check."},
		{MethodPlayRelease, AccessSim, true, "Return control to the player."},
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
	// what the game hides from its player, but no value for being zero or
	// false: a test on a place that is missing never holds.
	See func() any
	// Events, if set, is where the game writes down what happens.
	Events *PlayLog
	// Mark, if set, saves the state of the game and returns a function that
	// brings it back, which may be called any number of times.
	Mark func() (restore func() error, err error)
	// SaveMark optionally persists an explicit play.mark before it is
	// published. An error rejects that mark. Temporary marks created by
	// play.try never call SaveMark.
	SaveMark func(id string) error
	// Overlay, if set, is what the game draws over its picture, such as a
	// menu, with premultiplied colours. Nil or an empty picture is nothing.
	Overlay func() *image.RGBA
	// View supplies the complete game image when the host owns the view
	// separately from this App. It replaces frame packets and Overlay.
	View PlayView
	// Activity optionally observes play requests on the app goroutine.
	Activity func(PlayActivity)
	History  func() any
	// Profile reads costs of the shared scene, without taking control or stepping.
	Profile func(PlayProfileParams) (any, error)
	Edit    func(PlayEditParams) error
	// Knobs are numbers that an agent may change while the game runs, to find
	// good ones, such as the speed of an enemy.
	Knobs []PlayKnob
}

// PlayActivity reports a look, checkpoint, restore, trial plan, step or release.
// A step is announced twice, first with Ended empty and then with its
// outcome. Step is read-only and borrowed for the duration of the callback.
// For play.try, Index zero reports the return home with Count completed plans.
// Session identifies the connection within this run, not a user account.
type PlayActivity struct {
	Agent   string // authenticated agent ID
	Edit    *PlayEditParams
	Method  string
	Session uint32
	Step    *PlayStep
	// On step completion the host may fill Cost with measurements for
	// this step only. The pointer is valid only during Activity.
	Cost         *PlayCost
	Index, Count int    // one-based step or plan index within this request
	Mark         string // checkpoint ID for play.mark and play.back
	Ended        string // PlayDone, PlayEnded, PlayTime, PlayUnmet or "interrupted"
	Picture      bool   // requested, independent of whether capture succeeded
	Film         int
}

// PlayView draws only the game, between frames on the App goroutine.
// Capture receives a size within the client's pixel budget and transfers
// ownership of a new zero-origin image to the caller. Return nil, nil if
// the view needs another frame before capture.
type PlayView interface {
	Size() image.Point
	Capture(size image.Point) (*image.RGBA, error)
}

// PlayKnob is a number of the game that can be changed between ticks.
type PlayKnob struct {
	Name     string
	About    string // what it does, with its unit
	Min, Max float64
	Get      func() float64
	Set      func(float64)
}

// PlayKnobValue is a [PlayKnob] as play.look tells it.
type PlayKnobValue struct {
	Name  string  `json:"name"`
	About string  `json:"about,omitempty"`
	Value float64 `json:"value"`
	Min   float64 `json:"min"`
	Max   float64 `json:"max"`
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

// PlayProfileParams filters a bounded report of the current scene. No file
// path, world identifier or object mutation is accepted here.
type PlayProfileParams struct {
	GroupBy     string `json:"group_by,omitempty"` // object (default), asset, system or frame
	Sort        string `json:"sort,omitempty"`
	Query       string `json:"query,omitempty"`
	Object      string `json:"object,omitempty"`
	Limit       int    `json:"limit,omitempty"`
	Offset      int    `json:"offset,omitempty"`
	BaselineID  string `json:"baseline_id,omitempty"` // "capture" or a previous profile’s ID
	Baseline    uint64 `json:"baseline_ram_bytes,omitempty"`
	SampleTicks int    `json:"sample_ticks,omitempty"`
}

// PlayEditParams target one transform in the running copy.
type PlayEditParams struct {
	Object   string    `json:"object"`
	Position []float32 `json:"position"`
}

// PlayLookParams are play.look's parameters.
type PlayLookParams struct {
	See     []string `json:"see,omitempty"` // as in [PlayDoParams]
	Picture bool     `json:"picture,omitempty"`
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
	// Move and Look hold the sticks of a controller, from -1 to 1: right and
	// forward to move, right and down to look.
	Move *[2]float32 `json:"move,omitempty"`
	Look *[2]float32 `json:"look,omitempty"`
	// Turn moves the mouse on each tick, right and down, as to look around.
	Turn *[2]float32 `json:"turn,omitempty"`
	// Point puts the pointer on a place of the picture, on the first tick:
	// 0, 0 is the top left and 1, 1 the bottom right. To click, tap
	// mouse.left in the same step.
	Point  *[2]float32 `json:"point,omitempty"`
	Scroll *[2]float32 `json:"scroll,omitempty"` // lines, on the first tick
	Text   string      `json:"text,omitempty"`   // typed on the first tick
	// Tune sets knobs of the game before the first tick. They stay so until
	// they are set again or play.back returns to before.
	Tune map[string]float64 `json:"tune,omitempty"`
	// Away puts the game's window behind another one during the step, as when
	// a person looks at something else. A game that pauses then does so.
	Away bool `json:"away,omitempty"`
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
	// Film takes a picture every so many ticks and puts them side by side
	// into one, in the order of reading. If they are too many, every second
	// one is left out.
	Film int `json:"film,omitempty"`
	// See are JSON pointers such as /player/x. The answer then has only these
	// parts of the state, by pointer. Those that are missing are left out.
	See []string `json:"see,omitempty"`
}

// PlayPlan is one way to go on.
type PlayPlan struct {
	Steps []PlayStep `json:"steps"`
	Stop  []string   `json:"stop,omitempty"`
}

// PlayTryParams are play.try's parameters.
type PlayTryParams struct {
	Plans []PlayPlan `json:"plans"`
	See   []string   `json:"see,omitempty"` // as in [PlayDoParams]
}

// PlayTried is how a plan ended; see [PlayResult].
type PlayTried struct {
	Ended  string          `json:"ended"`
	Steps  int             `json:"steps"`
	Ran    int             `json:"ran"`
	Note   string          `json:"note,omitempty"`
	Events []PlayEvent     `json:"events,omitempty"`
	State  json.RawMessage `json:"state"`
}

// PlayTryResult is play.try's result, with the plans in their order. There
// are fewer if the time ran out.
type PlayTryResult struct {
	Tick  uint64      `json:"tick"`
	Tried []PlayTried `json:"tried"`
	Meta
}

// PlaySaveParams are play.save's parameters.
type PlaySaveParams struct {
	Name    string     `json:"name"` // of the file: a to z, 0 to 9 and -
	Expect  []PlayTest `json:"expect"`
	Replace bool       `json:"replace,omitempty"` // write over a recording of that name
}

// PlaySaveResult is play.save's result.
type PlaySaveResult struct {
	Path  string `json:"path"`
	Steps int    `json:"steps"`
	Meta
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
	PlayTime  = "time"  // the call ran out of time or ticks; call again to go on
)

// PlayAction is something the player can do.
type PlayAction struct {
	Name string `json:"name"`
	// Off is set when the action does nothing now.
	Off bool `json:"off,omitempty"`
}

// PlayCost contains the largest host frame interval and sampled Go heap
// during an action. Zero means no sample for that metric.
type PlayCost struct {
	FrameMS   float64 `json:"max_frame_ms,omitempty"`
	HeapBytes uint64  `json:"peak_heap_bytes,omitempty"`
}

// PlayResult is the result of the play methods.
type PlayResult struct {
	Tick uint64 `json:"tick"`
	// Cost covers only this play.do, including any interrupted step.
	Cost PlayCost `json:"cost,omitzero"`
	// About, Actions, TickRate and Knobs come with play.look.
	About    string          `json:"about,omitempty"`
	Actions  []PlayAction    `json:"actions,omitempty"`
	TickRate int             `json:"tick_rate,omitempty"`
	Knobs    []PlayKnobValue `json:"knobs,omitempty"`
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
	// NoPicture says why the picture asked for, or the rest of the film, is
	// missing. The steps were played all the same.
	NoPicture string `json:"no_picture,omitempty"`
	// Film are the ticks of the pictures in the film.
	Film []uint64 `json:"film,omitempty"`
	Meta
}
