package replicate

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math/bits"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/network/netcode"
)

const (
	// DefaultSnap is the distance at which movement counts as a teleport.
	DefaultSnap = 10

	maxSamples = 32
	maxDrift   = 30 // ticks, before the clock jumps, or two Sends if that is more
)

// ViewConfig describes a [View].
type ViewConfig struct {
	Store  world.Store
	Layout *Layout
	Peer   *netcode.Peer // the session with the server
	// Delay is how many ticks late world.transform is shown. With 0 it is
	// twice the time between two Sends, which hides one lost state.
	Delay int
	// Snap is how far, in metres, something moves between two states before
	// it is put there without a blend. DefaultSnap when 0.
	Snap float32
	// OnOwn, if not nil, gets the components of the player's own entities
	// before they are stored. If it returns true they are not, because the
	// game stores what its [Predictor] says. The value is a pointer to the
	// component, valid during the call.
	OnOwn func(e world.Entity, c core.ComponentID, value any) bool
}

// View keeps a player's world like the part of the server's that the player
// may see. Its methods must be called from the goroutine that runs the
// endpoint and the world.
type View struct {
	cfg ViewConfig
	err error

	newest, have uint64
	owesAnswer   bool
	tick         uint64 // of the newest state
	interval     uint64
	still        uint64 // up to this tick, what did not come did not change or was late
	gap          bool   // a state of the newest tick may be lost
	applied      uint64
	clock        float64 // the tick shown now
	news         bool    // a newer tick came since the last Step

	remotes map[uint64]*remote // by the server's number
	byID    map[uuid.UUID]*remote
	values  []any // one of each component, to decode into
	buf     []byte
}

type remote struct {
	id      uuid.UUID
	e       world.Entity
	made    bool // by the View, not by the scene
	owned   bool
	secrets bool // it was the player's own, now or before
	samples []sample
}

type sample struct {
	tick uint64
	t    world.Transform
}

// NewView returns a view that has seen nothing yet.
func NewView(config ViewConfig) (*View, error) {
	switch {
	case config.Store == nil || config.Layout == nil || config.Peer == nil:
		return nil, errors.New("replicate: a view needs a Store, a Layout and a Peer")
	case config.Delay < 0 || !(config.Snap >= 0):
		return nil, errors.New("replicate: Delay and Snap must not be negative")
	}
	if config.Snap == 0 {
		config.Snap = DefaultSnap
	}
	v := &View{cfg: config, remotes: map[uint64]*remote{}, byID: map[uuid.UUID]*remote{}}
	for _, ct := range config.Layout.types {
		v.values = append(v.values, ct.New())
	}
	return v, nil
}

// Tick returns the server's tick in the newest state, 0 before the first.
func (v *View) Tick() uint64 { return v.tick }

// Applied returns the tick of the last command that the newest state includes.
// It is false until the server has taken one.
func (v *View) Applied() (tick uint64, ok bool) { return v.applied - 1, v.applied > 0 }

// Len returns how many entities the server shows now.
func (v *View) Len() int { return len(v.byID) }

// Owned reports whether an entity is the player's own.
func (v *View) Owned(e world.Entity) bool {
	r := v.byID[v.cfg.Store.ID(e)]
	return r != nil && r.owned
}

// Receive brings the world up to date with the states that have arrived. Call
// it after the endpoint's Poll, and not while systems run at the same time: it
// creates and destroys entities. An error ends the view.
func (v *View) Receive() error {
	for v.err == nil {
		b, ok := v.cfg.Peer.RecvState()
		if !ok {
			break
		}
		v.err = v.receive(b)
	}
	return v.err
}

