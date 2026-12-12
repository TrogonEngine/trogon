// Package simdpkg is a simulation package that imports simd. It only builds
// with GOEXPERIMENT=simd.
//
//god3:sim
package simdpkg

import _ "simd/archsimd" // want `simlint: simulation code may not import simd/archsimd`
