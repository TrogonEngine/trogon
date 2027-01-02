package gameplay

import (
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// MaterialResponse drives one mesh's tint and optional surface swap.
// Value is a normalized game input. Signal and interaction fade from
// full strength to zero over the specified number of fixed ticks.
//
//god3:component name=gameplay.material_response id=53 version=1
type MaterialResponse struct {
	Input        uint8      `god3:"id=1,name=input,class=authored,max=3,enum=value|signal|interaction|flag"`
	Value        float32    `god3:"id=2,name=value,class=authored,min=0,max=1"`
	Channel      uint8      `god3:"id=3,name=channel,class=authored,min=1,max=32"`
	Ticks        uint32     `god3:"id=4,name=ticks,class=authored,min=1"`
	Tint         mgl32.Vec4 `god3:"id=5,name=tint,class=authored,min=0,colour"`
	Material     uuid.UUID  `god3:"id=6,name=material,class=authored,ref=asset:material"`
	Threshold    float32    `god3:"id=7,name=threshold,class=authored,min=0,max=1"`
	Pending      bool       `god3:"id=8,name=pending,class=runtime"`
	Remaining    uint32     `god3:"id=9,name=remaining,class=runtime"`
	Active       bool       `god3:"id=10,name=active,class=runtime"`
	BaseTint     mgl32.Vec4 `god3:"id=11,name=base_tint,class=runtime"`
	BaseMaterial uuid.UUID  `god3:"id=12,name=base_material,class=runtime"`
}

const (
	ResponseValue uint8 = iota
	ResponseSignal
	ResponseInteraction
	ResponseFlag
)

func DefaultMaterialResponse() MaterialResponse {
	return MaterialResponse{Channel: 1, Ticks: 12, Tint: mgl32.Vec4{1, .15, .05, 1}, Threshold: .5}
}

// Preview is stateless. The source mesh and shared material are never
// modified, even when several objects use the same material asset.
func (r MaterialResponse) Preview(base gfx.MeshInstance, strength float32) gfx.MeshInstance {
	if !(strength > 0) {
		return base
	}
	strength = min(strength, 1)
	base.Color = base.Color.Mul(1 - strength).Add(r.Tint.Mul(strength))
	if r.Material != (uuid.UUID{}) && strength >= r.Threshold {
		base.Material = r.Material
	}
	return base
}

// Reset immediately relinquishes ownership of the instance before a game
// removes the response or assigns a new base material.
func (r *MaterialResponse) Reset(mesh *gfx.MeshInstance) {
	if r.Active {
		mesh.Color, mesh.Material = r.BaseTint, r.BaseMaterial
	}
	r.Active, r.Pending, r.Remaining = false, false, 0
	r.BaseTint, r.BaseMaterial = mgl32.Vec4{}, uuid.UUID{}
}

func (r *MaterialResponse) step(mesh *gfx.MeshInstance, flag bool) {
	strength := r.Value
	switch r.Input {
	case ResponseSignal, ResponseInteraction:
		ticks := max(r.Ticks, 1)
		if r.Pending {
			r.Remaining = ticks
		}
		strength = float32(r.Remaining) / float32(ticks)
		if r.Remaining > 0 {
			r.Remaining--
		}
	case ResponseFlag:
		strength = 0
		if flag {
			strength = 1
		}
	}
	r.Pending = false
	if !(strength > 0) {
		r.Reset(mesh)
		return
	}
	if !r.Active {
		r.BaseTint, r.BaseMaterial = mesh.Color, mesh.Material
		r.Active = true
	}
	base := *mesh
	base.Color, base.Material = r.BaseTint, r.BaseMaterial
	*mesh = r.Preview(base, strength)
}