func (v *View) receive(b []byte) error {
	r := reader{b: b}
	print, seq, tick, interval, applied := r.print(), r.number(), r.number(), r.number(), r.number()
	switch {
	case r.bad || seq == 0:
		return ErrMalformed
	case print != v.cfg.Layout.print:
		// The answer tells the server, which closes the session.
		v.owesAnswer = true
		v.Send()
		return ErrLayout
	case seq <= v.newest:
		return nil // a later one was taken, and the server sends this again
	}
	if by := seq - v.newest; by < haveBits {
		v.have <<= by
	} else {
		v.have = 0
	}
	v.have |= 1
	first := v.newest == 0
	v.follow(seq, tick, max(interval, 1))
	v.newest, v.owesAnswer = seq, true
	v.news = v.news || tick > v.tick
	v.tick, v.interval = max(v.tick, tick), max(interval, 1)
	if applied > 0 {
		v.applied = applied
	}
	if first {
		v.clock = v.target()
	}
	for len(r.b) > 0 {
		if err := v.record(&r); err != nil {
			return err
		}
	}
	return nil
}

// follow keeps still up to date for a state that arrived after newest. A Send
// may take several states, all with its tick.
func (v *View) follow(seq, tick, interval uint64) {
	lost := v.newest > 0 && seq != v.newest+1
	if tick <= v.tick {
		v.gap = v.gap || lost
		return
	}
	if !lost && !v.gap {
		v.still = v.tick
	}
	// Without a whole Send missing, the lost one is of this or the last.
	v.gap = lost && tick <= v.tick+interval
}

func (v *View) record(r *reader) error {
	head := r.number()
	number, late, kind := head>>3, head&4 != 0, head&3
	it := v.remotes[number]
	if kind != recordUpdate {
		var id uuid.UUID
		copy(id[:], r.take(len(id)))
		owned := r.take(1)
		if r.bad || id == (uuid.UUID{}) {
			return ErrMalformed
		}
		if kind != recordShow {
			v.drop(number, id, kind == recordGone)
			return nil
		}
		if it == nil {
			var err error
			if it, err = v.meet(number, id); err != nil {
				return err
			}
		}
		if it.owned = owned[0] != 0; it.owned {
			it.samples, it.secrets = nil, true
		}
	}
	mask := r.number()
	if r.bad || it == nil || bits.Len64(mask) > len(v.values) {
		return ErrMalformed
	}
	parent := v.parent(it)
	for ; mask != 0; mask &= mask - 1 {
		size := r.number()
		if size > netcode.MaxState {
			return ErrMalformed
		}
		var b []byte
		if size > 0 {
			b = r.take(int(size - 1))
		}
		if r.bad {
			return ErrMalformed
		}
		if err := v.value(it, bits.TrailingZeros64(mask), size > 0, late, b); err != nil {
			return err
		}
	}
	if v.parent(it) != parent {
		v.settle(it)
	}
	return nil
}

// parent returns the ID of the entity's parent, or the nil UUID.
func (v *View) parent(it *remote) uuid.UUID {
	i := v.cfg.Layout.parent
	if i < 0 {
		return uuid.UUID{}
	}
	p, ok := v.cfg.Store.Get(it.e, v.cfg.Layout.types[i].ID()).(*world.Parent)
	if !ok || p == nil {
		return uuid.UUID{}
	}
	return p.Entity
}

// settle puts an entity that got another parent at its newest place. The
// places before that are relative to the old parent.
func (v *View) settle(it *remote) {
	n := len(it.samples)
	if n == 0 {
		return
	}
	s := v.cfg.Store
	it.samples = append(it.samples[:0], it.samples[n-1])
	if p, ok := s.Get(it.e, v.cfg.Layout.types[v.cfg.Layout.transform].ID()).(*world.Transform); ok && p != nil {
		*p = it.samples[0].t
		_ = s.Teleport(it.e)
		s.Touch()
	}
}

func (v *View) meet(number uint64, id uuid.UUID) (*remote, error) {
	s := v.cfg.Store
	it := &remote{id: id}
	if old := v.byID[id]; old != nil {
		// Another entity with the same ID, or one tracked again: the old
		// number's end is still under way.
		if old.made && s.Alive(old.e) {
			if err := s.Destroy(old.e); err != nil {
				return nil, err
			}
		}
	}
	if e, ok := s.Lookup(id); ok {
		it.e = e
	} else {
		e, err := s.Spawn(id)
		if err != nil {
			return nil, err
		}
		it.e, it.made = e, true
	}
	v.remotes[number], v.byID[id] = it, it
	return it, nil
}

