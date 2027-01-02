package render

import (
	"math"
	"math/bits"
	"math/cmplx"

	"github.com/go-gl/mathgl/mgl64"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

const diffractionSide = 256

// Radix-2, negative exponential, no normalization. Each row is zero
// padded to four pupil diameters for a quarter-cycle frequency step.
func irisFFT(row []complex128) {
	for i := range row {
		j := int(bits.Reverse8(uint8(i)))
		if i < j {
			row[i], row[j] = row[j], row[i]
		}
	}
	for step := 1; step < len(row); step *= 2 {
		base := cmplx.Rect(1, -math.Pi/float64(step))
		for i := 0; i < len(row); i += step * 2 {
			phase := complex(1, 0)
			for j := i; j < i+step; j++ {
				a, b := row[j], phase*row[j+step]
				row[j], row[j+step] = a+b, a-b
				phase *= base
			}
		}
	}
}

// Squared Fourier magnitude of the transmitting pupil. The shader
// scales its coordinates for squeeze, wavelength and effective f-number.
func irisPSF(iris gfx.Iris) []float64 {
	const n = diffractionSide
	const diameter = n / 4
	grid := make([]complex128, n*n)
	iris.Squeeze = 1
	a := lensStop{iris: iris, radius: diameter / 2}
	for y := range diameter {
		for x := range diameter {
			var inside int
			for sub := range 16 {
				px := float64(x-diameter/2) + (float64(sub%4)+.5)/4
				py := float64(y-diameter/2) + (float64(sub/4)+.5)/4
				if a.admits(mgl64.Vec3{px, py, 0}, mgl64.Vec3{0, 0, 1}) {
					inside++
				}
			}
			grid[y*n+x] = complex(float64(inside)/16, 0)
		}
		irisFFT(grid[y*n : (y+1)*n])
	}
	var col [n]complex128
	power := make([]float64, n*n)
	sum := 0.
	for x := range n {
		for y := range n {
			col[y] = grid[y*n+x]
		}
		irisFFT(col[:])
		for y, q := range col {
			value := real(q)*real(q) + imag(q)*imag(q)
			power[((y+n/2)%n)*n+(x+n/2)%n] = value
			sum += value
		}
	}
	for i := range power {
		power[i] /= sum
	}
	return power
}

func irisDistribution(iris gfx.Iris) []byte {
	power := irisPSF(iris)
	data := make([]byte, 8*len(power))
	var scratch aliasScratch
	scratch.buildAlias(power, func(i int, keep float64, other int) {
		putF32(data[i*8:], float32(keep))
		putU32(data[i*8+4:], uint32(other))
	})
	return data
}
