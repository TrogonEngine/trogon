package life

import (
	"cmp"
	"errors"
	"fmt"
	"slices"

	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds"
)

// Station is a shared resource for scheduled activities. Each slot is one
// distinct use position on a road. UseSeconds begins on arrival.
type Station struct {
	ID         string
	Slots      []procedural.Cell
	UseSeconds uint32
}

// StationChoice is a substitute for the shift's primary station. A penalty
// of 10 makes a worker prefer the primary unless this saves over ten steps.
type StationChoice struct {
	Station        string
	PenaltySeconds uint16
}

func cloneShifts(in []Shift) []Shift {
	out := slices.Clone(in)
	for i := range out {
		out[i].Alternatives = slices.Clone(in[i].Alternatives)
	}
	return out
}

func (t *Town) validStationShift(s Shift) bool {
	if s.Station == "" {
		return len(s.Alternatives) == 0 && s.NeedSeconds == 0
	}
	if s.Place != "" || t.station(s.Station) == nil {
		return false
	}
	seen := map[string]bool{s.Station: true}
	for _, a := range s.Alternatives {
		if seen[a.Station] || t.station(a.Station) == nil {
			return false
		}
		seen[a.Station] = true
	}
	return true
}

// A waiting resident queues under the primary ID. An allocated resident
// records the physical station, which may be any permitted substitute.
func (s Shift) accepts(b Booking) bool {
	if b.Station == s.Station {
		return true
	}
	return b.Until != 0 && slices.ContainsFunc(s.Alternatives, func(a StationChoice) bool { return a.Station == b.Station })
}

// Booking is a resident's place in a station queue or an exclusive claim.
// Until is the first second the slot is free. A queued resident has no slot.
type Booking struct {
	Station string
	Since   uint64
	Slot    procedural.Cell
	Until   uint64
}

func (b Booking) Waiting() bool { return b.Station != "" && b.Until == 0 }

// UsingStation distinguishes actual use from queuing or walking to a slot.
func (a Actor) UsingStation() bool {
	return a.Booking.Until != 0 && !a.Travelling && a.Position == a.Booking.Slot
}

func cloneStations(stations []Station) []Station {
	out := slices.Clone(stations)
	for i := range out {
		out[i].Slots = slices.Clone(out[i].Slots)
	}
	return out
}

func (t *Town) station(id string) *Station {
	i, ok := slices.BinarySearchFunc(t.stations, id, func(s Station, id string) int { return cmp.Compare(s.ID, id) })
	if !ok {
		return nil
	}
	return &t.stations[i]
}

func (t *Town) initStations(defs []Station) error {
	if !t.opts.Routines || len(defs) == 0 {
		return nil
	}
	t.stations = cloneStations(defs)
	slices.SortFunc(t.stations, func(a, b Station) int { return cmp.Compare(a.ID, b.ID) })
	seen := make(map[procedural.Cell]bool)
	for i, s := range t.stations {
		if s.ID == "" || i > 0 && t.stations[i-1].ID == s.ID || len(s.Slots) == 0 || s.UseSeconds == 0 {
			return fmt.Errorf("life: invalid station %q", s.ID)
		}
		for _, c := range s.Slots {
			if seen[c] || !t.net.Road(c) {
				return fmt.Errorf("life: invalid or duplicate slot %v for %q", c, s.ID)
			}
			seen[c] = true
		}
	}
	return nil
}

func deadline(now uint64, steps int, use uint32) uint64 {
	return now + min(^uint64(0)-now, uint64(steps)+uint64(use))
}

