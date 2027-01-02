package studio

import (
	"fmt"
	"image"
	"math"
	"slices"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// Orthographic inspection. Distance is in quarter stops from the original
// framing. The pivot can follow an animated joint or the worn part in a slot.
type meshCamera struct {
	yaw, pitch  int
	distance    float64 // a typed one may lie between two stops
	joint, slot string
	portrait    bool
}

func (c meshCamera) factor() float32 { return float32(math.Exp2(c.distance / 4)) }

type meshProjection struct {
	pivot    vec
	rotation mgl32.Mat3
	scale    float32
}

func (p meshProjection) project(v vec) vec {
	return p.rotation.Mul3x1(v.Sub(p.pivot)).Mul(p.scale)
}

// Resolve the target before draw overwrites posed vertices with screen positions.
func (m *characterMesh) pivot() vec {
	c := &m.camera
	if c.joint != "" {
		for _, s := range m.sources {
			for _, n := range s.nodes {
				if n.joint && n.name == c.joint {
					return n.world.Col(3).Vec3()
				}
			}
		}
		c.joint = ""
	}
	if c.slot != "" || c.portrait {
		center, extent := m.focusBounds(c.slot, c.portrait)
		if extent[0] >= 0 {
			return center
		}
		c.slot, c.portrait = "", false
	}
	return m.center
}

// meshTarget is where a slot is in the bind pose and the joint it follows.
type meshTarget struct {
	source         *meshSource
	bone           meshJoint
	center, extent vec
}

// fitTargets measures the slots while the parts are in the bind pose, so that
// the engine's view can follow one without skinning it again.
func (m *characterMesh) fitTargets() {
	m.targets = map[string]meshTarget{}
	for _, s := range m.sources {
		for _, p := range s.parts {
			names := []string{p.slot}
			if !p.hidden && (strings.EqualFold(p.slot, "head") || strings.EqualFold(p.slot, "face")) {
				names = append(names, "")
			}
			for _, name := range names {
				if _, ok := m.targets[name]; ok {
					continue
				}
				t := meshTarget{source: s, bone: meshJoint{node: p.node, inverse: s.nodes[p.node].world.Inv()}}
				if len(p.skin) > 0 {
					sum := map[uint16]float32{}
					best := p.joints[0][0]
					for i, ws := range p.weights {
						for k, w := range ws {
							j := p.joints[i][k]
							if sum[j] += w; sum[j] > sum[best] {
								best = j
							}
						}
					}
					t.bone = p.skin[best]
				}
				t.center, t.extent = m.focusBounds(name, name == "")
				m.targets[name] = t
			}
		}
	}
}

// posedPivot is pivot for a skeleton placed without its vertices.
func (m *characterMesh) posedPivot() vec {
	c := m.camera
	if c.joint == "" && (c.slot != "" || c.portrait) {
		if t, ok := m.targets[c.slot]; ok {
			return t.source.nodes[t.bone.node].world.Mul4(t.bone.inverse).Mul4x1(t.center.Vec4(1)).Vec3()
		}
	}
	return m.pivot()
}

// Follow the worn head and face together. Fit once in the bind pose so
// talking, blinking and turning the head cannot pump the portrait zoom.
func (m *characterMesh) focusBounds(slot string, portrait bool) (vec, vec) {
	lo, hi := vec{1e8, 1e8, 1e8}, vec{-1e8, -1e8, -1e8}
	for _, s := range m.sources {
		for _, p := range s.parts {
			if portrait {
				if p.hidden || (!strings.EqualFold(p.slot, "head") && !strings.EqualFold(p.slot, "face")) {
					continue
				}
			} else if p.slot != slot {
				continue
			}
			for _, v := range p.posed {
				for i, x := range v {
					lo[i], hi[i] = min(lo[i], x), max(hi[i], x)
				}
			}
		}
	}
	return lo.Add(hi).Mul(.5), hi.Sub(lo)
}

func (m *characterMesh) canPortrait() bool {
	return m.portraitExtent[0] > 1e-6 && m.portraitExtent[1] > 1e-6
}

func (m *characterMesh) projection(w, h float32) meshProjection {
	c := m.camera
	rot := mgl32.HomogRotate3DX(mgl32.DegToRad(float32(c.pitch))).Mul4(mgl32.HomogRotate3DY(mgl32.DegToRad(float32(-c.yaw)))).Mat3()
	// Fit the rotated bind box, independent of animation and morphs.
	bounds := m.extent
	if c.portrait {
		bounds = m.portraitExtent
	}
	extent := func(row int) float32 {
		var d float32
		for i, v := range rot.Row(row) {
			d += max(v, -v) * bounds[i]
		}
		return max(d, 1e-6)
	}
	scale := .84 * min(w/extent(0), h/extent(1)) / c.factor()
	return meshProjection{m.target, rot, scale}
}

func (cam *meshCamera) orbit(d int) { cam.yaw = (cam.yaw + 360 + d*15) % 360 }
func (cam *meshCamera) tilt(d int)  { cam.pitch = max(-90, min(90, cam.pitch+d*10)) }
func (cam *meshCamera) move(d int)  { cam.distance = max(-12, min(8, cam.distance+float64(d))) }

func (c *characterView) cameraKey(key platform.Key) bool {
	if key == platform.KeyO {
		c.showCamera = !c.showCamera
		c.showLight = false
		return true
	}
	if !c.showCamera {
		return false
	}
	cam := &c.mesh.camera
	switch key {
	case platform.KeyQ:
		cam.orbit(-1)
	case platform.KeyE:
		cam.orbit(1)
	case platform.KeyW:
		cam.tilt(1)
	case platform.KeyS:
		cam.tilt(-1)
	case platform.KeyMinus:
		cam.move(1)
	case platform.KeyEqual:
		cam.move(-1)
	case platform.KeyP:
		if c.mesh.canPortrait() {
			*cam = meshCamera{portrait: true}
		}
	case platform.Key0:
		*cam = meshCamera{}
	default:
		return false
	}
	return true
}

func (e *studio) paintCamera(p painter, dock image.Rectangle) {
	c := &e.char
	cam := &c.mesh.camera
	x, z := dock.Min.X+pad, dock.Max.X-pad
	y := p.panel(dock, "Camera", "Preview only") + 10
	row := func(label, field, value string, step func(int), n *number) {
		split := x + 72
		p.text(image.Rect(x, y, split, y+ctlH), label, theme.Small, theme.Soft, false)
		var pair [2]button
		for i, d := range []int{-1, 1} {
			pair[i] = button{field: "camera/" + field, step: d, do: func() { step(d) }}
		}
		if at := image.Rect(split, y, z, y+ctlH); n != nil {
			p.stepNumber(at, "", value, 0, &pair, *n)
		} else {
			p.stepper(at, "", value, 0, &pair)
		}
		y += ctlH + 5
	}
	row("Yaw", "yaw", fmt.Sprintf("%d°", cam.yaw), cam.orbit, &number{unit: "°", now: float64(cam.yaw), lo: -endless, hi: endless, whole: true,
		set: func(v float64) error { cam.yaw = (int(math.Mod(v, 360)) + 360) % 360; return nil }})
	row("Pitch", "pitch", fmt.Sprintf("%+d°", cam.pitch), cam.tilt, &number{unit: "°", now: float64(cam.pitch), lo: -90, hi: 90, whole: true,
		set: func(v float64) error { cam.pitch = int(v); return nil }})
	row("Distance", "distance", fmt.Sprintf("%.0f%%", 100*cam.factor()), cam.move, &number{unit: "%", now: float64(100 * cam.factor()), lo: 12.5, hi: 400,
		set: func(v float64) error { cam.distance = max(-12, min(8, 4*math.Log2(v/100))); return nil }})
	mid := (x + z) / 2
	for i, angle := range []int{90, 180} {
		a, b := x, mid-2
		if i == 1 {
			a, b = mid+2, z
		}
		label := []string{"Profile", "Back"}[i]
		active := cam.yaw == angle && cam.pitch == 0
		p.button(image.Rect(a, y, b, y+ctlH), action{label: label, primary: active}, button{field: "camera/" + label, selected: active, do: func() { cam.yaw, cam.pitch = angle, 0 }})
	}
	y += ctlH + 5
	p.button(image.Rect(x, y, mid-2, y+ctlH), action{label: "Portrait", key: "P", off: !c.mesh.canPortrait(), primary: cam.portrait}, press(platform.KeyP, false))
	p.button(image.Rect(mid+2, y, z, y+ctlH), action{label: "Reset", key: "0"}, press(platform.Key0, false))
	y = p.section(dock, y+ctlH+8, "Focus", "")
	slot := c.slotID()
	asm := c.ed.Assembly()
	_, worn := asm.Slot(slot)
	p.button(image.Rect(x, y, z, y+ctlH), action{label: "Part / " + humanize(slot), off: !worn, primary: slot == cam.slot}, button{field: "camera/part", selected: slot == cam.slot, do: func() { cam.slot, cam.joint, cam.portrait = slot, "", false }})
	y += ctlH + 5
	joints := asm.Joints
	if len(joints) > 0 {
		if !slices.Contains(joints, c.cameraJoint) {
			c.cameraJoint = joints[0]
		}
		row("Joint", "joint", c.cameraJoint, func(d int) { c.cameraJoint = joints[(slices.Index(joints, c.cameraJoint)+d+len(joints))%len(joints)] }, nil)
		active := cam.joint == c.cameraJoint
		p.button(image.Rect(x, y, z, y+ctlH), action{label: "Focus joint", primary: active}, button{field: "camera/focus", selected: active, do: func() { cam.joint, cam.slot, cam.portrait = c.cameraJoint, "", false }})
		y += ctlH + 5
	}
	target := "Whole character"
	if cam.portrait {
		target = "Portrait"
	}
	if cam.slot != "" {
		target = "Part / " + cam.slot
	}
	if cam.joint != "" {
		target = "Joint / " + cam.joint
	}
	p.pair(x, z, y, "Following", target, theme.Jade)
	p.button(image.Rect(x, dock.Max.Y-pad-ctlH, z, dock.Max.Y-pad), action{label: "Show morphs", key: "O"}, press(platform.KeyO, false))
}