// drop ends an entity. One of the scene stays when it is only out of sight.
func (v *View) drop(number uint64, id uuid.UUID, gone bool) {
	s := v.cfg.Store
	it := v.remotes[number]
	delete(v.remotes, number)
	if it == nil {
		if e, ok := s.Lookup(id); ok && gone && v.byID[id] == nil {
			_ = s.Destroy(e) // of the scene, and never seen
		}
		return
	}
	if v.byID[id] != it {
		return // a newer one has taken its place
	}
	delete(v.byID, id)
	if gone || it.made {
		if s.Alive(it.e) {
			_ = s.Destroy(it.e)
		}
		return
	}
	v.strip(it)
}

// strip takes from an entity of the scene what only its owner has. Nobody will
// say when that changes or who owns it by then.
func (v *View) strip(it *remote) {
	if !it.secrets {
		return
	}
	for i, ct := range v.cfg.Layout.types {
		if v.cfg.Layout.ownerOnly[i] && v.cfg.Store.Has(it.e, ct.ID()) {
			_ = v.cfg.Store.Remove(it.e, ct.ID())
		}
	}
}

// value takes one component of an entity.
func (v *View) value(it *remote, i int, present, late bool, b []byte) error {
	s, ct := v.cfg.Store, v.cfg.Layout.types[i]
	if v.byID[it.id] != it || !s.Alive(it.e) {
		return nil // the game destroyed it
	}
	if !present {
		it.samples = drop(it.samples, i == v.cfg.Layout.transform)
		if s.Has(it.e, ct.ID()) {
			if err := s.Remove(it.e, ct.ID()); err != nil {
				return err
			}
		}
		return nil
	}
	ct.Init(v.values[i])
	if err := ct.DecodeState(v.values[i], b, fields); err != nil {
		return fmt.Errorf("%w: %w", ErrMalformed, err)
	}
	if it.owned && v.cfg.OnOwn != nil && v.cfg.OnOwn(it.e, ct.ID(), v.values[i]) {
		return nil
	}
	fresh := !s.Has(it.e, ct.ID())
	if t, ok := v.values[i].(*world.Transform); ok && !it.owned && !fresh {
		v.sample(it, *t, late)
		return nil
	}
	p := s.Get(it.e, ct.ID())
	if fresh {
		var err error
		if p, err = s.Add(it.e, ct.ID()); err != nil {
			return err
		}
	}
	ct.Copy(p, v.values[i])
	s.Touch()
	if i == v.cfg.Layout.parent {
		s.HierarchyChanged()
	}
	if t, ok := v.values[i].(*world.Transform); ok && fresh && !it.owned {
		it.samples = append(it.samples[:0], sample{v.tick, *t})
	}
	return nil
}

func drop(s []sample, all bool) []sample {
	if all {
		return nil
	}
	return s
}

// sample queues a place to move to. With late set it may have moved for longer
// than since the last Send.
func (v *View) sample(it *remote, t world.Transform, late bool) {
	if n := len(it.samples); n == 0 {
		// The scene's own place is as good a start as any.
		if p, ok := v.cfg.Store.Get(it.e, v.cfg.Layout.types[v.cfg.Layout.transform].ID()).(*world.Transform); ok && p != nil {
			it.samples = append(it.samples, sample{v.tick - min(v.interval, v.tick), *p})
		}
	} else {
		// Nothing came up to still because it stood still, unless the server
		// had no room for it. What came after was lost. In both cases it moves
		// on from where it is shown.
		last, from := it.samples[n-1], v.still
		if late {
			from = 0
		}
		if from+v.interval < v.tick {
			from = min(max(from, uint64(max(v.clock, 0))), v.tick-1)
		}
		if last.tick < from {
			it.samples = append(it.samples, sample{from, last.t})
		}
	}
	if n := len(it.samples); n > 0 && it.samples[n-1].tick == v.tick {
		it.samples[n-1].t = t
	} else {
		it.samples = append(it.samples, sample{v.tick, t})
	}
	if n := len(it.samples); n > maxSamples {
		it.samples = append(it.samples[:0], it.samples[n-maxSamples:]...)
	}
}

