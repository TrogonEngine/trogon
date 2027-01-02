//god3:sim

package main

import (
	_ "embed"
	"encoding/binary"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/simulation/ai/act"
	"github.com/trogonengine/trogon/simulation/ai/behave"
	"github.com/trogonengine/trogon/simulation/ai/sense"
	nav "github.com/trogonengine/trogon/simulation/navigation"
	physicsplugin "github.com/trogonengine/trogon/simulation/physics"
)

const (
	rate = 60
	cell = .5 // metres
	eyes = 1.6
)

//go:embed guard.json
var guardFile []byte

// walls are in cells. They become both colliders and blocked ground.
func walls() []nav.Rect {
	wall := func(x0, z0, x1, z1 int) nav.Rect {
		return nav.Rect{Min: nav.Cell{X: x0, Z: z0}, Max: nav.Cell{X: x1, Z: z1}}
	}
	return []nav.Rect{
		wall(24, 8, 24, 32),  // between the guard's room and the store, open to the north
		wall(36, 8, 36, 32),  // behind the store
		wall(37, 16, 43, 16), // in the back room
		wall(0, 32, 43, 32),  // the yard is to the south
	}
}

// The player does not react to anything: it is where the script says.
type mark struct {
	tick uint64
	at   mgl32.Vec3
}

// The player hides in the back room and throws a stone into the store.
const stoneTick = 300

func stone() mgl32.Vec3 { return mgl32.Vec3{14, 0, 11} }

func script() []mark {
	return []mark{
		{0, mgl32.Vec3{21, 0, 12}}, {760, mgl32.Vec3{21, 0, 12}},
		{800, mgl32.Vec3{23, 0, 9}}, {860, mgl32.Vec3{22, 0, 3}}, {890, mgl32.Vec3{17, 0, 2.5}}, // comes out too early
		{960, mgl32.Vec3{17, 0, 2.5}}, {1020, mgl32.Vec3{23, 0, 3}}, // runs
		{1260, mgl32.Vec3{23, 0, 32}}, {1400, mgl32.Vec3{5, 0, 38}},
	}
}

func playerAt(now uint64) mgl32.Vec3 {
	s := script()
	for i, b := range s[1:] {
		if a := s[i]; now < b.tick {
			k := float32(now-a.tick) / float32(b.tick-a.tick)
			var p mgl32.Vec3
			for j := range p {
				p[j] = a.at[j] + float32((b.at[j]-a.at[j])*k)
			}
			return p
		}
	}
	return s[len(s)-1].at
}

// Guard is one agent.
type Guard struct {
	Mind  behave.State `json:"-"`
	Legs  act.Body
	Eyes  sense.Watcher
	Ears  sense.Listener
	guide *act.Guide
}

func (g *Guard) Body() *act.Body   { return &g.Legs }
func (g *Guard) Guide() *act.Guide { return g.guide }

// Sim is the level with its guards. All that changes while it runs is Now,
// the guards and what waits in the senses.
type Sim struct {
	Now    uint64
	Guards []Guard

	app     *core.App
	space   physics.Space
	guide   act.Guide
	tree    *behave.Tree[*Guard]
	sight   *sense.Sight
	hearing *sense.Hearing

	watchers  []sense.Watcher // copies for a step, in the order of the guards
	listeners []sense.Listener
	targets   [1]sense.Target

	foe             behave.Key[uuid.UUID]
	seenAt, noiseAt behave.Key[mgl32.Vec3]
	sees, lost      behave.Key[bool]
	heard           behave.Key[bool]
	stop            behave.Key[int]
}

func playerID() uuid.UUID { return uuid.UUID{0xff} }

// NewSim builds the level with n guards.
func NewSim(n int, seed uint64) (*Sim, error) {
	s := &Sim{}
	if err := s.build(n, seed); err != nil {
		return nil, errors.Join(err, s.Close())
	}
	return s, nil
}

