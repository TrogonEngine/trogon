package character

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/actors/characters"
)

// JointOffset is a preset-wide correction to a joint. Translation is in
// parent-space glTF units. Rotation uses the body track convention in radians.
type JointOffset struct {
	Translation [3]float32 `json:"translation"`
	Yaw         float32    `json:"yaw"`
	Pitch       float32    `json:"pitch"`
	Roll        float32    `json:"roll"`
}

func (o JointOffset) valid() bool {
	for _, v := range [...]float32{o.Yaw, o.Pitch, o.Roll, o.Translation[0], o.Translation[1], o.Translation[2]} {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return false
		}
	}
	return true
}

// Apply corrects the local bind transform before motion and performance.
func (o JointOffset) Apply(bind mgl32.Mat4) mgl32.Mat4 {
	for i, d := range o.Translation {
		bind[12+i] += d
	}
	if o.Yaw == 0 && o.Pitch == 0 && o.Roll == 0 {
		return bind
	}
	// Preserve the original scale along each local axis even for nonuniform
	// or mirrored transforms. Post-multiplying the scaled basis shears it.
	rotation := mgl32.HomogRotate3DY(o.Yaw).Mul4(mgl32.HomogRotate3DX(-o.Pitch)).Mul4(mgl32.HomogRotate3DZ(o.Roll))
	scale := mgl32.Vec3{bind.Col(0).Vec3().Len(), bind.Col(1).Vec3().Len(), bind.Col(2).Vec3().Len()}
	if bind.Mat3().Det() < 0 {
		scale[0] = -scale[0]
	}
	for _, v := range scale {
		if math.Abs(float64(v)) < 1e-8 {
			return bind
		}
	}
	for i, v := range scale {
		for k := range 3 {
			bind[i*4+k] /= v
		}
	}
	return bind.Mul4(rotation).Mul4(mgl32.Scale3D(scale[0], scale[1], scale[2]))
}

func (a *Audition) role(name string) string {
	if src, ok := a.sources[name]; ok {
		return src
	}
	return name
}

// JointTransform samples a skin joint on the audition's own copy. Apply the
// preset correction before the imported clip, then the body and gaze deltas.
func (a *Audition) JointTransform(name string, bind mgl32.Mat4) mgl32.Mat4 {
	if offset, ok := a.offsets[name]; ok {
		bind = offset.Apply(bind)
	}
	local := a.ClipTransform(name, bind)
	var key JointKey
	for i, tr := range a.line.Body {
		if !a.MuteBody && tr.Joint == name {
			key = a.Body[i]
			break
		}
	}
	switch a.role(name) {
	case "head":
		key.Yaw += a.Face.Head.Yaw
		key.Pitch += a.Face.Head.Pitch
	case "eye.L", "eye.R", "leftEye", "rightEye":
		key.Yaw += a.Face.Eyes.Yaw
		key.Pitch += a.Face.Eyes.Pitch
	}
	return (JointOffset{Yaw: float32(key.Yaw), Pitch: float32(key.Pitch), Roll: float32(key.Roll)}).Apply(local)
}

// SetJointOffset changes one joint across all lines. Zero restores the source.
func (e *Editor) SetJointOffset(name string, o JointOffset) error {
	return e.Edit("Base pose "+name, func(p *Preset) error {
		if o == (JointOffset{}) {
			delete(p.Offsets, name)
		} else {
			if p.Offsets == nil {
				p.Offsets = map[string]JointOffset{}
			}
			p.Offsets[name] = o
		}
		return nil
	})
}

func slotIndex(p *Preset, id string) int {
	return slices.IndexFunc(p.Rig.Slots, func(s characters.Slot) bool { return s.ID == id })
}

// LibrarySlots lists slot IDs advertised by part sources but absent from the rig.
func (e *Editor) LibrarySlots() ([]string, error) {
	ids := map[string]bool{}
	err := e.library.visit(e.fsys, e.preset, func(_ string, n node) {
		if strings.TrimSpace(n.slot) != "" && slotIndex(e.preset, n.slot) < 0 {
			ids[n.slot] = true
		}
	})
	return slices.Sorted(maps.Keys(ids)), err
}

// AddSlot appends an empty optional slot. Part IDs remain tied to glTF slot extras.
func (e *Editor) AddSlot(id string) error {
	return e.Edit("Add slot "+id, func(p *Preset) error {
		p.Rig.Slots = append(p.Rig.Slots, characters.Slot{ID: id, Optional: true})
		return nil
	})
}

// RemoveSlot refuses to discard a part as a side effect of editing the rig.
func (e *Editor) RemoveSlot(id string) error {
	return e.Edit("Remove slot "+id, func(p *Preset) error {
		i := slotIndex(p, id)
		if i < 0 {
			return fmt.Errorf("no slot %q", id)
		}
		if e.asm != nil {
			if _, ok := e.asm.Slot(id); ok {
				return fmt.Errorf("empty slot %q before removing it", id)
			}
		}
		p.Rig.Slots = slices.Delete(p.Rig.Slots, i, i+1)
		return nil
	})
}

// SetSlot sets the attachment constraint and whether this slot may be empty.
func (e *Editor) SetSlot(id string, optional bool, attach string) error {
	return e.Edit("Edit slot "+id, func(p *Preset) error {
		i := slotIndex(p, id)
		if i < 0 {
			return fmt.Errorf("no slot %q", id)
		}
		if attach != "" && e.asm != nil && !slices.Contains(e.asm.Joints, attach) {
			return fmt.Errorf("slot %q: unknown joint %q", id, attach)
		}
		p.Rig.Slots[i].Optional, p.Rig.Slots[i].Attach = optional, attach
		return nil
	})
}

// MoveSlot changes a slot's zero-based position and reorders the worn parts.
func (e *Editor) MoveSlot(id string, to int) error {
	return e.Edit("Move slot "+id, func(p *Preset) error {
		i := slotIndex(p, id)
		if i < 0 || to < 0 || to >= len(p.Rig.Slots) {
			return fmt.Errorf("cannot move slot %q to %d", id, to)
		}
		s := p.Rig.Slots[i]
		p.Rig.Slots = slices.Insert(slices.Delete(p.Rig.Slots, i, i+1), to, s)
		return nil
	})
}
