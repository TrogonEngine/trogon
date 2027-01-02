package ibl

import (
	"math"
	"sync"

	env "github.com/trogonengine/trogon/foundation/core/contracts/gfx/ibl"
)

// cube is a cube map of linear radiance. Dirs and areas are the direction
// and the solid angle of each texel, width the angle across the widest one.
type cube struct {
	size        int
	width       float64
	faces, dirs [6][]vec
	areas       []float64
}

// render computes the texels of a cube from their directions.
func render(size int, light func(n vec) vec) *cube {
	return fill(size, func(face int, s, t float64) vec { return light(direction(face, s, t)) })
}

// fill computes the texels of a cube from their faces and the coordinates
// of their centres.
func fill(size int, light func(face int, s, t float64) vec) *cube {
	step := 2 / float64(size)
	c := &cube{size: size, width: step, areas: make([]float64, size*size)}
	at := func(i int) (s, t float64) { return (float64(i%size)+.5)*step - 1, (float64(i/size)+.5)*step - 1 }
	for i := range c.areas {
		s, t := at(i)
		l := 1 + s*s + t*t
		c.areas[i] = step * step / (l * math.Sqrt(l))
	}
	var wg sync.WaitGroup
	for face := range c.faces {
		c.faces[face], c.dirs[face] = make([]vec, size*size), make([]vec, size*size)
		wg.Go(func() {
			for i := range c.areas {
				s, t := at(i)
				c.dirs[face][i] = direction(face, s, t)
				c.faces[face][i] = light(face, s, t)
			}
		})
	}
	wg.Wait()
	return c
}

// cube averages the panorama over each texel of a cube. Samples lie no
// farther apart than the rows of the panorama, so none of it is skipped.
func (p *panorama) cube(size int) *cube {
	n := int(math.Ceil(2 / math.Pi * float64(len(p.rows)) / float64(size)))
	step := 2 / float64(size*n)
	return fill(size, func(face int, s, t float64) vec {
		var sum vec
		for y := range n {
			for x := range n {
				sum = sum.Add(p.sample(direction(face, s+(float64(x)-float64(n-1)/2)*step, t+(float64(y)-float64(n-1)/2)*step)))
			}
		}
		return sum.Mul(1 / float64(n*n))
	})
}

// half returns the next smaller cube: averages of 2x2 texels by solid angle.
func (c *cube) half() *cube {
	n := c.size
	return fill(n/2, func(face int, s, t float64) vec {
		// The four texels meet at (s, t).
		x, y := int((s+1)/2*float64(n)), int((t+1)/2*float64(n))
		var sum vec
		var total float64
		for _, i := range [4]int{(y-1)*n + x - 1, (y-1)*n + x, y*n + x - 1, y*n + x} {
			sum = sum.Add(c.faces[face][i].Mul(c.areas[i]))
			total += c.areas[i]
		}
		return sum.Mul(1 / total)
	})
}

// encode writes the faces as RGBA16Float with an alpha of one.
func (c *cube) encode() [6][]byte {
	var faces [6][]byte
	for face, texels := range c.faces {
		dst := make([]byte, 8*len(texels))
		for i, l := range texels {
			for k, v := range l {
				// Keep the full RGBE dynamic range through convolution,
				// saturating only at the largest finite half float.
				env.PutF16(dst[8*i+2*k:], float32(min(v, 65504)))
			}
			env.PutF16(dst[8*i+6:], 1)
		}
		faces[face] = dst
	}
	return faces
}
