package studio

import (
	"image"
	"math"
	"slices"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

const (
	verticalFOV  = .88
	defaultPitch = .48
	groupSize    = .15 // of the box that stands for a light or a model with several parts
)

type vec = mgl32.Vec3

var cubeMesh = uuid.UUID(shapes.MeshGUID(shapes.Cube))

// The preview world owns the camera, lighting, grid and one proxy per
// transform: its mesh, or a unit cube. None of these become authored scene components.
type viewport struct {
	lens
	generation              uint64 // increments when the proxy mapping or camera is synchronized
	w                       *core.World
	camera                  world.Entity
	light                   world.Entity
	stageSun                gfx.Sun
	stageRotation           mgl32.Quat
	hideShadows             bool
	fov                     float32
	hideGrid, hideHighlight bool
	hidePlayIcons           bool  // Play shows only what the game draws
	moved                   []int // room for showMoved
	showBadges              bool  // icons stand for what a game does not draw
	shade                   shading
	hover                   uuid.UUID        // what a click would select
	outlines                []render.Outline // around the selection, by proxy
	cubes                   []world.Entity
	grid                    []world.Entity // hidden where there is ground
	gridIDs                 map[uuid.UUID]bool
	lands                   []uuid.UUID // the terrains in w
	meshes                  meshes
	focus                   vec
	distance, yaw           float32
	pitch, near             float32
	elevation               int // the project's setting that pitch came from
}

func spawn(st world.Store, t world.Transform, kind core.ComponentID) (world.Entity, any, error) {
	e, err := st.Spawn(uuid.NewV4())
	if err != nil {
		return e, nil, err
	}
	tr, err := st.Add(e, world.TransformComponentID)
	if err != nil {
		return e, nil, err
	}
	*tr.(*world.Transform) = t
	c, err := st.Add(e, kind)
	return e, c, err
}
func cube(st world.Store, pos, scale vec, tint mgl32.Vec4) (world.Entity, error) {
	e, c, err := spawn(st, world.Transform{Position: pos, Scale: scale, Rotation: mgl32.QuatIdent()}, gfx.MeshInstanceComponentID)
	if err != nil {
		return e, err
	}
	*c.(*gfx.MeshInstance) = gfx.MeshInstance{Mesh: cubeMesh, Color: tint}
	return e, nil
}

func (v *viewport) init(a *core.App) error {
	w, err := a.CreateWorld(core.WorldConfig{Name: "viewport", Mode: core.WorldEdit})
	if err != nil {
		return err
	}
	v.w = w
	if err := v.meshes.init(a); err != nil {
		return err
	}
	v.distance, v.yaw = 8, .56
	st, _ := world.StoreOf(w)
	t := world.Transform{Rotation: mgl32.QuatIdent(), Scale: vec{1, 1, 1}}
	e, c, err := spawn(st, t, gfx.CameraComponentID)
	if err != nil {
		return err
	}
	v.camera = e
	*c.(*gfx.Camera) = gfx.Camera{FovY: verticalFOV}
	light, _, err := spawn(st, t, gfx.SunComponentID)
	if err != nil {
		return err
	}
	v.light = light
	v.gridIDs = make(map[uuid.UUID]bool)
	return v.preview(project.PreviewSettings{}, true)
}

func (v *viewport) store() world.Store {
	st, _ := world.StoreOf(v.w)
	return st
}

func (v *viewport) angle() float32 {
	if v.fov == 0 {
		return verticalFOV
	}
	return v.fov
}

func (v *viewport) configure(opts Settings) {
	v.fov = float32(opts.FieldOfView) * math.Pi / 180
	v.hideGrid, v.hideHighlight = !opts.Grid3D, !opts.Highlight
	v.showBadges = opts.Axes3D
	v.hideShadows = !opts.PreviewShadows
}

func (v *viewport) rotation() mgl32.Quat {
	pitch := v.pitch
	if pitch == 0 {
		pitch = defaultPitch
	}
	return mgl32.QuatRotate(v.yaw, vec{0, 1, 0}).Mul(mgl32.QuatRotate(-pitch, vec{1, 0, 0}))
}

func (v *viewport) sync(s *session) error {
	v.generation++
	var traced map[string]bool
	if !v.hideHighlight && s.graph != nil && s.graph.traceKey != "" && s.current().key == s.graph.traceKey {
		traced = s.graph.traceKeys
	}
	// One lookup per node: the group can hold thousands of entities.
	var marked map[uuid.UUID]bool
	if len(s.group) > 0 {
		marked = make(map[uuid.UUID]bool, len(s.group))
		for _, id := range s.group {
			marked[id] = true
		}
	}
	st, _ := world.StoreOf(v.w)
	if err := v.land(s); err != nil {
		return err
	}
	for len(v.cubes) > len(s.nodes) {
		i := len(v.cubes) - 1
		if err := st.Destroy(v.cubes[i]); err != nil {
			return err
		}
		v.cubes = v.cubes[:i]
	}
	sun, rotation := v.stageSun, v.stageRotation
	sun.Shadows = !v.hideShadows
	for i, n := range s.nodes {
		n.veil()
		if n.sun != nil {
			sun, rotation = *n.sun, n.pose.Rotation
			sun.Shadows = sun.Shadows && !v.hideShadows
		}
		if i == len(v.cubes) {
			e, err := cube(st, vec{}, vec{1, 1, 1}, mgl32.Vec4{})
			if err != nil {
				return err
			}
			v.cubes = append(v.cubes, e)
		}
		// A proxy slot may now represent a different entity after an edit.
		// Change its components before borrowing the transform and mesh.
		proxy := v.cubes[i]
		lamp, _ := st.Get(proxy, gfx.SceneLightComponentID).(*gfx.SceneLight)
		if n.light != nil {
			if lamp == nil {
				c, err := st.Add(proxy, gfx.SceneLightComponentID)
				if err != nil {
					return err
				}
				lamp = c.(*gfx.SceneLight)
			}
			*lamp = *n.light
			lamp.Shadows = lamp.Shadows && !v.hideShadows
		} else if lamp != nil {
			if err := st.Remove(proxy, gfx.SceneLightComponentID); err != nil {
				return err
			}
		}
		if far := st.Has(proxy, gfx.SceneImpostorComponentID); far != (n.impostor > 0) {
			if far {
				if err := st.Remove(proxy, gfx.SceneImpostorComponentID); err != nil {
					return err
				}
			} else if _, err := st.Add(proxy, gfx.SceneImpostorComponentID); err != nil {
				return err
			}
		}
		if n.impostor > 0 {
			st.Get(proxy, gfx.SceneImpostorComponentID).(*gfx.SceneImpostor).Distance = n.impostor
		}
		tr := st.Get(proxy, world.TransformComponentID).(*world.Transform)
		tr.Position, tr.Rotation, tr.Scale = n.pose.Position, n.pose.Rotation, n.pose.Scale.Mul(.5)
		m := st.Get(v.cubes[i], gfx.MeshInstanceComponentID).(*gfx.MeshInstance)
		m.Color = [...]mgl32.Vec4{{.22, .24, .27, 1}, {.14, .22, .15, 1}, {.62, .34, .06, 1}, {.60, .12, .09, 1}}[n.kind]
		m.Mesh, m.Material = cubeMesh, uuid.UUID{}
		if n.land != nil || n.hidden {
			m.Mesh = uuid.UUID{} // the ground is drawn, not a box for it
			continue
		}
		// Preview the authored colour even when an instance uses a placeholder cube.
		placeholder := n.kind == authored && !n.holds && n.tint == 0 && n.mesh.Color != (mgl32.Vec4{}) && s.scene != nil && s.scene.Document.IsInstance(n.id)
		if own := v.meshes.get(n.mesh.Mesh); own.ok || placeholder {
			if own.ok {
				tr.Scale = n.pose.Scale
				*m = n.mesh
				v.plain(m)
			} else {
				m.Color = n.mesh.Color
			}
			continue
		}
		if n.small() {
			tr.Scale = vec{groupSize, groupSize, groupSize}.Mul(.5)
		}
		if n.tint != 0 {
			m.Color = mgl32.Vec4{float32(n.tint>>16&255) / 255, float32(n.tint>>8&255) / 255, float32(n.tint&255) / 255, 1}
		}
		if traced[n.key] {
			m.Color = mgl32.Vec4{.08, .35, .74, 1}
		}
		if !v.hideHighlight && marked[n.id] {
			m.Color = mgl32.Vec4{.03, .24, .18, 1}
		}
		if !v.hideHighlight && i == s.selected {
			m.Color = mgl32.Vec4{.04, .52, .36, 1}
		}
		if v.showBadges && (n.holds || n.badge() != "") {
			m.Mesh = uuid.UUID{} // see paintBadges; a group shows its parts
		}
	}
	v.outlineSelection(s, st, marked)
	v.standGrid(st)
	v.clean(s, st)
	v.meshes.sweep()
	v.plainSun(&sun)
	*st.Get(v.light, gfx.SunComponentID).(*gfx.Sun) = sun
	st.Get(v.light, world.TransformComponentID).(*world.Transform).Rotation = rotation
	v.aim(st)
	st.Touch()
	return nil
}

// aim puts the camera where the view looks from.
func (v *viewport) aim(st world.Store) {
	st.Get(v.camera, gfx.CameraComponentID).(*gfx.Camera).FovY = v.angle()
	cam := st.Get(v.camera, world.TransformComponentID).(*world.Transform)
	cam.Rotation = v.rotation()
	cam.Position = v.stand()
}

// move is sync when only the places of some nodes and the view changed since
// the last one. It reports false if that takes a sync.
func (v *viewport) move(s *session, moved []int) bool {
	st, _ := world.StoreOf(v.w)
	if len(v.cubes) != len(s.nodes) {
		return false
	}
	for _, i := range moved {
		n := &s.nodes[i]
		tr := st.Get(v.cubes[i], world.TransformComponentID).(*world.Transform)
		if n.sun != nil || n.land != nil {
			return false
		}
		tr.Position, tr.Rotation = n.pose.Position, n.pose.Rotation
	}
	v.generation++
	v.floorGrid(st)
	v.standGrid(st)
	v.cleanGrid(s, st)
	v.aim(st)
	st.Touch()
	return true
}

// ray returns the camera position and the direction through pt.
func (v *viewport) ray(r image.Rectangle, pt image.Point) (eye, dir vec) {
	angle, _ := v.optics()
	k := float32(math.Tan(float64(angle)/2)) / float32(r.Dy())
	dir = v.rotation().Rotate(vec{float32(2*pt.X-r.Min.X-r.Max.X) * k, float32(r.Min.Y+r.Max.Y-2*pt.Y) * k, -1})
	return v.eye(), dir
}

// ground intersects the ray through pt with the horizontal plane at
// height y.
func (v *viewport) ground(r image.Rectangle, pt image.Point, y float32) (vec, bool) {
	eye, dir := v.ray(r, pt)
	if math.Abs(float64(dir[1])) < 1e-4 {
		return vec{}, false
	}
	t := (y - eye[1]) / dir[1]
	if t <= 0 {
		return vec{}, false
	}
	return eye.Add(dir.Mul(t)), true
}

// Pick the nearest proxy by intersecting its oriented box in local space.
func (v *viewport) pick(nodes []node, r image.Rectangle, pt image.Point, skip ...uuid.UUID) int {
	if !pt.In(r) {
		return -1
	}
	eye, dir, clip := v.rayFrom(r, pt)
	best, hit := float32(math.MaxFloat32), -1
	for i, n := range nodes {
		if n.land != nil || n.guarded() || slices.Contains(skip, n.id) {
			continue
		}
		if near, ok := v.boxHit(n, eye, dir, clip, best); ok && near < best {
			best, hit = near, i
		}
	}
	return hit
}
