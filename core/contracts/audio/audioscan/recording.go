package audioscan

import (
	"cmp"
	"fmt"
	"slices"
	"uuid"
)

// How a voice of the mixer fared. Every verdict but Refused and NoSound
// comes from its own signal and an estimate of masking by the other voices.
const (
	Heard      = "heard"       // stood out of the mix for at least one tick
	Masked     = "masked"      // loud enough, but covered by louder sounds in the same bands
	TooQuiet   = "too_quiet"   // never over SilenceDB: far away, turned down or behind a door
	VoiceLimit = "voice_limit" // lost its place to other sounds under the voice limit
	NotInMix   = "not_in_mix"  // left the voice, but a bus effect removed it before the output
	Refused    = "refused"     // the mixer rejected the command
	NoSound    = "no_sound"    // of an event only: nothing started in its window
)

// What ties an event to a voice, the strongest first.
const (
	ByClip   = "clip"   // the event names the clip
	ByEntity = "entity" // both name the same entity
	ByTime   = "time"   // they only happened together, which may be chance
)

// Event is something that happened in the game and might need a sound.
type Event struct {
	Tick   uint64    `json:"tick"`
	Name   string    `json:"name"`
	Entity uuid.UUID `json:"entity,omitzero"`
	// Clip, if set, is the name of the clip the event should play.
	Clip string `json:"clip,omitempty"`
}

// Voice is one sound the mixer was asked to play, as the mixer knows it.
type Voice struct {
	Voice    int         `json:"voice"` // from 1, in the order of the Play commands
	ID       uint32      `json:"id"`    // of the command; games use one again
	Clip     string      `json:"clip,omitempty"`
	Entity   uuid.UUID   `json:"entity,omitzero"`
	Bus      string      `json:"bus"`
	Loop     bool        `json:"loop,omitempty"`
	Position *[3]float32 `json:"position,omitempty"` // of a spatial sound, at its start
	Distance float64     `json:"distance,omitempty"` // to the listener, at its start
	Start    uint64      `json:"start_tick"`
	Stop     uint64      `json:"end_tick"` // the last tick it had
	End      string      `json:"end"`      // finished, stopped, replaced, playing or refused
	Verdict  string      `json:"verdict"`
	// HeardTick is the first tick in which it stood out of the mix.
	HeardTick  *uint64 `json:"heard_tick,omitempty"`
	HeardTicks int     `json:"heard_ticks"`
	// Level is the RMS of its loudest tick, with distance, bus level,
	// ducking and master level, without bus effects and reverb.
	Level float64 `json:"level_dbfs"`
	// Margin is how far it stood over all other voices, in its best band
	// and tick; 60 means that it had the band to itself. Under -6 it counts
	// as masked.
	Margin *float64 `json:"margin_db,omitempty"`
	// MaskedBy is the loudest other voice in that band, if it was masked.
	MaskedBy     int `json:"masked_by_voice,omitempty"`
	VirtualTicks int `json:"virtual_ticks,omitempty"` // without a place in the mix

	// HeardSeconds is when its first audible sample was rendered.
	HeardSeconds float64 `json:"-"`
}

// Recording is one run of a game: the measured mix, the voices behind it and
// the events of the game, on the same ticks. mixer.Recorder makes one.
type Recording struct {
	TickRate int
	First    uint64 // the tick of the first row of Mix
	Mix      *Scanner
	Voices   []Voice // in order of Start
	Events   []Event
	Notes    []string // what the reader must know about this run
}

// EventSound is what became of one event.
type EventSound struct {
	Event
	Verdict string `json:"verdict"`
	By      string `json:"matched_by,omitempty"`
	Voice   int    `json:"voice,omitempty"`
	Played  string `json:"played,omitempty"` // the clip of the voice
	// StartLate is from the event to the Play command, in ticks. A sound
	// that starts before its event has a negative one.
	StartLate *int64 `json:"start_late_ticks,omitempty"`
	// HeardLate is from the start of the event's tick to the first audible
	// sample, in milliseconds. It leaves out the delay of a real device.
	HeardLate *float64 `json:"heard_late_ms,omitempty"`
	// Also lists other voices the event explains, such as a second layer.
	Also []int `json:"also,omitempty"`
}

// Count is the number of rows with a verdict.
type Count struct {
	Verdict string `json:"verdict"`
	Count   int    `json:"count"`
}

// Report is a [Recording] in a form for an agent. The counts cover the whole
// view; the lists stop at its row cap.
type Report struct {
	TickRate int     `json:"tick_rate"`
	From     uint64  `json:"from_tick"`
	To       uint64  `json:"to_tick"`
	Events   []Count `json:"event_verdicts"`
	Voices   []Count `json:"voice_verdicts"`
	Mix      Facts   `json:"mix"`
	// EventSounds has every event of the view.
	EventSounds []EventSound `json:"events"`
	Sounds      []Voice      `json:"voices"`
	// NoEvent lists the voices no event explains. Music and ambience
	// belong here.
	NoEvent []int    `json:"voices_without_event"`
	Omitted int      `json:"omitted_rows,omitempty"`
	Notes   []string `json:"notes"`
}

const (
	// The window in which a sound may answer an event, in milliseconds.
	windowBefore = 50
	windowAfter  = 250
	// A sound comes after its cause. One that is a tick early fits an event
	// as badly as one that is this many ticks late.
	earlyCost = 3
)