func (s *Sim) build(n int, seed uint64) error {
	if err := s.level(); err != nil {
		return err
	}
	if err := s.mind(); err != nil {
		return err
	}
	var err error
	if s.sight, err = sense.NewSight(sense.Eyes{Range: 12, Angle: 2, Near: 1.5, Notice: 15, Forget: 120, Walls: 1}); err != nil {
		return err
	}
	if s.hearing, err = sense.NewHearing(sense.Ears{Walls: 1, Through: .5}); err != nil {
		return err
	}
	stops := []mgl32.Vec3{{3, 0, 3}, {9, 0, 3}, {9, 0, 13}, {3, 0, 13}}
	s.Guards = make([]Guard, n)
	for i := range s.Guards {
		g := &s.Guards[i]
		var id uuid.UUID
		binary.BigEndian.PutUint32(id[:], uint32(i+1))
		g.Mind = s.tree.NewState(seed, id)
		g.Mind.Set(s.stop, (i+1)%len(stops))
		g.Legs = act.Body{At: stops[i%len(stops)], Turn: 6, Patrol: stops}
		g.Eyes.ID, g.Ears.ID, g.guide = id, id, &s.guide
	}
	s.watchers, s.listeners = make([]sense.Watcher, n), make([]sense.Listener, n)
	return nil
}

func (s *Sim) level() error {
	solid := walls()
	grid, err := nav.Bake(49, 81, 1, solid)
	if err != nil {
		return err
	}
	s.guide = act.Guide{
		Ground: &act.Grid{Grid: grid, Size: cell}, Rate: rate,
		Locate: func(id uuid.UUID) (mgl32.Vec3, bool) { return playerAt(s.Now), id == playerID() },
	}
	s.app = core.NewApp(store.NewPlugin(), physicsplugin.NewPlugin())
	if err := s.app.Start(); err != nil {
		return err
	}
	s.app.Clock().SetPaused(true)
	w, err := s.app.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay})
	if err != nil {
		return err
	}
	store, _ := world.StoreOf(w)
	s.space, _ = physics.SpaceOf(w)
	for i, r := range solid {
		e, err := store.Spawn(uuid.UUID{0xaa, byte(i)})
		if err != nil {
			return err
		}
		x, err := store.Add(e, world.TransformComponentID)
		if err != nil {
			return err
		}
		wide, deep := float32(r.Max.X-r.Min.X+1)*cell, float32(r.Max.Z-r.Min.Z+1)*cell
		*x.(*world.Transform) = world.Transform{
			Position: mgl32.Vec3{float32(r.Min.X+r.Max.X) * cell / 2, 1.5, float32(r.Min.Z+r.Max.Z) * cell / 2},
			Rotation: mgl32.QuatIdent(), Scale: mgl32.Vec3{1, 1, 1},
		}
		c, err := store.Add(e, physics.ColliderComponentID)
		if err != nil {
			return err
		}
		c.(*physics.Collider).HalfExtents = mgl32.Vec3{wide / 2, 1.5, deep / 2}
	}
	// Nothing in the level moves, so rays need only the first physics step.
	s.app.Clock().RequestTicks(1)
	return s.app.Frame(time.Millisecond)
}

func (s *Sim) mind() error {
	lib := behave.NewLibrary[*Guard]()
	act.Register(lib)
	spec, err := behave.Parse("guard.json", guardFile)
	if err != nil {
		return err
	}
	if s.tree, err = spec.Compile(lib); err != nil {
		return err
	}
	var errs [7]error
	s.foe, errs[0] = s.tree.Key[uuid.UUID]("foe")
	s.seenAt, errs[1] = s.tree.Key[mgl32.Vec3]("seen_at")
	s.noiseAt, errs[2] = s.tree.Key[mgl32.Vec3]("noise_at")
	s.sees, errs[3] = s.tree.Key[bool]("sees")
	s.lost, errs[4] = s.tree.Key[bool]("lost")
	s.heard, errs[5] = s.tree.Key[bool]("heard")
	s.stop, errs[6] = s.tree.Key[int]("stop")
	return errors.Join(errs[:]...)
}

// Close shuts the level down.
func (s *Sim) Close() error {
	if s.app == nil {
		return nil
	}
	return s.app.Shutdown()
}

// Step runs one tick: sense, decide, move.
func (s *Sim) Step() error {
	player := playerAt(s.Now)
	if s.Now == stoneTick {
		s.hearing.Emit(sense.Sound{Source: playerID(), At: stone(), Carry: 40, Tick: s.Now})
	}
	for i := range s.Guards {
		g := &s.Guards[i]
		eye := g.Legs.At
		eye[1] += eyes
		g.Eyes.Eye, g.Eyes.Forward, g.Ears.At = eye, g.Legs.Forward(), eye
		s.watchers[i], s.listeners[i] = g.Eyes, g.Ears
	}
	player[1] += 1.2
	s.targets[0] = sense.Target{ID: playerID(), At: player}
	if err := s.sight.Step(s.Now, s.space, s.watchers, s.targets[:]); err != nil {
		return err
	}
	if err := s.hearing.Step(s.space, s.listeners); err != nil {
		return err
	}
	s.guide.Begin()
	for i := range s.Guards {
		g := &s.Guards[i]
		s.perceive(g, s.watchers[i], s.listeners[i])
		s.tree.Step(s.Now, &g.Mind, g)
		g.Legs.Advance(1. / rate)
	}
	s.Now++
	return nil
}