// Reconcile at shift changes, expiry, interruptions and road changes.
// Release all invalid claims before processing the queue. Older requests
// receive credit for their wait, in addition to the need of the shift.
func (t *Town) assignStations(roadsChanged bool) {
	if len(t.stations) == 0 {
		return
	}
	now := t.data.Second
	used := make(map[procedural.Cell]bool)
	type request struct {
		worker *person
		shift  Shift
		credit uint64
	}
	var queue []request
	for i := range t.data.People {
		p := &t.data.People[i]
		shift := p.shift(now)
		id := shift.Station
		b := &p.Booking
		if !shift.accepts(*b) || b.Until != 0 && b.Until <= now {
			p.resetWalk("")
			*b = Booking{}
			if id != "" {
				*b = Booking{Station: id, Since: now}
			}
		}
		if id == "" {
			continue
		}
		if roadsChanged && b.Until != 0 {
			path := t.residentPath(p.At, b.Slot)
			if t.RoadBlocked(b.Slot) || len(path) == 0 {
				*b = Booking{Station: id, Since: now}
			} else if p.At != b.Slot {
				p.route = path[1:]
				b.Until = deadline(now, len(p.route), t.station(b.Station).UseSeconds)
			}
		}
		if b.Waiting() {
			age := now - b.Since
			credit := age + min(^uint64(0)-age, uint64(shift.NeedSeconds))
			queue = append(queue, request{p, shift, credit})
		} else {
			used[b.Slot] = true
		}
	}
	// Stable ties preserve the sorted resident IDs.
	slices.SortStableFunc(queue, func(a, b request) int {
		if a.credit != b.credit {
			return cmp.Compare(b.credit, a.credit)
		}
		return cmp.Compare(a.worker.Booking.Since, b.worker.Booking.Since)
	})
	for _, req := range queue {
		if now == ^uint64(0) {
			continue
		}
		p := req.worker
		// One search from the worker measures the way to every free slot.
		var near *worlds.Distances
		var best procedural.Cell
		var selected *Station
		var bestCost uint64
		consider := func(id string, penalty uint16) {
			s := t.station(id)
			for _, c := range s.Slots {
				if used[c] || t.RoadBlocked(c) {
					continue
				}
				if near == nil {
					near = t.distances(walkKey{to: p.At})
				}
				steps, ok := near.Steps(c)
				if !ok {
					continue
				}
				cost := uint64(steps) + uint64(penalty)
				if selected == nil || cost < bestCost {
					best, bestCost, selected = c, cost, s
				}
			}
		}
		consider(req.shift.Station, 0)
		for _, a := range req.shift.Alternatives {
			consider(a.Station, a.PenaltySeconds)
		}
		if selected == nil {
			continue
		}
		p.route = t.residentPath(p.At, best)[1:]
		p.Booking.Station = selected.ID
		p.Booking.Slot = best
		p.Booking.Until = deadline(now, len(p.route), selected.UseSeconds)
		used[p.Booking.Slot] = true
	}
}

// Advance everyone to the next event affecting access to a station.
// The result is independent of how a caller divides a long time skip.
func (t *Town) advanceStations(end uint64) {
	for t.data.Second < end {
		now := t.data.Second
		until := end
		for i := range t.data.People {
			p := &t.data.People[i]
			until = p.nextChange(now, until)
			if p.Booking.Until != 0 {
				until = min(until, p.Booking.Until)
			}
		}
		reassign := false
		for i := range t.data.People {
			p := &t.data.People[i]
			b := p.Booking
			if b.Station == "" {
				t.travel(p, now, until-now)
			} else if b.Waiting() {
				// Leave the previous user's spot clear between turns.
				home, _ := t.net.Landmark(p.Home)
				if p.At != home.Cell && len(p.route) == 0 && !p.stuck {
					path := t.residentPath(p.At, home.Cell)
					if len(path) > 1 {
						p.route = path[1:]
					} else {
						p.stuck = true
					}
				}
				p.walk(until - now)
			} else {
				p.walk(until - now)
			}
			next := p.shift(until)
			if b.Until == until || !next.accepts(b) || b.Waiting() && p.shift(now).Second != next.Second {
				reassign = true
			}
		}
		t.data.Second = until
		if reassign {
			t.assignStations(false)
		}
	}
}

// Rebuild derived walks without issuing a new lease or changing queue order.
func (t *Town) restoreBookings() error {
	used := make(map[procedural.Cell]bool)
	now := t.data.Second
	for i := range t.data.People {
		p := &t.data.People[i]
		b := p.Booking
		if !p.shift(now).accepts(b) || b.Since > now {
			return errors.New("life: booking outside shift")
		}
		if b.Station == "" {
			if b != (Booking{}) {
				return errors.New("life: orphan booking")
			}
			continue
		}
		s := t.station(b.Station)
		if s == nil || p.Stop != "" || p.Wait != 0 {
			return errors.New("life: invalid station intent")
		}
		if b.Waiting() {
			if b.Slot != (procedural.Cell{}) {
				return errors.New("life: queued resident has a slot")
			}
			continue
		}
		if used[b.Slot] || !slices.Contains(s.Slots, b.Slot) || t.RoadBlocked(b.Slot) || b.Until <= now {
			return errors.New("life: invalid station claim")
		}
		path := t.residentPath(p.At, b.Slot)
		if len(path) == 0 {
			return errors.New("life: unreachable station")
		}
		limit := deadline(now, len(path)-1, s.UseSeconds)
		if b.Until > limit || len(path) > 1 && b.Until != limit {
			return errors.New("life: invalid station deadline")
		}
		p.route = path[1:]
		used[b.Slot] = true
	}
	return nil
}
