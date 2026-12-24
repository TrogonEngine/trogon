// Package vec is a stand-in for the engine's kernel package.
package vec

type Mat4 [16]float32

func MulMat4Batch(dst, a, b []Mat4)       {}
func MulMat4BatchScalar(dst, a, b []Mat4) {}
