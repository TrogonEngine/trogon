// Package life adds opt-in routines, roaming, local errands and persistent
// item instances to a generated road network. Use NewPlugin with the
// engine scheduler, or drive a standalone Town with Step and Advance.
package life

import (
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"slices"
	"strconv"

	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

// Options is per campaign. Its zero value enables nothing.
type Options struct {
	Routines, Roaming, Errands, PersistentDrops bool
}

var ErrDisabled = errors.New("life: feature disabled")

const Day = 86400

// Shift starts at Second of the day and lasts until the next shift.
// Set Place to a landmark or Station to a shared resource. Leaving both
// empty permits roaming or resting in place.
type Shift struct {
	Second          int
	Activity, Place string
	Station         string
	// NeedSeconds adds a fixed amount of waiting credit for this shift.
	// Alternatives compete with Station by walking time plus penalty.
	NeedSeconds  uint16          `json:",omitempty"`
	Alternatives []StationChoice `json:",omitempty"`
}

// Resident is authored data. Shifts are in ascending order, wrapping at midnight.
type Resident struct {
	ID, Home string
	Shifts   []Shift
	// Shelters lists fallback landmarks for Respond and Alert. The closest
	// open one by road wins, with ties decided by list order.
	Shelters []string `json:",omitempty"`
	// Empty RoamPlaces allows all landmarks. A zero rest uses 15 seconds.
	RoamPlaces  []string
	RoamRadius  uint16 // maximum distance from home in cells during free time, zero is unlimited
	RestSeconds uint16
}

// Actor is a detached view. Position is on a road even while travelling.
type Actor struct {
	ID, Activity, Destination string
	Position, Previous        procedural.Cell
	Booking                   Booking
	Travelling                bool // wait for arrival before starting the destination activity
}

type state struct {
	Second            uint64
	SubTick, TickRate int
	People            []person
	Objects           []Item
	Flights           []flight
	Jobs              []Errand
	Closed            []procedural.Cell
	Interior          string
}

type person struct {
	Resident
	At, Previous procedural.Cell
	// Keep the fields read on each walking tick together. The route and
	// deadline are derived, so the serialized field order is unchanged.
	route            []procedural.Cell
	until            uint64 // exclusive shift or response boundary
	action           byte
	stuck            bool // failed search, invalidated on intent or road changes
	Stop             string
	Visit            uint64
	Wait             int
	ResponseUntil    uint64
	Response, Refuge string
	Fallback         string `json:",omitempty"`
	Booking          Booking
}

// Town owns the campaign state independently of loaded scenes.
// The road network must remain unchanged during its lifetime.
type Town struct {
	net            *worlds.Network
	opts           Options
	data           state
	region         procedural.Region
	stations       []Station
	interiors      []Interior
	passage        PassageProbe
	indoorRegion   procedural.Region
	space          physics.Space
	throwMask      uint32
	cleanupSeconds uint32
	// Derived, per-world ECS caches. Kept out of saves and hashes.
	projection *projection
	itemsDirty bool
	objects    objectIndex
	walks      *walkCache
	// Independent residents outside awake are settled through idleUntil.
	// A zero deadline requests a full scan after an external change.
	idleUntil uint64
	awake     []int
}

// New binds a generated network, or nil when all features are off.
// Disabled routine definitions are ignored.
func New(net *worlds.Network, opts Options, residents []Resident) (*Town, error) {
	return NewAt(net, opts, residents, 0)
}

// NewAt starts at an absolute game second with everyone at home. Use this
// for a fresh campaign that starts at a particular hour without replaying
// earlier days. The zero option set still creates an inert town.
func NewAt(net *worlds.Network, opts Options, residents []Resident, start uint64) (*Town, error) {
	return NewCampaign(Config{Network: net, Options: opts, Residents: residents, StartSecond: start})
}

// NewCampaign builds a standalone campaign with the same data as NewPlugin.
// For standalone use, drive time with Step or Advance. WorldName and OnSpawn
// only apply to the engine plugin. Leave ThrowMask zero in standalone mode.
func NewCampaign(cfg Config) (*Town, error) {
	return newCampaign(cfg, nil)
}

func newCampaign(cfg Config, space physics.Space) (*Town, error) {
	net, opts := cfg.Network, cfg.Options
	t := &Town{net: net, opts: opts, passage: cfg.Passage}
	if opts == (Options{}) {
		return t, nil
	}
	if opts.PersistentDrops {
		t.cleanupSeconds = cfg.AbandonedLifetime
	}
	if t.clockRuns() {
		t.data.Second = cfg.StartSecond
	}
	if net == nil || len(net.Landmarks) == 0 {
		return nil, errors.New("life: expected a generated network")
	}
	if opts.PersistentDrops && cfg.ThrowMask != 0 {
		if space == nil {
			return nil, errors.New("life: ThrowMask requires the physics plugin")
		}
		t.space, t.throwMask = space, cfg.ThrowMask
	}
	t.region = net.Region
	if err := t.initInteriors(cfg.Interiors); err != nil {
		return nil, err
	}
	if err := t.initStations(cfg.Stations); err != nil {
		return nil, err
	}
	for _, r := range cfg.Residents {
		home, ok := net.Landmark(r.Home)
		if r.ID == "" || r.ID == Player || !ok {
			return nil, fmt.Errorf("life: invalid resident or home for %q", r.ID)
		}
		if !opts.Routines {
			r.Shifts = nil
			r.Shelters = nil
		}
		seen := map[string]bool{}
		for _, name := range r.Shelters {
			if _, ok := net.Landmark(name); !ok || seen[name] {
				return nil, fmt.Errorf("life: invalid or duplicate shelter %q for %s", name, r.ID)
			}
			seen[name] = true
		}
		r.Shelters = slices.Clone(r.Shelters)
		for i, s := range r.Shifts {
			if !t.validStationShift(s) {
				return nil, fmt.Errorf("life: invalid station %q in shift %d for %s", s.Station, i, r.ID)
			}
			_, known := net.Landmark(s.Place)
			if s.Second < 0 || s.Second >= Day || s.Activity == "" || (i > 0 && r.Shifts[i-1].Second >= s.Second) || (s.Place != "" && !known) {
				return nil, fmt.Errorf("life: invalid shift %d for %s", i, r.ID)
			}
		}
		if !opts.Roaming {
			r.RoamPlaces, r.RestSeconds, r.RoamRadius = nil, 0, 0
		}
		for _, name := range r.RoamPlaces {
			if _, ok := net.Landmark(name); !ok {
				return nil, fmt.Errorf("life: invalid roaming destination %q for %s", name, r.ID)
			}
		}
		r.RoamPlaces = slices.Clone(r.RoamPlaces)
		r.Shifts = cloneShifts(r.Shifts)
		t.data.People = append(t.data.People, person{Resident: r, At: home.Cell, Previous: home.Cell})
	}
	slices.SortFunc(t.data.People, comparePeople)
	for i, p := range t.data.People {
		if i > 0 && t.data.People[i-1].ID == p.ID {
			return nil, fmt.Errorf("life: duplicate resident %q", p.ID)
		}
	}
	if opts.PersistentDrops {
		if err := t.loadObjects(slices.Clone(cfg.Items)); err != nil {
			return nil, err
		}
	}
	t.assignStations(false)
	return t, nil
}

func comparePeople(a, b person) int {
	return cmp.Compare(a.ID, b.ID)
}

func (t *Town) resident(id string) *person {
	i, ok := slices.BinarySearchFunc(t.data.People, person{Resident: Resident{ID: id}}, comparePeople)
	if !ok {
		return nil
	}
	return &t.data.People[i]
}

// Respond temporarily interrupts a routine, for example on a fire or alarm.
// The host chooses which residents sensed the event. An expired interruption
// yields to the current schedule, even if a shift changed while away.
func (t *Town) Respond(id, activity, place string, seconds uint32) error {
	if !t.opts.Routines {
		return ErrDisabled
	}
	p := t.resident(id)
	_, known := t.net.Landmark(place)
	end := t.data.Second + uint64(seconds)
	if p == nil || !known || activity == "" || end <= t.data.Second {
		return errors.New("life: invalid response")
	}
	t.interrupt(p, activity, place, end)
	t.assignStations(false)
	return nil
}

func (t *Town) interrupt(p *person, activity, place string, end uint64) {
	t.idleUntil = 0
	p.ResponseUntil = end
	p.Response = activity
	p.Refuge = place
	t.planRefuge(p)
}

// Consider alternatives only at the start of an interruption or after a
// road change. A restored walk keeps its original choice. When cut off
// from every shelter, wait for a route to open with the primary as goal.
func (t *Town) planRefuge(p *person) {
	p.Fallback = ""
	p.resetWalk(p.Refuge)
	if len(p.Shelters) == 0 || len(t.data.Closed) == 0 {
		return
	}
	distance := func(name string) int {
		l, _ := t.net.Landmark(name)
		// A route from a closed starting cell to itself is valid for
		// navigation, but the landmark cannot serve as a shelter.
		if t.RoadBlocked(l.Cell) {
			return 0
		}
		return len(t.residentPath(p.At, l.Cell))
	}
	if distance(p.Refuge) > 0 {
		return
	}
	best := 0
	for _, name := range p.Shelters {
		if n := distance(name); n > 0 && (best == 0 || n < best) {
			best, p.Fallback = n, name
		}
	}
	if p.Fallback != "" {
		p.Stop = p.Fallback
	}
}

// Alert interrupts all residents inside a region, including unloaded ones.
// An empty refuge sends each resident home. The schedule resumes at expiry.
func (t *Town) Alert(area procedural.Region, activity, refuge string, seconds uint32) (int, error) {
	if !t.opts.Routines {
		return 0, ErrDisabled
	}
	if _, known := t.net.Landmark(refuge); refuge != "" && !known || activity == "" || t.data.Second+uint64(seconds) <= t.data.Second {
		return 0, errors.New("life: invalid alert")
	}
	count := 0
	for i := range t.data.People {
		p := &t.data.People[i]
		if !contains(area, p.At) {
			continue
		}
		dest := refuge
		if dest == "" {
			dest = p.Home
		}
		t.interrupt(p, activity, dest, t.data.Second+uint64(seconds))
		count++
	}
	if count != 0 {
		t.assignStations(false)
	}
	return count, nil
}

func (p *person) rest() int {
	if p.RestSeconds == 0 {
		return 15
	}
	return int(p.RestSeconds)
}

func (p *person) shift(now uint64) Shift {
	if now < p.ResponseUntil {
		if p.Fallback != "" {
			return Shift{Place: p.Fallback, Activity: p.Response}
		}
		return Shift{Place: p.Refuge, Activity: p.Response}
	}
	if len(p.Shifts) == 0 {
		return Shift{Activity: "idle"}
	}
	for i := len(p.Shifts) - 1; i >= 0; i-- {
		if p.Shifts[i].Second <= int(now%Day) {
			return p.Shifts[i]
		}
	}
	return p.Shifts[len(p.Shifts)-1]
}

// Lookup returns the active intent and current cell, including offscreen residents.
func (t *Town) Lookup(id string) (Actor, bool) {
	p := t.resident(id)
	if p == nil {
		return Actor{}, false
	}
	s := p.shift(t.data.Second)
	if s.Station != "" {
		return Actor{ID: p.ID, Activity: s.Activity, Position: p.At, Previous: p.Previous, Booking: p.Booking,
			Travelling: p.Booking.Until != 0 && p.At != p.Booking.Slot}, true
	}
	if s.Place == "" && t.opts.Roaming {
		s.Place = p.Stop
		s.Activity = "roam"
	}
	dest, known := t.net.Landmark(s.Place)
	return Actor{ID: p.ID, Activity: s.Activity, Destination: s.Place, Position: p.At, Previous: p.Previous,
		Travelling: p.Previous != p.At || known && dest.Cell != p.At}, true
}

func roamPrefix(buf []byte, seed, visit uint64) []byte {
	buf = strconv.AppendUint(buf, seed, 10)
	buf = append(buf, '/')
	buf = strconv.AppendUint(buf, visit, 10)
	return append(buf, '/')
}

// Preserve the original decimal seed/visit/ID stream byte-for-byte.
func roamHash(seed, visit uint64, id string) uint64 {
	var prefix [42]byte // two 20-digit uint64s and two separators
	h := fnv.New64a()
	h.Write(roamPrefix(prefix[:0], seed, visit))
	h.Write([]byte(id))
	return h.Sum64()
}

// choose picks a different reachable landmark without a shared random stream.
func (t *Town) choose(p *person) (string, []procedural.Cell) {
	n := len(t.net.Landmarks)
	if len(p.RoamPlaces) > 0 {
		n = len(p.RoamPlaces)
	}
	start := int(roamHash(t.net.Seed, p.Visit, p.ID) % uint64(n))
	for i := range n {
		var l worlds.Landmark
		if len(p.RoamPlaces) > 0 {
			l, _ = t.net.Landmark(p.RoamPlaces[(start+i)%n])
		} else {
			l = t.net.Landmarks[(start+i)%n]
		}
		if l.Cell != p.At {
			path := t.walkPath(p, l.Cell, true)
			if len(path) > 1 {
				p.Visit++
				return l.Name, path[1:]
			}
		}
	}
	return "", nil
}

// nextChange bounds a batch at a shift boundary or at the end of an
// interruption. A shift that spans midnight continues until the first
// shift of the following day.
func (p *person) nextChange(now, end uint64) uint64 {
	if now < p.ResponseUntil {
		return min(end, p.ResponseUntil)
	}
	if len(p.Shifts) < 2 {
		return end
	}
	second := int(now % Day)
	delta := Day - second + p.Shifts[0].Second
	for _, s := range p.Shifts {
		if s.Second > second {
			delta = s.Second - second
			break
		}
	}
	return now + min(end-now, uint64(delta))
}

// Advance moves at one road edge per game second. Independent walks are
// batched by route. Shared stations synchronize at shifts and lease expiry.
func (t *Town) Advance(seconds uint32) {
	if seconds == 0 {
		return
	}
	t.advanceFlights(0, seconds)
	t.data.SubTick, t.data.TickRate = 0, 0
	t.advance(seconds, false)
}

func (t *Town) resetInterpolation() {
	for i := range t.data.People {
		p := &t.data.People[i]
		p.Previous = p.At
	}
}

func (t *Town) advance(seconds uint32, tick bool) {
	if t.projection != nil {
		t.projection.liveReady = false
	}
	if !t.clockRuns() {
		t.resetInterpolation()
		return
	}
	end := t.data.Second + min(uint64(seconds), ^uint64(0)-t.data.Second)
	t.cleanup(end)
	if len(t.stations) != 0 || !t.opts.Routines && !t.opts.Roaming {
		if tick {
			t.resetInterpolation()
		}
		if len(t.stations) != 0 {
			t.advanceStations(end)
		} else {
			t.data.Second = end
		}
		if !tick {
			t.resetInterpolation()
		}
		return
	}
	if end > t.idleUntil || len(t.awake) != 0 {
		t.advanceIndependent(end, tick)
	}
	t.data.Second = end
}

// A resident with a pending interpolation still needs one stationary tick.
// Once settled, the itinerary proves no further change until the next shift
// or response boundary. Dense populations use the ordinary ordered scan.
func (t *Town) advanceIndependent(end uint64, tick bool) {
	now := t.data.Second
	one := tick && end > now && end-now == 1
	wake := t.idleUntil
	full := end > wake
	n := len(t.awake)
	if full {
		n = len(t.data.People)
		wake = ^uint64(0)
	}
	// Keep indices sorted by compacting in place, never writing ahead of
	// the current index. Cap bookkeeping at half the population.
	limit := len(t.data.People) / 2
	next := t.awake[:0]
	for j := range n {
		i := j
		if !full {
			i = t.awake[j]
		}
		p := &t.data.People[i]
		if tick {
			p.Previous = p.At
		}
		// The interior of a prepared walk has no decisions, even on the
		// last second before a new shift. Leave arrivals, pauses, expired
		// plans and multi-second jumps to the general transition.
		if one && now < p.until && len(p.route) > 1 && (p.action == follow || p.action == roam) {
			p.At = p.route[0]
			p.route = p.route[1:]
		} else {
			t.advancePerson(p, now, end)
		}
		if !tick {
			p.Previous = p.At
		}
		if wake != 0 {
			switch {
			case p.action == stay && p.until > end && p.Previous == p.At:
				wake = min(wake, p.until)
			case len(next) < limit:
				next = append(next, i)
			default:
				wake = 0
			}
		}
	}
	t.idleUntil, t.awake = wake, next
}

func (t *Town) travel(p *person, now, seconds uint64) {
	target := p.shift(now).Place
	free := target == "" && t.opts.Roaming
	// A return to roaming range can share a goal with the next shift,
	// but its cached walk stops at the radius instead of the landmark.
	if now > 0 && t.opts.Roaming && (p.shift(now-1).Place == "") != free {
		p.resetWalk(target)
	}
	if free && p.RoamRadius > 0 && !p.stuck {
		seconds = t.returnToRange(p, seconds)
	}
	if !free && p.Stop != target {
		p.resetWalk(target)
	}
	for seconds > 0 && !p.stuck {
		if free {
			pause := min(seconds, uint64(p.Wait))
			p.Wait -= int(pause)
			seconds -= pause
			if seconds == 0 {
				return
			}
		}
		// Reconstruct the remaining path after restore or a gate change.
		// Keep the goal if reachable, otherwise try other free-time stops.
		if len(p.route) == 0 && p.Stop != "" {
			l, _ := t.net.Landmark(p.Stop)
			if l.Cell == p.At && !free {
				return
			}
			if l.Cell != p.At {
				if path := t.walkPath(p, l.Cell, free); len(path) > 1 {
					p.route = path[1:]
				}
			}
		}
		if len(p.route) == 0 && free {
			p.Stop, p.route = t.choose(p)
		}
		if len(p.route) == 0 {
			p.stuck = free || p.Stop != ""
			return
		}
		seconds -= p.walk(seconds)
		if len(p.route) == 0 {
			if !free {
				return
			}
			p.Wait = p.rest()
		}
	}
}

func (p *person) resetWalk(stop string) {
	p.until = 0
	p.Stop, p.route, p.Wait, p.stuck = stop, nil, 0, false
}

func (p *person) walk(seconds uint64) uint64 {
	steps := min(seconds, uint64(len(p.route)))
	if steps > 0 {
		p.At = p.route[steps-1]
		p.route = p.route[steps:]
	}
	return steps
}

// Save returns an independent snapshot for the game's save slot.
func (t *Town) Save() ([]byte, error) {
	d := t.data
	if t.objects.unordered {
		d.Objects = slices.Clone(d.Objects)
		slices.SortFunc(d.Objects, compareItems)
	}
	payload, err := json.Marshal(d)
	if err != nil {
		return nil, err
	}
	return json.Marshal(snapshot{World: t.identity(), Data: d, Checksum: sha256.Sum256(payload)})
}

type snapshot struct {
	World    [32]byte
	Checksum [32]byte
	Data     state
}

func (t *Town) identity() [32]byte {
	h := sha256.New()
	e := json.NewEncoder(h)
	_ = e.Encode(t.opts)
	_ = e.Encode(t.stations)
	_ = e.Encode(t.interiors)
	_ = e.Encode(t.throwMask)
	_ = e.Encode(t.cleanupSeconds)
	if t.opts != (Options{}) {
		_ = e.Encode(t.net.Seed)
		_ = e.Encode(t.net.Region)
		_ = e.Encode(t.net.Landmarks)
		_ = e.Encode(t.net.Roads)
		// Ground changes affect thrown objects even when road paths agree.
		if t.opts.PersistentDrops {
			region := t.net.Region
			var b [4]byte
			for z := region.MinZ; z < region.MaxZ; z++ {
				for x := region.MinX; x < region.MaxX; x++ {
					height, _, _ := t.net.Ground(procedural.Cell{X: x, Z: z})
					binary.LittleEndian.PutUint32(b[:], uint32(height))
					h.Write(b[:])
				}
			}
		}
	}
	for _, p := range t.data.People {
		_ = e.Encode(p.Resident)
	}
	return [32]byte(h.Sum(nil))
}

// Time returns elapsed game seconds.
func (t *Town) Time() uint64 { return t.data.Second }

// Restore validates all records before replacing the live state.
// Load against the same network, resident definitions and feature selection.
func (t *Town) Restore(blob []byte) error {
	var saved snapshot
	if err := json.Unmarshal(blob, &saved); err != nil {
		return err
	}
	d := saved.Data
	payload, err := json.Marshal(d)
	if err != nil || sha256.Sum256(payload) != saved.Checksum {
		return errors.New("life: damaged snapshot")
	}
	if saved.World != t.identity() || len(d.People) != len(t.data.People) || (!t.opts.Errands && len(d.Jobs) > 0) {
		return errors.New("life: incompatible snapshot")
	}
	if d.TickRate < 0 || d.TickRate > 10000 || d.SubTick < 0 || d.SubTick >= max(d.TickRate, 1) {
		return errors.New("life: invalid clock")
	}
	next := &Town{net: t.net, opts: t.opts, data: d, stations: t.stations, interiors: t.interiors, throwMask: t.throwMask, cleanupSeconds: t.cleanupSeconds}
	next.data.Objects = nil
	if d.Interior != "" && t.interior(d.Interior) == nil {
		return errors.New("life: missing active interior")
	}
	if err := next.validateClosures(); err != nil {
		return err
	}
	if next.identity() != saved.World {
		return errors.New("life: changed resident definitions")
	}
	for _, p := range d.People {
		if !t.net.Road(p.At) || !t.net.Road(p.Previous) || !adjacent(p.At, p.Previous) || p.Wait < 0 || p.Wait > p.rest() {
			return errors.New("life: invalid resident position or wait")
		}
		if p.ResponseUntil != 0 {
			if _, ok := t.net.Landmark(p.Refuge); !ok || p.Response == "" || !t.opts.Routines {
				return errors.New("life: invalid response")
			}
		}
		if p.Fallback != "" && (p.ResponseUntil == 0 || p.Fallback == p.Refuge || !slices.Contains(p.Shelters, p.Fallback)) {
			return errors.New("life: invalid fallback shelter")
		}
		if p.Stop != "" {
			if _, ok := t.net.Landmark(p.Stop); !ok {
				return errors.New("life: missing destination")
			}
		}
	}
	if err := next.restoreBookings(); err != nil {
		return err
	}
	if err := next.loadObjects(d.Objects); err != nil {
		return err
	}
	if err := next.validateFlights(); err != nil {
		return err
	}
	seen := make(map[string]bool)
	for _, j := range d.Jobs {
		if seen[j.From] || (j.From == j.To) != (j.ItemID != "") || next.resident(j.From) == nil || next.resident(j.To) == nil || j.Day > d.Second/Day {
			return errors.New("life: invalid errand")
		}
		if j.ItemID != "" {
			it := next.item(j.ItemID)
			if it == nil || it.Protected || it.Owner != j.From || !j.Done && it.Holder == j.From {
				return errors.New("life: invalid recovery")
			}
		}
		seen[j.From] = true
	}
	if t.data.Interior != d.Interior {
		t.indoorRegion = procedural.Region{}
		if in := t.interior(d.Interior); in != nil {
			t.indoorRegion = in.bounds()
		}
	}
	t.itemsDirty = true
	if t.objects.hashes != nil && len(next.data.Objects) > 0 {
		next.objectHash()
	}
	t.data, t.objects = next.data, next.objects
	t.walks = nil
	t.idleUntil = 0
	return nil
}
