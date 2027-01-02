// Package bits has one function per rule of exacttest.
package bits

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/exact"
)

func GoodSum(x, y, z float64) float64 { return float64(x*y) + z }

func GoodMath(x, y float64) float64 { return math.Mod(math.Sqrt(x), math.Floor(y)) }

func GoodExact(x float64) float64 { return exact.Sin(x) + 1 }

func GoodVector(a, b mgl32.Vec3) mgl32.Vec3 { return a.Add(b).Mul(2) }

func BadSum(x, y, z float64) float64 { return x*y + z }

func times(x, y float64) float64 { return x * y }

func BadInlined(x, y, z float64) float64 { return times(x, y) + z }

func BadMath(x float64) float64 { return math.Sin(x) }

func BadVector(q mgl32.Quat, v mgl32.Vec3) mgl32.Vec3 { return q.Rotate(v) }

func BadDeep(a, b mgl32.Vec3) mgl32.Quat { return mgl32.QuatBetweenVectors(a, b) }
