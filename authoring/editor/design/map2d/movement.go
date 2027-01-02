package map2d

import (
	"fmt"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Movement is an individual character's side-view controller profile.
// Gravity applies only to this character. Movable tiles use world gravity.
//
//god3:component name=map2d.movement id=204 version=1
type Movement struct {
	Speed     float32 `god3:"id=1,name=speed,class=authored,min=0,max=50,unit=m/s"`
	JumpSpeed float32 `god3:"id=2,name=jump_speed,class=authored,min=0,max=50,unit=m/s"`
	Gravity   float32 `god3:"id=3,name=gravity,class=authored,min=1,max=100,unit=m/s²"`
	MaxFall   float32 `god3:"id=4,name=max_fall,class=authored,min=1,max=100,unit=m/s"`
}

func DefaultMovement() Movement {
	return Movement{Speed: Speed, JumpSpeed: JumpSpeed, Gravity: Gravity, MaxFall: MaxFall}
}

// ApplyGravity advances vertical velocity by one fixed step. Explicitly
// round the impulse before subtraction so a fused multiply-subtract cannot
// change the character's velocity at the top of a jump.
func (m Movement) ApplyGravity(speed, seconds float32) float32 {
	return max(-m.MaxFall, speed-float32(m.Gravity*seconds))
}

func GetMovement(st world.Store, e world.Entity) Movement {
	if p, ok := st.Get(e, MovementComponentID).(*Movement); ok {
		return *p
	}
	return DefaultMovement()
}

func (m Movement) Validate() error {
	// Positive tests also reject NaNs. Check raw store writes before Play.
	if !(m.Speed >= 0 && m.Speed <= 50 && m.JumpSpeed >= 0 && m.JumpSpeed <= 50 && m.Gravity >= 1 && m.Gravity <= 100 && m.MaxFall >= 1 && m.MaxFall <= 100) {
		return fmt.Errorf("invalid movement profile: %+v", m)
	}
	return nil
}

// SetMovement adds or updates the authored profile as one undo step.
func SetMovement(d *document.Document, id uuid.UUID, m Movement) error {
	if err := m.Validate(); err != nil {
		return err
	}
	st, _ := world.StoreOf(d.World())
	e, ok := st.Lookup(id)
	if !ok {
		return fmt.Errorf("missing character %s", id)
	}
	if info, ok := st.Get(e, world.EditorInfoComponentID).(*world.EditorInfo); ok && info.Locked {
		return fmt.Errorf("locked character %s", id)
	}
	if _, role := Bounds(st, e); role != Player || !st.Has(e, world.TransformComponentID) {
		return fmt.Errorf("movement requires a 2D character")
	}
	if GetMovement(st, e) == m {
		return nil
	}
	return editSetting(d, st, e, "Set character movement", &m)
}
