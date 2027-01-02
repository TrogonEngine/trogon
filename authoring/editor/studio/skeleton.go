package studio

import (
	"fmt"
	"image"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/trogonengine/trogon/authoring/editor/panels/character"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

type hierarchyView struct {
	asm             *character.Assembly
	joint           string
	keep            bool
	current, parent string
	page            int
	uses            []character.JointUse
}

func jointParent(s *character.Skeleton, n character.RigNode) string {
	for i := n.Parent; i >= 0; i = s.Nodes[i].Parent {
		if s.Nodes[i].Joint {
			return s.Nodes[i].Name
		}
	}
	return ""
}

func parentLabel(j string) string {
	if j == "" {
		return "Root"
	}
	return j
}

// Read the same Y, negative X, Z convention as JointOffset. A preserved
// parent change across nonuniform scales can introduce shear. In that
// case display the step instead of reporting a misleading Euler angle.
func restAngles(n character.RigNode) ([3]float64, bool) {
	x, y, z := n.Bind.Col(0).Vec3().Normalize(), n.Bind.Col(1).Vec3().Normalize(), n.Bind.Col(2).Vec3().Normalize()
	if n.Bind.Mat3().Det() < 0 {
		x = x.Mul(-1)
	}
	if !(math.Abs(float64(x.Dot(y))) < 1e-5 && math.Abs(float64(y.Dot(z))) < 1e-5 && math.Abs(float64(x.Dot(z))) < 1e-5) {
		return [3]float64{}, false
	}
	pitch := math.Asin(max(-1, min(1, float64(z[1]))))
	yaw, roll := math.Atan2(float64(z[0]), float64(z[2])), math.Atan2(float64(x[1]), float64(y[1]))
	if math.Abs(math.Cos(pitch)) < 1e-6 {
		yaw, roll = math.Atan2(-float64(x[2]), float64(x[0])), 0
	}
	return [3]float64{yaw * 180 / math.Pi, pitch * 180 / math.Pi, roll * 180 / math.Pi}, true
}

// restMatrix is the turn that restAngles reads.
func restMatrix(a [3]float64) mgl32.Mat4 {
	m := mgl64.HomogRotate3DY(mgl64.DegToRad(a[0])).Mul4(mgl64.HomogRotate3DX(-mgl64.DegToRad(a[1]))).Mul4(mgl64.HomogRotate3DZ(mgl64.DegToRad(a[2])))
	var out mgl32.Mat4
	for i, v := range m {
		out[i] = float32(v)
	}
	return out
}

// restTurn is the turn that takes a joint from one set of rest angles to
// another. A rest edit turns the joint from where it is.
func restTurn(from, to [3]float64) character.JointOffset {
	a, _ := restAngles(character.RigNode{Bind: restMatrix(from).Transpose().Mul4(restMatrix(to))})
	return character.JointOffset{Yaw: float32(mgl64.DegToRad(a[0])), Pitch: float32(mgl64.DegToRad(a[1])), Roll: float32(mgl64.DegToRad(a[2]))}
}

func (e *studio) paintHierarchy(p painter, left, mid, right image.Rectangle) {
	v, ed := e.char.rig, e.char.ed
	h := v.hierarchy
	asm := ed.Assembly()
	j := v.joint
	sk := asm.Skeletons[asm.Parts[0].Source]
	node, ok := sk.Joint(j)
	if h.joint != j || h.asm != asm {
		h.joint, h.asm, h.page = j, asm, 0
		h.current = jointParent(sk, node)
		h.parent = h.current
		h.uses = asm.JointUses(ed.Preset(), j)
	}
	y := p.panel(left, "Joints", fmt.Sprint(len(asm.Joints))) + 6
	room := max(1, (left.Max.Y-y-ctlH-2*pad)/rowH)
	first := slices.Index(asm.Joints, j) / room * room
	for _, name := range asm.Joints[first:min(first+room, len(asm.Joints))] {
		n, found := sk.Joint(name)
		note := "Ambiguous"
		if found {
			note = parentLabel(jointParent(sk, n))
		}
		p.row(image.Rect(left.Min.X+6, y, left.Max.X-7, y+rowH-2), entryRow{icon: "person", label: name, note: note, selected: name == j}, button{field: "rig/bone/" + name, do: func() { v.joint = name }})
		y += rowH
	}
	end := left.Max.Y - pad
	p.button(image.Rect(left.Min.X+pad, end-ctlH, left.Max.X-pad, end), action{label: "Back to rig", key: "Esc"}, button{field: "rig/back", do: func() { v.hierarchy = nil }})

	y = p.panel(mid, "Affected", fmt.Sprint(len(h.uses))) + 6
	x, z := mid.Min.X+pad, mid.Max.X-pad
	room = max(1, (mid.Max.Y-y-ctlH-2*pad)/rowH)
	if len(h.uses) == 0 {
		p.paragraph(x, z, y, "Nothing uses this joint. You can change it freely.", theme.Quiet, 3)
	}
	first = h.page * room
	if first >= len(h.uses) {
		h.page, first = 0, 0
	}
	for _, use := range h.uses[first:min(len(h.uses), first+room)] {
		p.pair(x, z, y, use.Kind, use.Name, theme.Bright)
		y += rowH
	}
	if len(h.uses) > room {
		pages := (len(h.uses) + room - 1) / room
		var pair [2]button
		for k, d := range []int{-1, 1} {
			pair[k] = button{field: "rig/usage", step: d, do: func() { h.page = (h.page + d + pages) % pages }}
		}
		p.stepper(image.Rect(x, end-ctlH, z, end), "", fmt.Sprintf("%d / %d", h.page+1, pages), 0, &pair)
	}

	y = p.panel(right, "Skeleton", j) + 6
	x, z = right.Min.X+pad, right.Max.X-pad
	if !ok {
		p.paragraph(x, z, y, "A unique joint name is required to edit the skeleton.", theme.Danger, 4)
		return
	}
	p.button(image.Rect(x, y, z, y+ctlH), action{label: "Rename joint"}, button{field: "rig/rename", do: e.beginRenameJoint})
	y = p.section(right, y+ctlH+8, "Parent", parentLabel(h.current))
	parents := []string{""}
	for _, name := range asm.Joints {
		if name != j {
			parents = append(parents, name)
		}
	}
	var pair [2]button
	for i, d := range []int{-1, 1} {
		pair[i] = button{field: "rig/parent", step: d, do: func() {
			h.parent = parents[(slices.Index(parents, h.parent)+len(parents)+d)%len(parents)]
		}}
	}
	p.stepper(image.Rect(x, y, z, y+ctlH), "", parentLabel(h.parent), 0, &pair)
	y += ctlH + 3
	p.text(image.Rect(x, y, z-49, y+ctlH), "Keep world pose", theme.Small, theme.Soft, false)
	p.switchControl(image.Rect(z-46, y, z, y+ctlH), button{field: "rig/keep", name: "Keep world pose", selected: h.keep, do: func() { h.keep = !h.keep }})
	y += ctlH + 3
	p.button(image.Rect(x, y, z, y+ctlH), action{label: "Change parent", off: h.parent == h.current, primary: true}, button{field: "rig/reparent", do: func() { e.rigChange(ed.ReparentJoint(j, h.parent, h.keep)) }})
	y = p.section(right, y+ctlH+8, "Rest pose", "Local")
	angles, rotationOK := restAngles(node)
	for i, label := range []string{"X", "Y", "Z", "Yaw", "Pitch", "Roll"} {
		p.text(image.Rect(x, y, x+50, y+ctlH), label, theme.Small, theme.Soft, false)
		value := "5° step"
		if i < 3 {
			value = fmt.Sprintf("%+.3f", node.Bind[12+i])
		} else if rotationOK {
			value = fmt.Sprintf("%+.1f°", angles[i-3])
		}
		for k, d := range []int{-1, 1} {
			pair[k] = button{field: "rig/rest/" + label, step: d, do: func() {
				var delta character.JointOffset
				if i < 3 {
					delta.Translation[i] = .01 * float32(d)
				} else {
					axis := [...]*float32{&delta.Yaw, &delta.Pitch, &delta.Roll}
					*axis[i-3] = float32(d) * math.Pi / 36
				}
				e.rigChange(ed.AdjustRest(j, delta))
			}}
		}
		at := image.Rect(x+52, y, z, y+ctlH)
		if i >= 3 && !rotationOK { // a skewed joint has no such angle
			p.stepper(at, "", value, 0, &pair)
			y += ctlH + 4
			continue
		}
		typed := number{now: float64(node.Bind[12+i%3]), lo: -endless, hi: endless, set: func(v float64) error {
			var delta character.JointOffset
			if i < 3 {
				delta.Translation[i] = float32(v - float64(node.Bind[12+i]))
			} else {
				to := angles
				to[i-3] = v
				delta = restTurn(angles, to)
			}
			return e.rigTyped(ed.AdjustRest(j, delta))
		}}
		if i >= 3 {
			typed.now, typed.unit = angles[i-3], "°"
		}
		if label == "Pitch" {
			typed.lo, typed.hi = -90, 90
		}
		p.stepNumber(at, "", value, 0, &pair, typed)
		y += ctlH + 4
	}
	p.paragraph(x, z, y+4, "Rest edits rebind the skin. Rigid parts follow the joint.", theme.Quiet, 3)
}
