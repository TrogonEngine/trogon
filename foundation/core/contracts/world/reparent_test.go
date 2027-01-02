package world_test

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

func quat(deg float32, axis mgl32.Vec3) mgl32.Quat {
	return mgl32.QuatRotate(mgl32.DegToRad(deg), axis.Normalize())
}

// closeGlobal reports whether two placements agree within a relative
// float32 tolerance. A quaternion and its negation are the same rotation.
func closeGlobal(a, b world.GlobalTransform) bool {
	const eps = 1e-5
	near := func(x, y float32) bool {
		return math.Abs(float64(x-y)) <= eps*math.Max(1, math.Max(math.Abs(float64(x)), math.Abs(float64(y))))
	}
	for i := range 3 {
		if !near(a.Position[i], b.Position[i]) || !near(a.Scale[i], b.Scale[i]) {
			return false
		}
	}
	same, flipped := near(a.Rotation.W, b.Rotation.W), near(a.Rotation.W, -b.Rotation.W)
	for i := range 3 {
		same = same && near(a.Rotation.V[i], b.Rotation.V[i])
		flipped = flipped && near(a.Rotation.V[i], -b.Rotation.V[i])
	}
	return same || flipped
}

// TestKeepWorld: the solved local transform puts the entity back where it
// was under the engine's composition, in every case; the shear residual is
// 0 where a translate-rotate-scale can hold the placement and reports the
// shear's size where it cannot.
func TestKeepWorld(t *testing.T) {
	child := world.GlobalTransform{Position: mgl32.Vec3{3, -2, 5}, Rotation: quat(45, mgl32.Vec3{0, 0, 1}), Scale: mgl32.Vec3{1, 1, 1}}
	cases := []struct {
		name   string
		parent world.GlobalTransform
		child  world.GlobalTransform
		want   float64 // the residual; -1 for "above ShearTolerance"
	}{
		{"identity parent", world.IdentityGlobal(), child, 0},
		{"uniform scale and rotation", world.GlobalTransform{Position: mgl32.Vec3{1, 2, 3}, Rotation: quat(70, mgl32.Vec3{1, 2, 0.5}), Scale: mgl32.Vec3{2.5, 2.5, 2.5}}, child, 0},
		{"uniform scale, scaled child", world.GlobalTransform{Position: mgl32.Vec3{-4, 0, 1}, Rotation: quat(-130, mgl32.Vec3{0, 1, 1}), Scale: mgl32.Vec3{0.5, 0.5, 0.5}},
			world.GlobalTransform{Position: mgl32.Vec3{0, 7, 0}, Rotation: quat(33, mgl32.Vec3{1, 1, 1}), Scale: mgl32.Vec3{3, 1, 0.25}}, 0},
		{"negative uniform scale", world.GlobalTransform{Rotation: quat(20, mgl32.Vec3{0, 1, 0}), Scale: mgl32.Vec3{-2, -2, -2}}, child, 0},
		{"non-uniform scale, aligned child", world.GlobalTransform{Rotation: quat(30, mgl32.Vec3{0, 1, 0}), Scale: mgl32.Vec3{2, 1, 1}},
			world.GlobalTransform{Rotation: quat(30, mgl32.Vec3{0, 1, 0}), Scale: mgl32.Vec3{1, 1, 1}}, 0},
		{"non-uniform scale, child turned 90 degrees", world.GlobalTransform{Scale: mgl32.Vec3{2, 1, 1}, Rotation: mgl32.QuatIdent()},
			world.GlobalTransform{Rotation: quat(90, mgl32.Vec3{0, 0, 1}), Scale: mgl32.Vec3{1, 1, 1}}, 0},
		// The documented example: S(1/2,1,1)·R(45° about z) maps x and y to
		// (c/2, s, 0) and (-s/2, c, 0), whose |cos| is (3/8)/(5/8) = 0.6.
		{"non-uniform scale, child turned 45 degrees", world.GlobalTransform{Scale: mgl32.Vec3{2, 1, 1}, Rotation: mgl32.QuatIdent()}, child, 0.6},
		{"non-uniform scale and rotation", world.GlobalTransform{Position: mgl32.Vec3{1, 1, 1}, Rotation: quat(30, mgl32.Vec3{0, 1, 0}), Scale: mgl32.Vec3{1, 3, 1}}, child, -1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			local, res, err := world.KeepWorld(tc.parent, tc.child)
			if err != nil {
				t.Fatal(err)
			}
			if got := world.Compose(tc.parent, local); !closeGlobal(got, tc.child) {
				t.Fatalf("the entity moved: composed back to %+v, want %+v", got, tc.child)
			}
			r := world.Reparent{Local: local, ShearResidual: res}
			switch {
			case tc.want == 0:
				if res > 1e-6 || len(r.Warnings()) != 0 {
					t.Fatalf("residual %g, warnings %+v; want none", res, r.Warnings())
				}
			case tc.want < 0:
				if res <= world.ShearTolerance {
					t.Fatalf("residual %g, want a shear", res)
				}
			default:
				if math.Abs(res-tc.want) > 1e-6 {
					t.Fatalf("residual %g, want %g", res, tc.want)
				}
			}
			if tc.want != 0 {
				w := r.Warnings()
				if len(w) != 1 || w[0].Code != "shear_residual" || w[0].Size != res {
					t.Fatalf("warnings %+v, want one shear_residual of size %g", w, res)
				}
			}
		})
	}

	// A parent squashed flat on one axis cannot be inverted.
	_, _, err := world.KeepWorld(world.GlobalTransform{Rotation: mgl32.QuatIdent(), Scale: mgl32.Vec3{1, 0, 1}}, child)
	if core.CodeOf(err) != core.CodeInvalid {
		t.Fatalf("zero parent scale: got %v, want invalid", err)
	}
}
