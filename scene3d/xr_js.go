//go:build !scene3d_webgpu

package scene3d

import (
	"encoding/binary"
	"errors"
	"math"
	"syscall/js"

	"github.com/go-gl/mathgl/mgl32"
)

// XRFrame and the opaque framebuffer are only usable inside the session
// animation callback. webxr.js invokes receive synchronously in that scope.
type xrRenderer struct {
	app        *App
	renderer   *glViewer
	advance    func(float64)
	active, ar bool
	size       float32
	stage      xrStage
	head       Camera
	views      []glView
	pointers   []*Object
	hands      []*Object
	reticle    *Object
}

func xrMatrix(m js.Value) Mat4 {
	if !m.Truthy() || m.Length() != 16 {
		return Mat4{}
	}
	var buf [64]byte
	js.CopyBytesToGo(buf[:], js.Global().Get("Uint8Array").New(m.Get("buffer"), m.Get("byteOffset"), 64))
	var out Mat4
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(buf[i*4:]))
		if !finite(out[i]) {
			return Mat4{}
		}
	}
	return out
}

func (x *xrRenderer) ray(pose Mat4) (Vec3, Vec3) {
	world := x.stage.worldFromSpace().Mul4(pose)
	return world.Col(3).Vec3(), world.Col(2).Vec3().Normalize().Mul(-1)
}

func (x *xrRenderer) receive(msg js.Value) any {
	op := msg.Get("op").String()
	switch op {
	case "begin":
		x.ar = msg.Get("ar").Bool()
		x.size = float32(msg.Get("size").Float())
		x.stage = xrStage{}
		x.active = true
		return nil
	case "end":
		x.active = false
		x.renderer.releaseEyes()
		x.pointers, x.hands, x.reticle = nil, nil, nil
		x.app.scene.cameraCut = true
		x.app.Invalidate()
		return nil
	case "reset":
		x.app.scene.cameraCut = true
		x.stage = xrStage{}
		return nil
	}
	if !x.active {
		return "No active XR session"
	}
	switch op {
	case "frame":
		if err := x.frame(msg); err != nil {
			return err.Error()
		}
	case "pose":
		if !x.ar || !x.stage.placed || x.stage.metres == 0 {
			return nil
		}
		p, q := x.stage.rigidPose()
		return map[string]any{
			"position":    map[string]any{"x": p[0], "y": p[1], "z": p[2]},
			"orientation": map[string]any{"x": q.V[0], "y": q.V[1], "z": q.V[2], "w": q.W},
		}
	case "select":
		if x.stage.metres == 0 {
			return nil
		}
		if !x.stage.placed {
			x.stage.placed = true
			return "placed"
		}
		ray := xrMatrix(msg.Get("ray"))
		if ray == (Mat4{}) {
			return nil
		}
		origin, direction := x.ray(ray)
		hit, ok := x.pick(origin, direction)
		if x.app.OnPick != nil {
			x.app.OnPick(hit.Object)
		}
		if ok {
			return hit.JSValue()
		}
	case "grab":
		if grip := xrMatrix(msg.Get("grip")); x.size > 0 && x.stage.metres > 0 && grip != (Mat4{}) {
			x.stage.grab(grip)
		}
	case "release":
		x.stage.grabOffset = Mat4{}
	}
	return nil
}

// Input events run outside the render callback. Use the headset's view for
// LOD and billboards, and ignore desktop transform handles.
func (x *xrRenderer) pick(origin, direction Vec3) (Hit, bool) {
	s := x.app.Scene()
	desktop := s.Camera
	s.Camera = x.head
	defer func() { s.Camera = desktop }()
	if g := x.app.gizmo; g != nil {
		hidden := g.handles.Hidden
		g.handles.Hidden = true
		defer func() { g.handles.Hidden = hidden }()
	}
	return s.RaycastRay(origin, direction)
}

