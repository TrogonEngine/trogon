// Package vec holds the engine's batch math kernels: loops over slices of
// float32 data that the frame runs thousands of times (culling, matrix
// products, joint palettes, transform blending, audio mixing).
//
// # Shape
//
// Kernels take slices in and write slices out, in place, with no return
// value beyond a count. Inputs are structure-of-arrays where the data is
// per-axis ([AABBs], [Transforms]): one []float32 per component, so a vector
// tier can load straight from memory. No kernel allocates.
//
// Length preconditions are documented on each kernel and checked once, up
// front. A violation is a programmer error and panics before anything is
// written.
//
// # Tiers
//
// Each kernel exists under two names:
//
//   - XScalar is the scalar reference in plain Go. It is always built,
//     defines the kernel's result, and is deterministic (see below). It is
//     the only tier simulation code (FixedUpdate) may call.
//   - X is the same kernel on the fastest tier built into the binary. Today
//     that is the scalar reference, so X and XScalar agree bit for bit. A
//     later vector tier may differ from the reference in the last bits, so X
//     is for presentation work only: culling, render transforms, joint
//     palettes, particles, audio mixing.
//
// The tier is chosen at build time, by build tags, in dispatch.go; kernels
// are never reached through function variables. A vector tier is added as
// files tagged goexperiment.simd that define the X functions, dispatch.go
// then takes the tag !goexperiment.simd, and every such kernel is tested
// against its XScalar reference within a tolerance. Callers do not change.
//
// # Determinism
//
// The scalar tier gives bit-identical results in every binary of the engine
// on one GOARCH and GOAMD64 level, whatever profile or flags built it. The
// obstacle is fused multiply-add. The Go specification (Arithmetic
// operators, Floating-point operators) says:
//
//	An implementation may combine multiple floating-point operations into
//	a single fused operation, possibly across statements, and produce a
//	result that differs from the value obtained by executing and rounding
//	the instructions individually. An explicit floating-point type
//	conversion rounds to the precision of the target type, preventing
//	fusion that would discard that rounding.
//
// So x*y + z may or may not be fused depending on the target and on what
// the optimizer decides, and splitting it over two statements does not
// help. The scalar tier therefore writes every product that feeds an
// addition or subtraction as float32(x*y), which the specification
// guarantees is rounded on its own. Sums are evaluated left to right as
// written; Go does not reassociate floating-point operations. Square roots
// use math.Sqrt, which is correctly rounded on every target. The package's
// tests compare each kernel bit for bit with a reference that multiplies in
// float64 and rounds explicitly, and check that the arm64 build of this
// package, where the compiler fuses whenever the specification allows it,
// contains no fused instruction.
//
// This package is a leaf: it imports the standard library only and nothing
// from the rest of the engine. The design is described in
// docs/blueprint/04-go-native-strategy.md, section 4.2.
//
// The package is on the frame's hot path: the directive below makes hotlint
// (tools/lint) reject fmt, reflect, defer in loops, map access and
// interface conversions here.
//
//god3:hot
package vec
