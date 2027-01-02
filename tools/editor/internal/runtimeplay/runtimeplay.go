// Package runtimeplay describes the live, player-facing part of a development
// game. Read only between frames. No world handles escape in a reply.
package runtimeplay

import (
	"encoding/json"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/content/mods/scripting"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Controls binds the same keys that the starter walker and menus consume.
func Controls(player, flat, menus bool) (*core.ActionMap, error) {
	var bindings []map[string]any
	bind := func(name string, key platform.Key) {
		bindings = append(bindings, map[string]any{"action": name, "device": "keyboard", "code": key})
	}
	bind("idle", 0)
	if player || menus {
		bind("left", platform.KeyLeft)
		bind("right", platform.KeyRight)
		bind("jump", platform.KeySpace)
		if flat {
			bind("drop", platform.KeyDown)
		} else {
			bind("forward", platform.KeyUp)
			bind("back", platform.KeyDown)
		}
	}
	if menus {
		bind("accept", platform.KeyEnter)
		bind("cancel", platform.KeyEscape)
		bind("next", platform.KeyTab)
	}
	data, err := json.Marshal(map[string]any{"contexts": []any{map[string]any{"name": "play", "enabled": true, "bindings": bindings}}})
	if err != nil {
		return nil, err
	}
	return core.ParseActionMap(data)
}

type State struct {
	Scene      string     `json:"scene"`
	Mode       string     `json:"mode"`
	Screen     string     `json:"screen,omitempty"`
	Tick       uint64     `json:"tick"`
	Paused     bool       `json:"paused"`
	Controlled bool       `json:"controlled"`
	Player     string     `json:"player,omitempty"`
	Position   [3]float32 `json:"position"`
	Forward    [3]float32 `json:"forward"`
	Grounded   bool       `json:"grounded"`
	Goal       bool       `json:"goal_reached"`
	Fell       bool       `json:"fell"`
	Ended      bool       `json:"route_ended"`
	Objects    []Object   `json:"objects"`
	Truncated  bool       `json:"truncated,omitempty"`
}

type Object struct {
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	Position [3]float32 `json:"position"`
	Collider *Collider  `json:"collider,omitempty"`
	Fault    string     `json:"script_error,omitempty"`
}

// Center and dimensions are in world units along the rotated local axes.
type Collider struct {
	Shape    string      `json:"shape"`
	Center   [3]float32  `json:"center"`
	Rotation [4]float32  `json:"rotation_xyzw"`
	Half     *[3]float32 `json:"half_extents,omitempty"`
	Radius   float32     `json:"radius,omitempty"`
	Height   float32     `json:"segment_height,omitempty"`
	Trigger  bool        `json:"trigger,omitempty"`
}

func shape(p world.GlobalTransform, c *physics.Collider) *Collider {
	names := [...]string{"box", "sphere", "capsule", "mesh", "hull", "compound"}
	if int(c.Shape) >= len(names) {
		return nil
	}
	offset := c.Center
	scale := p.Scale
	for i, v := range scale {
		offset[i] *= v
		if v < 0 {
			scale[i] = -v
		}
	}
	q := p.Rotation
	out := &Collider{Shape: names[c.Shape], Center: p.Position.Add(q.Rotate(offset)), Rotation: [4]float32{q.V[0], q.V[1], q.V[2], q.W}, Trigger: c.Trigger}
	switch c.Shape {
	case physics.ShapeBox:
		half := [3]float32(c.HalfExtents)
		for i := range half {
			half[i] *= scale[i]
		}
		out.Half = &half
	case physics.ShapeSphere, physics.ShapeCapsule:
		n := max(scale[0], scale[1], scale[2])
		out.Radius = c.Radius * n
		if c.Shape == physics.ShapeCapsule {
			out.Height = c.Height * n
		}
	}
	return out
}

func Player(st world.Store) uuid.UUID {
	for i := range st.Len() {
		h := st.At(i)
		if st.Has(h, physics.CharacterBodyComponentID) && st.Has(h, world.TransformComponentID) {
			return st.ID(h)
		}
	}
	return uuid.UUID{}
}

func name(st world.Store, h world.Entity) string {
	if n, ok := st.Get(h, world.NameComponentID).(*world.Name); ok && n.Text.String() != "" {
		return n.Text.String()
	}
	return st.ID(h).String()[28:]
}

func Observe(st world.Store, player uuid.UUID, scripts *scripting.Bindings) State {
	s := State{Mode: "3d"}
	if h, ok := st.Lookup(player); ok {
		if p, ok := world.WorldTransform(st, h); ok {
			s.Player, s.Position = name(st, h), p.Position
			s.Forward = p.Rotation.Rotate(mgl32.Vec3{0, 0, -1})
		}
		if b, ok := st.Get(h, physics.CharacterBodyComponentID).(*physics.CharacterBody); ok {
			s.Grounded = b.OnFloor
		}
	}
	for i := range st.Len() {
		h := st.At(i)
		pose, ok := world.WorldTransform(st, h)
		if !ok {
			continue
		}
		if len(s.Objects) == 64 {
			s.Truncated = true
			break
		}
		obj := Object{ID: st.ID(h).String(), Name: name(st, h), Position: pose.Position}
		if c, ok := st.Get(h, physics.ColliderComponentID).(*physics.Collider); ok {
			obj.Collider = shape(pose, c)
		}
		if scripts != nil {
			if err := scripts.Fault(st.ID(h)); err != nil {
				obj.Fault = err.Error()
			}
		}
		s.Objects = append(s.Objects, obj)
	}
	return s
}