// perceive writes what is new to the blackboard.
func (s *Sim) perceive(g *Guard, w sense.Watcher, l sense.Listener) {
	if l.Heard.Strength > 0 && l.Heard.Tick != g.Ears.Heard.Tick {
		g.Mind.Set(s.heard, true)
		g.Mind.Set(s.noiseAt, ground(l.Heard.At))
	}
	g.Eyes, g.Ears = w, l
	m, ok := w.Noticed()
	sees := ok && m.Visible
	if sees {
		g.Mind.Set(s.foe, m.Target)
		g.Mind.Set(s.seenAt, ground(m.At))
		g.Mind.Set(s.heard, false)
		g.Mind.Set(s.lost, false)
	} else if g.Mind.Get(s.sees) {
		g.Mind.Set(s.lost, true)
	}
	g.Mind.Set(s.sees, sees)
}

func ground(p mgl32.Vec3) mgl32.Vec3 { return mgl32.Vec3{p[0], 0, p[2]} }

// Hash returns the hash of all that Save keeps.
func (s *Sim) Hash() uint64 {
	h := core.NewStateHasher(s.Now)
	for i := range s.Guards {
		g := &s.Guards[i]
		g.Mind.Hash(&h)
		g.Legs.Hash(&h)
		g.Eyes.Hash(&h)
		g.Ears.Hash(&h)
	}
	h.Int64(int64(s.sight.Next))
	h.Uint64(s.guide.Round)
	h.Bool(s.guide.Full)
	s.hearing.Hash(&h)
	return h.Sum64()
}

type save struct {
	Now       uint64
	Guards    []Guard
	Minds     [][]byte
	Sight     int
	Round     uint64
	Full      bool
	Sounds    []sense.Sound
	Listening int
}

// Save returns the state between two ticks.
func (s *Sim) Save() ([]byte, error) {
	out := save{Now: s.Now, Guards: s.Guards, Sight: s.sight.Next, Round: s.guide.Round, Full: s.guide.Full, Sounds: s.hearing.Queue, Listening: s.hearing.Next}
	for i := range s.Guards {
		mind, err := s.Guards[i].Mind.MarshalBinary()
		if err != nil {
			return nil, err
		}
		out.Minds = append(out.Minds, mind)
	}
	return json.Marshal(out)
}

// Load puts a saved state in a level with as many guards.
func (s *Sim) Load(data []byte) error {
	var in save
	if err := json.Unmarshal(data, &in); err != nil {
		return err
	}
	if len(in.Guards) != len(s.Guards) || len(in.Minds) != len(s.Guards) || in.Listening < 0 {
		return fmt.Errorf("the save has %d guards, the level %d", len(in.Guards), len(s.Guards))
	}
	for i := range in.Guards {
		g := &in.Guards[i]
		var err error
		if g.Mind, err = s.tree.Load(in.Minds[i]); err != nil {
			return fmt.Errorf("guard %d: %w", i, err)
		}
		if math.Abs(g.Legs.Yaw) > math.Pi {
			return fmt.Errorf("guard %d faces %v", i, g.Legs.Yaw)
		}
		g.Legs.Patrol, g.guide = s.Guards[i].Legs.Patrol, &s.guide
	}
	s.Now, s.Guards = in.Now, in.Guards
	s.guide.Round, s.guide.Full = in.Round, in.Full
	s.sight.Next, s.hearing.Queue, s.hearing.Next = in.Sight, in.Sounds, in.Listening
	return nil
}

// Doing returns the branch that a guard is on, such as "patrol", or "" in a
// tick in which its tree ended.
func (s *Sim) Doing(guard int) string {
	for _, path := range s.tree.Running(&s.Guards[guard].Mind) {
		return strings.Split(path, " > ")[1]
	}
	return ""
}

// Dump describes what a guard does and knows.
func (s *Sim) Dump(guard int) string { return s.tree.Dump(&s.Guards[guard].Mind) }
