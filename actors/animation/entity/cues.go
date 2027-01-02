package entity

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"uuid"
)

// Cue schedules a named gameplay event. Args is optional JSON, decoded by
// the game. The original order breaks ties between cues on the same frame.
type Cue struct {
	Frame    int             `json:"frame"`
	Name     string          `json:"name"`
	Args     json.RawMessage `json:"args,omitempty"`
	OnReturn bool            `json:"on_return,omitempty"`
}

func (c Clip) validateCues() error {
	if len(c.Cues) > 256 {
		return errors.New("an animation can contain up to 256 cues")
	}
	for i, q := range c.Cues {
		if q.Frame < 0 || q.Frame >= c.Frames || q.Name == "" || strings.TrimSpace(q.Name) != q.Name || len(q.Name) > 64 || strings.ContainsAny(q.Name, "\x00\r\n\t") {
			return fmt.Errorf("cue %d needs a frame inside the clip and a name up to 64 bytes", i+1)
		}
		if len(q.Args) > 0 && !json.Valid(q.Args) {
			return fmt.Errorf("cue %q needs valid JSON arguments", q.Name)
		}
	}
	return nil
}

// Event identifies a cue crossed during a simulation step. Args contains
// the JSON text, or an empty string for a cue without arguments.
type Event struct {
	Entity     uuid.UUID
	Frame      int
	Name, Args string
	Reverse    bool
}

type timedCue struct {
	offset uint64
	event  Event
}

func (a *Animation) bindCues(cues []Cue) {
	for _, q := range cues {
		event := Event{Frame: q.Frame, Name: q.Name, Args: string(q.Args)}
		timed := timedCue{uint64(q.Frame), event}
		a.forward = append(a.forward, timed)
		a.roundTrip = append(a.roundTrip, timed)
		if q.OnReturn && q.Frame < a.frames-1 {
			event.Reverse = true
			a.roundTrip = append(a.roundTrip, timedCue{uint64(2*(a.frames-1) - q.Frame), event})
		}
	}
	byFrame := func(x, y timedCue) int { return cmp.Compare(x.offset, y.offset) }
	slices.SortStableFunc(a.forward, byFrame)
	slices.SortStableFunc(a.roundTrip, byFrame)
}

// Sample the half-open interval (before, now]. A fast clip can cross
// several markers, or even several complete passes, within a single tick.
func (a *Animation) crossed(dst []Event, id uuid.UUID, before int64, now uint64, mode Playback) ([]Event, error) {
	cues := a.forward
	if mode.PingPong {
		cues = a.roundTrip
	}
	if len(cues) == 0 {
		return dst, nil
	}
	cycle := a.cycle(mode)
	for lo := uint64(before + 1); lo <= now; {
		start, end := lo, now
		if mode.Loop {
			start = lo % cycle
			end = min(cycle-1, start+now-lo)
		}
		i := sort.Search(len(cues), func(i int) bool { return cues[i].offset >= start })
		for ; i < len(cues) && cues[i].offset <= end; i++ {
			if len(dst) >= 65536 {
				return nil, errors.New("too many animation cues in one tick")
			}
			ev := cues[i].event
			ev.Entity = id
			dst = append(dst, ev)
		}
		lo += end - start + 1
	}
	return dst, nil
}

// Trace returns one pass in playback order without invoking any game code.
// In a loop the first frame belongs to the start of the next pass.
func (a *Animation) Trace(mode Playback) []Event {
	end := a.end(mode)
	if mode.Loop {
		end = a.cycle(mode) - 1
	}
	events, _ := a.crossed(nil, uuid.UUID{}, -1, end, mode)
	return events
}

// Events is read-only until the next Step. A restored or forked player
// starts empty and emits only cues crossed on the next tick.
func (p *Player) Events() []Event {
	if p == nil {
		return nil
	}
	return p.events
}
