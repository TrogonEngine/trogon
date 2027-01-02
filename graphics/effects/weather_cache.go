package effects

import (
	"math"
	"sync"
	"unsafe"

	"github.com/go-gl/mathgl/mgl32"
)

// WeatherCache makes steady playback of a Play with [Weather] cheap. It keeps
// how far each live particle got, so a frame continues a flight instead of
// repeating it from birth. The picture is the same with and without a cache:
// after a seek or a change of the play, flights are repeated as needed.
//
// The zero value is ready to use. Give each Play its own and keep it for as
// long as the play lasts. It grows to about 128 bytes per particle of
// [System.Peak]. Sharing one is safe, also between goroutines, but slow.
//
// Replacing Weather.Flow or Weather.Height is noticed. A change to what they
// read, such as edited terrain or a new wind setting, is not: call Reset then.
// A function made anew for each frame, such as a method value or a closure,
// counts as replaced and gains nothing.
type WeatherCache struct {
	mu           sync.Mutex
	epoch        uint64 // Trails of another epoch are void.
	flow, height unsafe.Pointer
	sources      []sourceTrails
}

// Reset forgets every flight. Call it after changing anything that Flow or
// Height read, and not from within them.
func (c *WeatherCache) Reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.epoch++
}

// begin prepares the cache for a frame of n sources, and reports false when
// another frame is using it. End a frame with c.mu.Unlock.
func (c *WeatherCache) begin(w *Weather, n int) bool {
	if !c.mu.TryLock() {
		return false
	}
	// A func value points to its closure. Go cannot compare two of them, but
	// the pointers held here keep the old closures from being reused.
	flow, height := *(*unsafe.Pointer)(unsafe.Pointer(&w.Flow)), *(*unsafe.Pointer)(unsafe.Pointer(&w.Height))
	if c.epoch == 0 || flow != c.flow || height != c.height {
		c.epoch++
		c.flow, c.height = flow, height
	}
	if len(c.sources) != n {
		c.sources = make([]sourceTrails, n)
	}
	return true
}

// sourceTrails holds the trails of one source. The live particles of the
// stream and of the bursts each have a slot of their own, reused in turn.
type sourceTrails struct {
	source                 *Source
	epoch                  uint64
	stream, bursts, cycles int
	trails                 []trail
}

// bind points the trails at a source, dropping those of another one.
func (st *sourceTrails) bind(s *Source, epoch uint64) {
	st.epoch = epoch
	if st.source == s {
		return
	}
	life := uint64(math.Ceil(s.maxLife()))
	full, rest := life/s.period(), life%s.period()
	cycles, count := full+1, uint64(s.Count)
	stream := full*count + min(count, count*min(rest, uint64(s.Duration))/uint64(s.Duration)+1)
	if s.Loops > 0 {
		cycles = min(cycles, uint64(s.Loops))
		stream = min(stream, uint64(s.Loops)*count)
	}
	st.source, st.stream, st.bursts, st.cycles = s, int(stream), s.perCycle()-s.Count, int(cycles)
	n := st.stream + st.bursts*st.cycles
	if cap(st.trails) < n {
		st.trails = make([]trail, n)
		return
	}
	st.trails = st.trails[:n]
	clear(st.trails)
}

// ofStream and ofBurst return the slot of a particle. Two particles sharing
// one would only cost time, as each trail checks whose it is.
func (st *sourceTrails) ofStream(cycle uint64, index int) *trail {
	return &st.trails[(cycle*uint64(st.source.Count)+uint64(index))%uint64(st.stream)]
}

func (st *sourceTrails) ofBurst(cycle uint64, index int) *trail {
	return &st.trails[st.stream+int(cycle%uint64(st.cycles))*st.bursts+index]
}

// trail is how far one particle was followed: whole steps only, since the
// last step of a frame ends at the time of that frame.
type trail struct {
	// With the source, these settle everything about a flight but the weather.
	seed  uint64
	born  float64
	epoch uint64
	pose  [7]uint32 // Bits, so that -0 differs from 0.

	stage trailStage
	steps uint16 // Completed steps.
	// position and drift are those after the completed steps. Once struck,
	// position is the contact point.
	position, drift vec3
	contact         float64 // Seconds from birth to the contact.
	normal          mgl32.Vec3
	radius          float32 // Ripple radius that normal was measured for.
}

type trailStage uint8

const (
	flying trailStage = iota
	buried            // Born on or below the ground.
	landed            // Touches the ground in the step after the completed ones.
	struck            // Landed, with the contact solved.
)

// own makes the trail that of the given particle, new if it was not already.
func (tr *trail) own(seed rng, born float64, at Pose, epoch uint64) {
	bits := math.Float32bits
	p, q := at.Position, at.Rotation
	pose := [7]uint32{bits(p[0]), bits(p[1]), bits(p[2]), bits(q.W), bits(q.V[0]), bits(q.V[1]), bits(q.V[2])}
	if tr.seed != uint64(seed) || tr.born != born || tr.epoch != epoch || tr.pose != pose {
		*tr = trail{seed: uint64(seed), born: born, epoch: epoch, pose: pose}
	}
}

// reaches reports whether a full replay up to t would pass through the state
// of the trail. A replay that ends exactly on a step does not begin the next.
func (tr *trail) reaches(t, step float64) bool {
	switch tr.stage {
	case buried:
		return true
	case landed, struck:
		return t >= float64(int(tr.steps)+1)*step
	}
	return tr.steps > 0 && t > float64(tr.steps)*step
}
