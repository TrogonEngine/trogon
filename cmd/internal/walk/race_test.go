//go:build race

package walk_test

// raceDetector is true under -race, which slows the software rasterizer
// about tenfold.
const raceDetector = true
