package surfaces

import (
	"errors"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// BranchSnow belongs to a rooted branch instance. Tip is the rest offset
// from its pivot in world metres. Normal is the collecting side's unit
// normal. Area is m², stiffness is N m/rad and load is kg.
type BranchSnow struct {
	Tip, Normal     mgl32.Vec3
	Area, Stiffness float32
	Load, Angle     float32
}

// SnowRelease is a clump or meltwater leaving the branch, in kg.
type SnowRelease struct {
	At           mgl32.Vec3
	Clump, Water float32
}

func (s BranchSnow) rotation() mgl32.Mat4 {
	axis := s.Tip.Cross(mgl32.Vec3{0, -1, 0})
	if s.Angle == 0 || axis.LenSqr() < 1e-8 {
		return mgl32.Ident4()
	}
	return mgl32.HomogRotate3D(s.Angle, axis.Normalize())
}

func (s BranchSnow) pose(inst *gfx.Instance) {
	if s.Angle != 0 {
		origin := inst.Transform.Col(3)
		inst.Transform = s.rotation().Mul4(inst.Transform)
		inst.Transform.SetCol(3, origin)
	}
	if s.Area > 0 && s.Load > 0 {
		cover := min(1, s.Load/(s.Area*2))
		for i, a := range [3]float32{.88, .92, 1} {
			inst.Color[i] += cover * (a - inst.Color[i])
		}
	}
}

// StepSnow projects snowfall onto the current branch, applies gravity
// torque and sheds a clump when flex or warming defeats adhesion.
// Snow is the forecast intensity [0,1] and temperature is in °C.
func (p *Plant) StepSnow(dt, snow, temperature float32) (SnowRelease, error) {
	s := &p.Snow
	if !(dt >= 0 && dt <= 1 && snow >= 0 && snow <= 1 && mgl32.Abs(temperature) < 1000 && s.Area > 0 && s.Area <= 1e4 && s.Stiffness > 0 && s.Stiffness < 1e10 && s.Load >= 0 && s.Load < 1e8 && s.Angle >= 0 && s.Angle <= 1.5 && s.Tip.LenSqr() < 1e6 && mgl32.Abs(s.Normal.LenSqr()-1) < .001) {
		return SnowRelease{}, errors.New("surfaces: invalid branch or snow input")
	}
	if dt == 0 {
		return SnowRelease{}, nil
	}
	rot := s.rotation()
	up := rot.Mul4x1(s.Normal.Vec4(0))[1]
	s.Load += s.Area * dt * max(0, up) * snow
	melt := min(s.Load, s.Area*dt*max(0, temperature)*.02)
	s.Load -= melt
	tip := rot.Mul4x1(s.Tip.Vec4(0)).Vec3()
	lever := .5 * mgl32.Vec2{tip[0], tip[2]}.Len()
	target := min(1.3, 9.81*s.Load*lever/s.Stiffness)
	s.Angle += (target - s.Angle) * (1 - float32(math.Exp(-7*float64(dt))))
	at := p.Rest.Transform.Col(3).Vec3().Add(s.rotation().Mul4x1(s.Tip.Vec4(0)).Vec3())
	out := SnowRelease{At: at, Water: melt}
	limit := max(.15, .65-.08*max(0, temperature))
	if s.Load > 0 && (s.Angle > limit || up < .25 || s.Load > s.Area*(3+10*limit)) {
		out.Clump = .9 * s.Load
		s.Load -= out.Clump
	}
	return out, nil
}