// Match ties each event to a voice that started from 50 ms before to 250 ms
// after it. A voice answers one event, and the pairs that fit best come first,
// so an event without a sound does not take the sound of the next one. An event that names a clip takes no
// other one, and an event and a voice of two different entities never match.
func (r *Recording) Match() []EventSound {
	out := make([]EventSound, len(r.Events))
	for i, e := range r.Events {
		out[i] = EventSound{Event: e, Verdict: NoSound}
	}
	taken := make([]bool, len(r.Voices))
	before, after := int64(windowBefore*r.TickRate/1000), int64(windowAfter*r.TickRate/1000)
	near := func(e *Event, v *Voice) (int64, bool) {
		late := int64(v.Start) - int64(e.Tick)
		return late, late >= -before && late <= after
	}
	type pair struct {
		event, voice int
		cost         int64
	}
	var pairs []pair
	for _, by := range []string{ByClip, ByEntity, ByTime} {
		pairs = pairs[:0]
		for i := range out {
			e := &out[i]
			if e.By != "" {
				continue
			}
			at, _ := slices.BinarySearchFunc(r.Voices, int64(e.Tick)-before, func(v Voice, t int64) int { return cmp.Compare(int64(v.Start), t) })
			for j := at; j < len(r.Voices); j++ {
				late, ok := near(&e.Event, &r.Voices[j])
				if !ok {
					break
				}
				if !taken[j] && basis(&e.Event, &r.Voices[j]) == by {
					pairs = append(pairs, pair{i, j, max(late, -earlyCost*late)})
				}
			}
		}
		slices.SortFunc(pairs, func(a, b pair) int {
			return cmp.Or(cmp.Compare(a.cost, b.cost), a.event-b.event, a.voice-b.voice)
		})
		for _, p := range pairs {
			if e := &out[p.event]; e.By == "" && !taken[p.voice] {
				taken[p.voice] = true
				e.answer(r, &r.Voices[p.voice], by)
			}
		}
	}
	// A leftover voice of the same entity is another layer of the event.
	for j := range r.Voices {
		v := &r.Voices[j]
		if taken[j] || v.Entity == (uuid.UUID{}) {
			continue
		}
		for i := range out {
			e := &out[i]
			if _, ok := near(&e.Event, v); ok && e.By != "" && e.Entity == v.Entity {
				e.Also = append(e.Also, v.Voice)
				break
			}
		}
	}
	return out
}

// basis is the strongest tie between an event and a voice, or empty.
func basis(e *Event, v *Voice) string {
	none := uuid.UUID{}
	if e.Clip != "" && e.Clip != v.Clip || e.Entity != none && v.Entity != none && e.Entity != v.Entity {
		return ""
	}
	switch {
	case e.Clip != "":
		return ByClip
	case e.Entity != none && v.Entity != none:
		return ByEntity
	}
	return ByTime
}

func (e *EventSound) answer(r *Recording, v *Voice, by string) {
	late := int64(v.Start) - int64(e.Tick)
	e.By, e.Voice, e.Played, e.Verdict, e.StartLate = by, v.Voice, v.Clip, v.Verdict, &late
	if v.HeardTick != nil {
		ms := tenth(1000 * (v.HeardSeconds - float64(int64(e.Tick)-int64(r.First))/float64(r.TickRate)))
		e.HeardLate = &ms
	}
}

// Report sums up the ticks of a view.
func (r *Recording) Report(v View) (*Report, error) {
	v, err := v.limits()
	if err != nil {
		return nil, err
	}
	mix, err := r.Mix.Facts(r.First, v)
	if err != nil {
		return nil, err
	}
	from, to := v.clamp(r.First, r.Mix.Ticks())
	out := &Report{TickRate: r.TickRate, From: r.First + uint64(from), To: r.First + uint64(to-1), Mix: mix,
		EventSounds: []EventSound{}, Sounds: []Voice{}, NoEvent: []int{}, Notes: slices.Clone(r.Notes)}
	explained := make([]bool, len(r.Voices)+1)
	var events, voices []string
	byTime := 0
	for _, e := range r.Match() {
		explained[e.Voice] = true
		for _, n := range e.Also {
			explained[n] = true
		}
		if e.Tick < out.From || e.Tick > out.To {
			continue
		}
		events = append(events, e.Verdict)
		if e.By == ByTime {
			byTime++
		}
		out.EventSounds = append(out.EventSounds, e)
	}
	for _, s := range r.Voices {
		if s.Stop < out.From || s.Start > out.To {
			continue
		}
		voices = append(voices, s.Verdict)
		out.Sounds = append(out.Sounds, s)
		if !explained[s.Voice] {
			out.NoEvent = append(out.NoEvent, s.Voice)
		}
	}
	out.Events, out.Voices = count(events), count(voices)
	if byTime > 0 {
		out.Notes = append(out.Notes, fmt.Sprintf("%d events are matched by time only: another cause is possible", byTime))
	}
	out.Notes = append(out.Notes, "masking is an estimate by frequency band; it ignores direction, reverb and the listener's speakers")
	out.EventSounds = capped(out.EventSounds, v.Rows, &out.Omitted)
	out.Sounds = capped(out.Sounds, v.Rows, &out.Omitted)
	out.NoEvent = capped(out.NoEvent, v.Rows, &out.Omitted)
	return out, nil
}

func capped[T any](rows []T, limit int, omitted *int) []T {
	*omitted += max(0, len(rows)-limit)
	return rows[:min(len(rows), limit)]
}

// count lists the verdicts in the order of the constants.
func count(verdicts []string) []Count {
	out := []Count{}
	for _, name := range []string{Heard, Masked, TooQuiet, VoiceLimit, NotInMix, Refused, NoSound} {
		n := 0
		for _, v := range verdicts {
			if v == name {
				n++
			}
		}
		if n > 0 {
			out = append(out, Count{name, n})
		}
	}
	return out
}
