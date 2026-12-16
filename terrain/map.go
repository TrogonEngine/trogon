package terrain

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"uuid"

	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/world"
	"github.com/trogonengine/worlds"
	"github.com/trogonengine/worlds/terrain/internal/land"
)

// Most patches from a focus or the camera to the farthest ground.
const (
	maxPhysicsRadius = 8
	maxViewRadius    = 32
)

// Map answers questions about the terrain of one world: the resource [Of]
// returns. It reads the worlds.terrain component as it is now, so it can be
// asked as soon as the component is there, before the first tick; the first
// question after a change generates the roads, some 25 ms. Use it on the
// goroutine that drives the App.
//
//god3:world
type Map struct {
	cfg *Config
	w   *core.World

	// What land and err were made from. Nothing here is state of the
	// simulation: it follows from the components.
	made  bool
	id    uuid.UUID // the terrain's entity; nil without one
	extra uuid.UUID // another entity with a terrain
	from  Terrain
	land  *land.Land // nil without a terrain, or with a refused one
	err   error

	// Scratch of resolve, so that it allocates nothing.
	store world.Store
	with  []core.ComponentID
	visit func(world.Entity) bool
	at    world.Entity
	low   uuid.UUID // the lowest ID seen, at's
	other uuid.UUID // another one

	grounds   land.Grounds
	groundErr string // the last error of grounds, logged once
}

func newMap(cfg *Config, w *core.World) *Map {
	m := &Map{cfg: cfg, w: w, with: []core.ComponentID{TerrainComponentID}}
	m.visit = m.find
	return m
}

// Of returns the Map of a world, which every world has once the plugin
// runs.
func Of(w *core.World) (*Map, bool) { return w.Resource[*Map]() }

// Height returns the height of the ground at x, z, in metres, on the same
// triangles that are drawn at full detail and stood on. It reports false
// without a terrain and more than 4000 km from the origin.
func (m *Map) Height(x, z float32) (float32, bool) {
	if l := m.resolve(nil); l != nil {
		return l.Height(x, z)
	}
	return 0, false
}

// Biome returns what the ground is at x, z. It reports false where Height
// does.
func (m *Map) Biome(x, z float32) (worlds.Biome, bool) {
	if l := m.resolve(nil); l != nil {
		return l.Biome(x, z)
	}
	return 0, false
}

// Network returns the roads with their landmarks; the one named
// [worlds.HubName] is where they meet. It reports false without a terrain
// or with one without roads. Do not change the network.
func (m *Map) Network() (*worlds.Network, bool) {
	if l := m.resolve(nil); l != nil && l.Network != nil {
		return l.Network, true
	}
	return nil, false
}

// Err returns why the world has no terrain although an entity asks for one,
// or that more than one does. It names the entity.
func (m *Map) Err() error {
	m.resolve(nil)
	return m.err
}

// resolve returns the land of the world's terrain, or nil. ctx is nil
// outside systems.
func (m *Map) resolve(ctx *core.SystemCtx) *land.Land {
	s, ok := world.StoreOf(m.w)
	if !ok {
		return nil
	}
	v := world.Read[Terrain](ctx, s)
	m.store, m.at, m.low, m.other = s, world.Entity{}, uuid.UUID{}, uuid.UUID{}
	s.Each(m.with, m.visit)
	m.store = nil
	id, extra := m.low, m.other
	var from Terrain
	if !m.at.IsZero() {
		from = *v.Get(m.at)
		from.Props = 0
		for _, f := range []*float32{&from.ViewDistance, &from.PhysicsDistance} {
			if *f != *f {
				*f = -1 // a NaN is never equal to itself
			}
		}
	}
	if m.made && id == m.id && extra == m.extra && from == m.from {
		return m.land
	}
	m.made, m.id, m.extra, m.from = true, id, extra, from
	var err error
	m.land, err = m.build(m.land)
	if err != nil {
		err = fmt.Errorf("%s: entity %s of world %q: %w", ID, id, m.w.Name(), err)
	}
	if extra != (uuid.UUID{}) {
		err = errors.Join(err, fmt.Errorf("%s: entity %s of world %q: the world already has the terrain of entity %s", ID, extra, m.w.Name(), id))
	}
	if m.err = err; err != nil {
		m.cfg.Log.Error("terrain refused", "err", err)
	}
	return m.land
}

// find keeps the terrain with the lowest ID, whatever the storage order,
// and the highest of the others.
func (m *Map) find(e world.Entity) bool {
	id := m.store.ID(e)
	if m.at.IsZero() {
		m.low, m.at = id, e
		return true
	}
	if bytes.Compare(id[:], m.low[:]) < 0 {
		id, m.low, m.at = m.low, id, e
	}
	if bytes.Compare(id[:], m.other[:]) > 0 {
		m.other = id
	}
	return true
}

// build returns the land of m.from: old, if only what surrounds it changed.
func (m *Map) build(old *land.Land) (*land.Land, error) {
	t := &m.from
	if m.id == (uuid.UUID{}) {
		return nil, nil
	}
	s := land.Spec{Seed: t.Seed, Size: t.PatchSize, PathZ: t.PathZ, PathHeightCM: t.PathHeight}
	if t.Roads {
		s.Roads, s.Landmarks, s.PropSpacing = true, t.Landmarks, t.PropSpacing
	}
	if old == nil || old.Spec != s {
		var err error
		if old, err = land.New(s, m.cfg.Roads, m.cfg.Workers); err != nil {
			return nil, err
		}
	}
	for _, d := range []struct {
		what   string
		metres float32
		most   float32
	}{{"view", t.ViewDistance, maxViewRadius}, {"physics", t.PhysicsDistance, maxPhysicsRadius}} {
		if most := d.most * float32(t.PatchSize); !(d.metres >= 0 && d.metres <= most) {
			return nil, fmt.Errorf("%s distance %v m is not within 0 to %v m, %v patches", d.what, d.metres, most, d.most)
		}
	}
	if t.Layer == 0 {
		return nil, errors.New("the ground is on no collision layer")
	}
	return old, nil
}

// radius is a distance in patches, rounded up.
func radius(metres float32, size int32) int32 {
	return int32(math.Ceil(float64(metres) / float64(size)))
}
