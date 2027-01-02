package scene3d

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// CameraLens describes a glTF projection. FovY is in radians, XMag and
// YMag are orthographic half-extents. The owning node supplies the pose.
type CameraLens = assets.ModelCamera
type PunctualLight = assets.ModelLight

const (
	PerspectiveLens     = assets.ModelCameraPerspective
	OrthographicLens    = assets.ModelCameraOrthographic
	PunctualPoint       = assets.ModelLightPoint
	PunctualSpot        = assets.ModelLightSpot
	PunctualDirectional = assets.ModelLightDirectional
	punctualExtension   = "KHR_lights_punctual"
)

// Cameras lists camera nodes in depth-first order. Two nodes can share a lens.
func (o *Object) Cameras() []*Object {
	var nodes []*Object
	o.Visit(func(n *Object) {
		if n.Lens != nil {
			nodes = append(nodes, n)
		}
	})
	return nodes
}

// The node origin inherits scale, but the frame axes only inherit rotations.
// Strip scale at each ancestor before composing, as a nonuniformly scaled
// parent would otherwise skew the child's animated rotation.
func (o *Object) axes() (position, forward, up Vec3) {
	position = o.world().Col(3).Vec3()
	forward, up = Vec3{0, 0, -1}, Vec3{0, 1, 0}
	for n := o; n != nil; n = n.parent {
		forward, up = n.Rotation.Rotate(forward), n.Rotation.Rotate(up)
		if n.matrix != mgl32.Ident4() {
			m := n.matrix.Mat3()
			for j := range 3 {
				axis := unit(m.Col(j), mgl32.Ident3().Col(j))
				copy(m[j*3:], axis[:])
			}
			forward, up = m.Mul3x1(forward), m.Mul3x1(up)
		}
	}
	return position, unit(forward, Vec3{0, 0, -1}), unit(up, Vec3{0, 1, 0})
}

// WorldCamera takes a snapshot of this node's current camera pose.
func (o *Object) WorldCamera() (Camera, bool) {
	if o == nil || o.Lens == nil || o.Lens.Validate() != nil {
		return Camera{}, false
	}
	l := o.Lens
	pos, dir, up := o.axes()
	c := Camera{Position: pos, Target: pos.Add(dir), Up: up, Near: l.Near, Far: l.Far, FOV: mgl32.RadToDeg(l.FovY), Aspect: l.Aspect}
	if l.Kind == OrthographicLens {
		c.OrthoHeight = 2 * l.YMag
		c.Aspect = l.XMag / l.YMag
	}
	return c, true
}

// UseCamera follows an attached camera during rendering and picking.
// Passing nil restores the independent camera, including its orbit target.
func (s *Scene) UseCamera(o *Object) bool {
	if o == nil {
		if s.cameraNode != nil {
			s.Camera, s.cameraNode = s.freeCamera, nil
			s.cameraCut = true
		}
		return true
	}
	c, ok := o.WorldCamera()
	if !ok || !s.contains(o) {
		return false
	}
	if s.cameraNode == nil {
		s.freeCamera = s.Camera
	}
	if s.cameraNode != o {
		s.cameraCut = true
	}
	s.Camera, s.cameraNode = c, o
	return true
}

func (s *Scene) contains(o *Object) bool {
	for ; o != nil; o = o.parent {
		if o == s.Object {
			return true
		}
	}
	return false
}

func (s *Scene) syncCamera() {
	if s.cameraNode != nil && !s.UseCamera(s.cameraNode) {
		s.UseCamera(nil)
	}
}

type resolvedLights struct {
	sun   Sun
	local []Light
	extra []Sun
}