func (x *xrRenderer) frame(msg js.Value) error {
	if x.app.closed {
		return errors.New("scene3d: viewer closed")
	}
	head := xrMatrix(msg.Get("head"))
	eyes := msg.Get("views")
	if head == (Mat4{}) || eyes.Length() == 0 || eyes.Length() > 16 {
		return errors.New("scene3d: invalid XR viewer pose")
	}
	x.advance(msg.Get("time").Float())
	s := x.app.Scene()
	s.syncCamera()
	saved := s.Camera
	defer func() { s.Camera = saved }()
	if g := x.app.gizmo; g != nil {
		hidden := g.handles.Hidden
		g.handles.Hidden = true
		defer func() { g.handles.Hidden = hidden }()
	}
	if x.stage.metres == 0 {
		lo, hi, ok := s.Bounds()
		if !ok {
			lo, hi = Vec3{}, Vec3{1, 1, 1}
		}
		x.stage.fit(lo, hi, x.size, x.ar)
	}
	if anchor := msg.Get("anchor"); x.ar && x.size > 0 && (anchor.Truthy() || msg.Get("untracked").Truthy()) {
		if !anchor.Truthy() || !x.stage.track(xrMatrix(anchor)) {
			// Submit a transparent layer during tracking loss. Reusing the
			// previous matrix could put the model at an unrelated location.
			r := x.renderer
			r.Call("bindFramebuffer", framebuffer, msg.Get("target"))
			r.Call("clearColor", 0, 0, 0, 0)
			r.Call("clear", 0x4100)
			r.Call("bindFramebuffer", framebuffer, js.Null())
			s.stats = Stats{Frames: s.stats.Frames + 1}
			s.cameraCut = true
			return nil
		}
		if msg.Get("anchorCut").Truthy() {
			s.cameraCut = true
		}
	}
	if !x.stage.placed {
		x.stage.place(head, xrMatrix(msg.Get("surface")), x.ar)
		x.stage.placed = !x.ar
	}
	if grip := xrMatrix(msg.Get("grip")); grip != (Mat4{}) {
		x.stage.follow(grip)
	}
	fromWorld := x.stage.spaceFromWorld()
	x.views = x.views[:0]
	// Drop callbacks that reference the active XRFrame before returning.
	defer func() { clear(x.views) }()
	for i := 0; i < eyes.Length(); i++ {
		eye := eyes.Index(i)
		pose, proj := xrMatrix(eye.Get("pose")), xrMatrix(eye.Get("projection"))
		rect := eye.Get("viewport")
		v := glView{x: rect.Get("x").Int(), y: rect.Get("y").Int(), w: rect.Get("width").Int(), h: rect.Get("height").Int()}
		if pose == (Mat4{}) || proj == (Mat4{}) || v.w <= 0 || v.h <= 0 {
			return errors.New("scene3d: invalid XR view")
		}
		// Use the full off-axis projection. Reconstructing it from a symmetric
		// FOV would lose the optical centre and canted displays' orientations.
		if x.ar {
			v.occlude = eye.Get("occlude")
		}
		v.camera = x.stage.camera(pose, proj)
		v.vp = proj.Mul4(pose.Inv()).Mul4(fromWorld)
		x.views = append(x.views, v)
		if i == 0 {
			s.Camera = x.stage.camera(head, proj)
			x.head = s.Camera
		}
	}
	// Pointers exist for this draw only. Neither picking nor serialization
	// should ever see a ray as part of the user's model.
	rays := msg.Get("rays")
	n := 0
	for i := 0; i < rays.Length(); i++ {
		pose := xrMatrix(rays.Index(i))
		if pose == (Mat4{}) {
			continue
		}
		if n == len(x.pointers) {
			x.pointers = append(x.pointers, xrPointer())
		}
		x.positionPointer(x.pointers[n], pose)
		n++
	}
	for _, p := range x.pointers[:n] {
		s.Add(p)
		defer p.Remove()
	}
	hands := msg.Get("hands")
	for i := 0; i < hands.Length(); i++ {
		if i == len(x.hands) {
			x.hands = append(x.hands, xrHand())
		}
		var buf [400]byte
		joints := hands.Index(i)
		js.CopyBytesToGo(buf[:], js.Global().Get("Uint8Array").New(joints.Get("buffer")))
		var points [25]Vec4
		for j := range points {
			for k := range 4 {
				points[j][k] = math.Float32frombits(binary.LittleEndian.Uint32(buf[j*16+k*4:]))
			}
		}
		hand := x.hands[i]
		hand.matrix = x.stage.worldFromSpace()
		xrJoints(hand, points)
		s.Add(hand)
		defer hand.Remove()
	}
	if !x.stage.placed && msg.Get("surface").Truthy() {
		if x.reticle == nil {
			m := Paint(0x00edcb)
			m.Unlit = true
			x.reticle = Mesh(Torus(.55, .006, 64, 6), m)
			x.reticle.CastShadow = false
		}
		x.reticle.matrix = xrTranslate(x.stage.pivot)
		size := x.size / x.stage.metres
		x.reticle.Position = Vec3{0, .001 / x.stage.metres, 0}
		x.reticle.Scale = Vec3{size, size, size}
		s.Add(x.reticle)
		defer x.reticle.Remove()
	}
	return x.renderer.renderViews(s, x.views, glOutput{fbo: msg.Get("target"), xr: true, transparent: msg.Get("transparent").Bool()})
}

func xrPointer() *Object {
	p := Group("XR pointer")
	p.CastShadow = false
	m := Paint(0x009fe8)
	m.Unlit = true
	p.Add(Mesh(Cylinder(.0015, 1, 8), m))
	m = Paint(0xff652d)
	m.Unlit = true
	p.Add(Mesh(Sphere(.008, 10), m))
	return p
}

func (x *xrRenderer) positionPointer(p *Object, pose Mat4) {
	origin, dir := x.ray(pose)
	hit, found := x.app.Scene().RaycastRay(origin, dir)
	dist := float32(2)
	if found {
		dist = hit.Distance * x.stage.metres
	}
	p.matrix = x.stage.worldFromSpace().Mul4(pose)
	shaft, dot := p.children[0], p.children[1]
	shaft.Position = Vec3{0, 0, -dist * .5}
	shaft.Rotation = mgl32.QuatRotate(-math.Pi/2, Vec3{1, 0, 0})
	shaft.Scale = Vec3{1, dist, 1}
	dot.Position = Vec3{0, 0, -dist}
	dot.Hidden = !found
}
