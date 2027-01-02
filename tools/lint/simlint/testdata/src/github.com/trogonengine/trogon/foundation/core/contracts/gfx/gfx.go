// Package gfx is a stand-in for the render contracts.
package gfx

type Packet struct{ Instances int }

const SceneLightComponentID = 7

// SceneLight is a component of the world.
type SceneLight struct{ Intensity float32 }

func (l *SceneLight) Dim() { l.Intensity /= 2 }

func Last() *Packet { return &Packet{} }

type Pose struct {
	Position [3]float32
	Scale    float32
}

func IdentityPose() Pose { return Pose{Scale: 1} }

func (p Pose) Mat4() [16]float32 { return [16]float32{} }

type Interpolated struct {
	Prev, Curr Pose
	Teleport   bool
}

func NewInterpolated(p Pose) Interpolated { return Interpolated{Prev: p, Curr: p} }

func (s *Interpolated) Step(next Pose)          { s.Prev, s.Curr = s.Curr, next }
func (s *Interpolated) Warp(p Pose)             { s.Prev, s.Curr, s.Teleport = p, p, true }
func (s *Interpolated) Pose(alpha float32) Pose { return s.Curr }