// Resolve attachments per frame so a reparent, removal, hidden ancestor or
// mixed animation immediately affects illumination. Keep the studio rig intact.
func (s *Scene) resolveLights() {
	r := &s.frameLights
	r.sun = s.Sun
	r.local, r.extra = r.local[:0], r.extra[:0]
	for _, l := range s.Lights {
		if l != nil {
			r.local = append(r.local, *l)
		}
	}
	if s.DisableNodeLights {
		return
	}
	sunFound := false
	var visit func(*Object)
	visit = func(n *Object) {
		if n.Hidden || n.Scale == (Vec3{}) {
			return
		}
		if p := n.Punctual; p != nil {
			pos, dir, _ := n.axes()
			if p.Kind == PunctualDirectional {
				sun := Sun{Direction: dir, Color: Vec3(p.Color).Mul(p.Intensity), Shadows: s.Sun.Shadows}
				if !sunFound {
					r.sun, sunFound = sun, true
				} else {
					r.extra = append(r.extra, sun)
				}
			} else {
				l := Light{Position: pos, Direction: dir, Color: p.Color, Intensity: p.Intensity, Range: p.Range, Inner: p.Inner, Outer: p.Outer}
				if p.Kind == PunctualSpot {
					l.Type = LightSpot
				}
				if l.Range == 0 {
					// The native cluster grid needs a finite radius.
					l.Range = 1e10
				}
				r.local = append(r.local, l)
			}
		}
		for _, c := range n.children {
			visit(c)
		}
	}
	visit(s.Object)
}

type attachmentWriter struct {
	cameras     map[*CameraLens]int
	lights      map[*PunctualLight]int
	definitions []map[string]any
}

func (w *attachmentWriter) add(doc *gltf.Document, node *gltf.Node, o *Object) error {
	if c := o.Lens; c != nil {
		if err := c.Validate(); err != nil {
			return err
		}
		if w.cameras == nil {
			w.cameras = map[*CameraLens]int{}
		}
		id, ok := w.cameras[c]
		if !ok {
			id = len(doc.Cameras)
			w.cameras[c] = id
			out := &gltf.Camera{Name: c.Name}
			if c.Kind == OrthographicLens {
				out.Type = "orthographic"
				out.Orthographic = &gltf.Orthographic{Xmag: float64(c.XMag), Ymag: float64(c.YMag), Znear: float64(c.Near), Zfar: float64(c.Far)}
			} else {
				out.Type = "perspective"
				p := &gltf.Perspective{Yfov: float64(c.FovY), Znear: float64(c.Near)}
				if c.Far > 0 {
					f := float64(c.Far)
					p.Zfar = &f
				}
				if c.Aspect > 0 {
					a := float64(c.Aspect)
					p.AspectRatio = &a
				}
				out.Perspective = p
			}
			doc.Cameras = append(doc.Cameras, out)
		}
		node.Camera = gltf.Index(id)
	}
	if p := o.Punctual; p != nil {
		if err := p.Validate(); err != nil {
			return err
		}
		if w.lights == nil {
			w.lights = map[*PunctualLight]int{}
			doc.ExtensionsUsed = append(doc.ExtensionsUsed, punctualExtension)
			if doc.Extensions == nil {
				doc.Extensions = gltf.Extensions{}
			}
		}
		id, ok := w.lights[p]
		if !ok {
			id = len(w.definitions)
			w.lights[p] = id
			kind := [...]string{"point", "spot", "directional"}[p.Kind]
			out := map[string]any{"type": kind, "color": p.Color, "intensity": p.Intensity}
			if p.Name != "" {
				out["name"] = p.Name
			}
			if p.Range > 0 {
				out["range"] = p.Range
			}
			if p.Kind == PunctualSpot {
				out["spot"] = map[string]float32{"innerConeAngle": p.Inner, "outerConeAngle": p.Outer}
			}
			w.definitions = append(w.definitions, out)
			doc.Extensions[punctualExtension] = map[string]any{"lights": w.definitions}
		}
		if node.Extensions == nil {
			node.Extensions = gltf.Extensions{}
		}
		node.Extensions[punctualExtension] = map[string]int{"light": id}
	}
	return nil
}
