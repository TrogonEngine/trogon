package scene3d

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// xrStage maps the application's world to a tracked space in metres. Keep
// this out of the scene graph so saving and ending a session leave it intact.
type xrStage struct {
	pivot              Vec3
	metres             float32
	anchor, grabOffset Mat4
	placed             bool
}

func (r *xrStage) fit(lo, hi Vec3, size float32, ar bool) {
	*r = xrStage{metres: 1, anchor: mgl32.Ident4()}
	if size <= 0 {
		r.placed = true
		return
	}
	r.metres = size / max(hi.Sub(lo).Len(), .00001)
	r.pivot = lo.Add(hi).Mul(.5)
	if ar {
		r.pivot[1] = lo[1]
	}
}

func xrTranslate(p Vec3) Mat4 { return mgl32.Translate3D(p[0], p[1], p[2]) }
func xrScale(k float32) Mat4  { return mgl32.Scale3D(k, k, k) }

// Align local Y with a detected surface. Preserve the model's upright
// orientation on horizontal surfaces even if the viewer tilts their head.
func (r *xrStage) place(head, surface Mat4, ar bool) {
	eye := head.Col(3).Vec3()
	up := Vec3{0, 1, 0}
	forward := head.Col(2).Vec3().Mul(-1)
	flat := unit(Vec3{forward[0], 0, forward[2]}, Vec3{0, 0, -1})
	origin := eye.Add(flat.Mul(1.65)).Sub(up.Mul(.13))
	if ar {
		if surface != (Mat4{}) {
			origin = surface.Col(3).Vec3()
			up = unit(surface.Col(1).Vec3(), up)
		} else {
			origin = eye.Add(forward.Mul(1.15)).Sub(up.Mul(.24))
		}
	}
	z := eye.Sub(origin)
	x := unit(up.Cross(z), perpendicular(up))
	r.anchor = mgl32.Mat4FromCols(x.Vec4(0), up.Vec4(0), x.Cross(up).Vec4(0), origin.Vec4(1))
}

// Anchor poses are rigid, in reference-space metres. The fitted model's
// scale and foot pivot belong to the stage and must not be saved in an anchor.
func (r *xrStage) rigidPose() (Vec3, mgl32.Quat) {
	return r.anchor.Col(3).Vec3(), mgl32.Mat4ToQuat(r.anchor).Normalize()
}

func (r *xrStage) track(pose Mat4) bool {
	if r.metres == 0 || r.grabOffset != (Mat4{}) || pose == (Mat4{}) {
		return false
	}
	// Reject invalid or singular poses before computing picking rays.
	for _, x := range pose {
		if !finite(x) {
			return false
		}
	}
	if pose.Row(3).Sub(Vec4{0, 0, 0, 1}).LenSqr() > 1e-8 {
		return false
	}
	rot := pose.Mat3()
	if rot.Det() <= 0 {
		return false
	}
	// Use absolute error around the zero off-diagonal entries.
	for _, x := range rot.Transpose().Mul3(rot).Sub(mgl32.Ident3()) {
		if !(x >= -1e-3 && x <= 1e-3) {
			return false
		}
	}
	r.placed, r.anchor = true, pose
	return true
}

func (r *xrStage) spaceFromWorld() Mat4 {
	return r.anchor.Mul4(xrScale(r.metres)).Mul4(xrTranslate(r.pivot.Mul(-1)))
}

func (r *xrStage) worldFromSpace() Mat4 {
	// Invert the rigid part separately. Inverting the full matrix loses
	// accuracy when rendering e.g. a scene measured in millimetres.
	return xrTranslate(r.pivot).Mul4(xrScale(1 / r.metres)).Mul4(r.anchor.Inv())
}

func (r *xrStage) grab(grip Mat4) {
	r.placed = true
	r.grabOffset = grip.Inv().Mul4(r.anchor)
}

func (r *xrStage) follow(grip Mat4) {
	if r.grabOffset != (Mat4{}) {
		r.anchor = grip.Mul4(r.grabOffset)
	}
}

func (r *xrStage) camera(pose, projection Mat4) Camera {
	world := r.worldFromSpace().Mul4(pose)
	origin := world.Col(3).Vec3()
	return Camera{Position: origin, Target: origin.Sub(world.Col(2).Vec3()),
		Up: world.Col(1).Vec3().Normalize(), Near: .02 / r.metres, Far: 1000 / r.metres,
		FOV: float32(360 / math.Pi * math.Atan(1/math.Abs(float64(projection[5]))))}
}

// Joint spheres and links are instanced. A missing pose hides both its
// joint and any links that depend on it until tracking resumes.
func xrHand() *Object {
	hand := Group("XR hand")
	hand.CastShadow = false
	joint, bone := Sphere(1, 10), Cylinder(1, 1, 8)
	shell := Paint(0xbadff4)
	shell.Emissive = shell.Base.Vec3().Mul(.25)
	tip := Paint(0x00edcb)
	tip.Unlit = true
	for i := range 25 {
		m := shell
		if i%5 == 4 {
			m = tip
		}
		hand.Add(Mesh(joint, m))
	}
	for range 24 {
		hand.Add(Mesh(bone, shell))
	}
	return hand
}

func xrJoints(hand *Object, poses [25]Vec4) {
	for i, p := range poses {
		ball := hand.children[i]
		radius := p[3]
		ball.Hidden = !(radius > 0 && radius <= .1 && finite(p[0]) && finite(p[1]) && finite(p[2]))
		if !ball.Hidden {
			ball.Position = p.Vec3()
			ball.Scale = Vec3{radius, radius, radius}
		}
		if i == 0 {
			continue
		}
		parent := i - 1
		if i%5 == 0 {
			parent = 0
		}
		link := hand.children[24+i]
		link.Hidden = true
		if hand.children[parent].Hidden || ball.Hidden {
			continue
		}
		a := poses[parent]
		delta := p.Vec3().Sub(a.Vec3())
		length := delta.Len()
		if length < 1e-6 {
			continue
		}
		thickness := (a[3] + radius) * .43
		link.Hidden = false
		link.Position = a.Vec3().Add(delta.Mul(.5))
		link.Rotation = mgl32.QuatBetweenVectors(Vec3{0, 1, 0}, delta.Mul(1/length))
		link.Scale = Vec3{thickness, length, thickness}
	}
}
