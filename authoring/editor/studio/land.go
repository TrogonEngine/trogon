package studio

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/panels/inspector"
	"github.com/trogonengine/trogon/environment/worlds"
	"github.com/trogonengine/trogon/environment/worlds/terrain"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// landSight is how far the camera stands from the hub of a new terrain, so
// that its roads are in view.
const landSight = 45

// landPlugin returns the plugin that draws terrains in the viewport: that of
// the game, if plugins has it, with its colours and props, or Studio's own.
func landPlugin(plugins []core.Plugin, log *slog.Logger) (land *terrain.Plugin, own bool) {
	for _, p := range plugins {
		if t, ok := p.(*terrain.Plugin); ok {
			t.SetWorld("viewport")
			return t, false
		}
	}
	cfg := terrain.DefaultConfig()
	cfg.World, cfg.Log, cfg.Uploads = "viewport", log, 16
	return terrain.NewPlugin(cfg), true
}

// land copies the terrains of the scene to the viewport's world, under the
// same IDs, so that an error names the entity of the scene. The plugin
// generates and draws them there.
func (v *viewport) land(s *session) error {
	st, _ := world.StoreOf(v.w)
	seen := make(map[uuid.UUID]bool)
	for _, n := range s.nodes {
		if n.land == nil || n.hidden {
			continue
		}
		seen[n.id] = true
		e, ok := st.Lookup(n.id)
		if !ok {
			var err error
			if e, err = st.Spawn(n.id); err != nil {
				return err
			}
			if _, err = st.Add(e, terrain.TerrainComponentID); err != nil {
				return err
			}
			v.lands = append(v.lands, n.id)
		}
		*st.Get(e, terrain.TerrainComponentID).(*terrain.Terrain) = *n.land
	}
	kept := v.lands[:0]
	for _, id := range v.lands {
		if seen[id] {
			kept = append(kept, id)
			continue
		}
		if e, ok := st.Lookup(id); ok {
			if err := st.Destroy(e); err != nil {
				return err
			}
		}
	}
	v.lands = kept
	v.floorGrid(st)
	return nil
}

// floorGrid shows the grid, which is the floor of a scene without ground.
func (v *viewport) floorGrid(st world.Store) {
	mesh := cubeMesh
	if len(v.lands) > 0 || v.hideGrid {
		mesh = uuid.UUID{}
	}
	for _, e := range v.grid {
		st.Get(e, gfx.MeshInstanceComponentID).(*gfx.MeshInstance).Mesh = mesh
	}
}

// terrain returns the ground in the viewport. Without a terrain in the scene
// it has none and no error.
func (v *viewport) terrain() (*terrain.Map, bool) {
	if v.w == nil || len(v.lands) == 0 {
		return nil, false
	}
	return terrain.Of(v.w)
}

// above returns p, or the place by above the ground over p if p is lower.
func (v *viewport) above(p vec, by float32) vec {
	if m, ok := v.terrain(); ok {
		if h, ok := m.Height(p[0], p[2]); ok {
			p[1] = max(p[1], h+by)
		}
	}
	return p
}

// frameLand looks at the place where the roads of the terrain meet.
func (v *viewport) frameLand() {
	m, ok := v.terrain()
	if !ok {
		return
	}
	v.focus = vec{}
	if roads, ok := m.Network(); ok {
		if hub, ok := roads.Landmark(worlds.HubName); ok {
			v.focus = vec{float32(hub.Cell.X), 0, float32(hub.Cell.Z)}
		}
	}
	v.focus, v.distance = v.above(v.focus, 0), max(v.distance, landSight)
}

// canAddLand reports whether the scene can take a terrain: it has none.
func (e *studio) canAddLand() bool {
	if _, ok := e.store().Types().ByID(terrain.TerrainComponentID); !ok {
		return false
	}
	for _, n := range e.nodes {
		if n.land != nil {
			return false
		}
	}
	return true
}

// addLand puts the default terrain in the scene, as one undo step, and looks
// at it.
func (e *studio) addLand() {
	// Studio lists the entities that have a transform. This one does nothing.
	id, err := e.scene.Document.Spawn("Add terrain", []world.SceneComponent{
		{Name: "world.name", Fields: []world.SceneField{{ID: 1, Value: core.TextValue(core.MustText("Terrain"))}}},
		{Name: "world.transform"},
		{Name: "worlds.terrain"},
	})
	e.status = "Added terrain"
	if err != nil {
		e.fail(err)
	}
	e.group = nil
	e.refresh(id)
	e.remember()
	if err := e.view.sync(&e.session); err != nil {
		e.fail(err)
	}
	e.view.frameLand()
}

// landStep is nudge's change for the fields of a terrain, whose useful steps
// are coarser than a level's: patch sizes double, distances move by a patch.
func landStep(t *terrain.Terrain, f inspector.Field, old core.Value, dir int) (core.Value, bool, error) {
	switch f.Schema.Name {
	case "patch_size":
		size := t.PatchSize * 2
		if dir < 0 {
			size = t.PatchSize / 2
		}
		v, err := f.Replace(old, fmt.Sprint(size))
		return v, true, err
	case "view_distance", "physics_distance":
		v, err := f.Offset(old, float64(dir)*float64(t.PatchSize))
		return v, true, err
	}
	return old, false, nil
}

// landProblem says what is wrong with a terrain, without naming the entity,
// which is selected, and the viewport's world.
func landProblem(err error) string {
	lines := strings.Split(err.Error(), "\n")
	for i, l := range lines {
		if _, why, ok := strings.Cut(l, `of world "viewport": `); ok {
			lines[i] = why
		}
	}
	return strings.Join(lines, ". ")
}

var errLandMove = errors.New("terrain covers the whole world: change its seed instead of moving it")

// landOf copies the terrain of an entity, if it has one.
func landOf(st world.Store, e world.Entity) *terrain.Terrain {
	if t, ok := st.Get(e, terrain.TerrainComponentID).(*terrain.Terrain); ok {
		c := *t
		return &c
	}
	return nil
}

// eye returns where the picture is seen from.
func (v *viewport) eye() vec {
	if v.ortho {
		return v.farEye()
	}
	return v.stand()
}

// stand returns where the camera stands, over any ground in between.
func (v *viewport) stand() vec {
	return v.above(v.rotation().Rotate(mgl32.Vec3{0, 0, v.distance}).Add(v.focus), 1)
}

// Apply the layout and vegetation together without changing the terrain
// seed, streaming distances, collision layers or other components.
func (e *studio) landLayout(roads bool, landmarks, spacing int64) {
	n := e.current()
	if n.land == nil || e.play != nil || e.conflict != nil || e.layout != nil || n.key != "" {
		return
	}
	set := func(field core.FieldID, value core.Value) core.Command {
		return core.SetField(n.id, terrain.TerrainComponentID, field, value)
	}
	if err := e.scene.Document.Edit("Terrain layout", set(6, core.BoolValue(roads)), set(7, core.IntValue(landmarks)), set(8, core.IntValue(spacing))); err != nil {
		e.fail(err)
		return
	}
	e.refresh(n.id)
	e.remember()
	if err := e.view.sync(&e.session); err != nil {
		e.fail(err)
	}
}