func (v *View) target() float64 {
	delay := uint64(v.cfg.Delay)
	if delay == 0 {
		delay = 2 * v.interval
	}
	return float64(v.tick) - float64(delay)
}

// Step moves the entities of others on by one tick. Call it once in each fixed
// tick, before the transforms propagate.
func (v *View) Step() {
	if v.newest == 0 {
		return
	}
	// The clock runs with the player's own ticks, a little faster or slower
	// to stay the delay behind the server's. It drifts by up to a Send between
	// two states, and is not wrong only because the next has not come.
	v.clock++
	drift, most := v.target()-v.clock, max(maxDrift, 2*float64(v.interval))
	if drift > most || v.news && drift < -most {
		v.clock = v.target()
	} else {
		v.clock += max(-.1, min(drift*.02, .1))
	}
	v.news = false
	s := v.cfg.Store
	i := v.cfg.Layout.transform
	if i < 0 {
		return
	}
	moved := false
	for _, it := range v.byID {
		if len(it.samples) < 2 || !s.Alive(it.e) {
			continue
		}
		p, ok := s.Get(it.e, v.cfg.Layout.types[i].ID()).(*world.Transform)
		if !ok || p == nil {
			continue
		}
		n := 0
		for n+1 < len(it.samples) && float64(it.samples[n+1].tick) <= v.clock {
			if v.jumps(it.samples[n], it.samples[n+1]) {
				_ = s.Teleport(it.e)
			}
			n++
		}
		it.samples = append(it.samples[:0], it.samples[n:]...)
		a := it.samples[0]
		*p = a.t
		if len(it.samples) > 1 && float64(a.tick) < v.clock && !v.jumps(a, it.samples[1]) {
			b := it.samples[1]
			f := float32((v.clock - float64(a.tick)) / float64(b.tick-a.tick))
			p.Position = a.t.Position.Add(b.t.Position.Sub(a.t.Position).Mul(f))
			p.Scale = a.t.Scale.Add(b.t.Scale.Sub(a.t.Scale).Mul(f))
			to := b.t.Rotation
			if a.t.Rotation.Dot(to) < 0 { // the short way round
				to = to.Scale(-1)
			}
			p.Rotation = mgl32.QuatNlerp(a.t.Rotation, to, f)
		}
		moved = true
	}
	if moved {
		s.Touch()
	}
}

func (v *View) jumps(a, b sample) bool {
	return b.t.Position.Sub(a.t.Position).Len() > v.cfg.Snap
}

// Send tells the server which states arrived. Call it before the endpoint's
// Flush.
func (v *View) Send() {
	if !v.owesAnswer {
		return
	}
	v.owesAnswer = false
	b := binary.BigEndian.AppendUint32(v.buf[:0], v.cfg.Layout.print)
	b = binary.AppendUvarint(b, v.newest)
	v.buf = binary.BigEndian.AppendUint64(b, v.have)
	_ = v.cfg.Peer.SendState(v.buf) // a session that has ended needs none
}

// Clear removes all that the server showed, for when the session has ended.
// Entities of the scene stay, without the OwnerOnly components of the player's
// own.
func (v *View) Clear() {
	for id, it := range v.byID {
		if it.made && v.cfg.Store.Alive(it.e) {
			_ = v.cfg.Store.Destroy(it.e)
		} else if !it.made {
			v.strip(it)
		}
		delete(v.byID, id)
	}
	clear(v.remotes)
}
