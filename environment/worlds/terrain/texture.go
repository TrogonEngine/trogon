package terrain

import (
	"math"
	"slices"
	"sync"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// The ground texture of a patch covers the patch and border texels on each
// side of it. What a texel shows follows from its place in the world only,
// and both the patch and the border are whole multiples of the texels of
// every level but the last, whose edge texel is centred on the patch's
// edge. So two neighbours filter the same colours along the edge they
// share, at every level, and no line shows there. Colours come from the
// vertices' texture coordinates alone, so they do not depend on the mesh's
// detail level.
const (
	texelsPerMetre = 4
	border         = 4 // texels: the metre of samples a patch has around it
	mipLevels      = 4 // at the last, the border is half a texel
)

func textureSize(patch int32) int32 { return patch*texelsPerMetre + 2*border }

// texcoord is the texture coordinate of a place in a patch, metres from its
// lowest corner.
func texcoord(metres float32, patch int32) float32 {
	return (metres*texelsPerMetre + border) / float32(textureSize(patch))
}

// groundTexture paints a patch: the colours of the four samples around
// each texel, blended, and darker or lighter in spots of a texel and of
// some two metres.
func (c *Config) groundTexture(p *worlds.Patch, cell procedural.Cell, size int32, seed uint64) *gfx.TextureData {
	n := textureSize(size)
	x0, z0 := cell.X*size*texelsPerMetre-border, cell.Z*size*texelsPerMetre-border
	buf, _ := linear.Get().(*[]mgl32.Vec3)
	if buf == nil {
		buf = new([]mgl32.Vec3)
	}
	defer linear.Put(buf)
	*buf = slices.Grow((*buf)[:0], int(n*n))[:n*n]
	lin := *buf
	// The coarse spots along X, on the lattice rows before and after the
	// texel row. They change every eight rows only.
	low, high := make([]float32, n), make([]float32, n)
	// Texel centres lie between samples, at the same four places of every
	// metre: x0 and z0 are whole metres.
	for j := range n {
		if j == 0 || (z0+j)&7 == 0 {
			if j == 0 {
				coarseSpots(low, seed, x0, (z0+j)>>3)
			} else {
				low, high = high, low
			}
			coarseSpots(high, seed, x0, (z0+j)>>3+1)
		}
		sv := smooth(z0 + j)
		z, v := (z0+j)>>2, (float32((z0+j)&3)+0.5)/texelsPerMetre
		for m := int32(0); m < n; m += texelsPerMetre {
			x := (x0 + m) >> 2
			_, b00 := p.At(x, z)
			_, b10 := p.At(x+1, z)
			_, b01 := p.At(x, z+1)
			_, b11 := p.At(x+1, z+1)
			mixed := b00 != b10 || b00 != b01 || b00 != b11
			for i := m; i < m+texelsPerMetre; i++ {
				col := c.Colors[b00]
				if mixed {
					u := (float32((x0+i)&3) + 0.5) / texelsPerMetre
					col = col.Mul((1 - u) * (1 - v)).Add(c.Colors[b10].Mul(u * (1 - v))).
						Add(c.Colors[b01].Mul((1 - u) * v)).Add(c.Colors[b11].Mul(u * v))
				}
				spot := 0.4*speck(seed, 2, x0+i, z0+j) + 0.6*(low[i]*(1-sv)+high[i]*sv)
				lin[j*n+i] = col.Mul(1 + c.Variation*spot)
			}
		}
	}
	t := &gfx.TextureData{Label: "terrain", Width: uint32(n), Height: uint32(n), Format: gfx.FormatRGBA8UnormSRGB}
	for w := n; ; w /= 2 {
		t.Mips = append(t.Mips, encode(lin[:w*w]))
		if len(t.Mips) == mipLevels {
			return t
		}
		h := w / 2
		for j := range h {
			for i := range h {
				a, b := lin[2*j*w+2*i:][:2], lin[(2*j+1)*w+2*i:][:2]
				lin[j*h+i] = mgl32.Vec3{(a[0][0] + a[1][0] + b[0][0] + b[1][0]) * 0.25,
					(a[0][1] + a[1][1] + b[0][1] + b[1][1]) * 0.25, (a[0][2] + a[1][2] + b[0][2] + b[1][2]) * 0.25}
			}
		}
	}
}

// linear keeps the *[]mgl32.Vec3 that groundTexture works in, over twice
// the size of what it returns.
var linear sync.Pool

// spots is the ground's variation at a texel of the world, from -1 to 1.
// groundTexture works out the same a row at a time.
func spots(seed uint64, x, z int32) float32 {
	i, j, u, v := x>>3, z>>3, smooth(x), smooth(z)
	low := speck(seed, 1, i, j)*(1-u) + speck(seed, 1, i+1, j)*u
	high := speck(seed, 1, i, j+1)*(1-u) + speck(seed, 1, i+1, j+1)*u
	return 0.4*speck(seed, 2, x, z) + 0.6*(low*(1-v)+high*v)
}

// coarseSpots fills row with the coarse spots on row j of their lattice, at
// the texels from x0. Like smooth and speck it rounds each product, so that
// no processor fuses it into the sum around it.
func coarseSpots(row []float32, seed uint64, x0, j int32) {
	var a, b float32
	for k := range row {
		x := x0 + int32(k)
		if k == 0 || x&7 == 0 {
			a, b = speck(seed, 1, x>>3, j), speck(seed, 1, x>>3+1, j)
		}
		u := smooth(x)
		row[k] = float32(a*(1-u)) + float32(b*u)
	}
}

// smooth eases from 0 to 1 over the eight texels between two coarse spots.
func smooth(x int32) float32 {
	const coarse = 8 // texels
	u := float32((float32(x&7) + 0.5) / coarse)
	return float32(u * u * (3 - float32(2*u)))
}

// speck is a random number from -1 to 1.
func speck(seed, salt uint64, x, z int32) float32 {
	h := (seed+salt)*0x9E3779B97F4A7C15 ^ (uint64(uint32(x))|uint64(uint32(z))<<32)*0xD6E8FEB86659FD93
	h = (h ^ h>>30) * 0xBF58476D1CE4E5B9
	h = (h ^ h>>27) * 0x94D049BB133111EB
	return float32(float32((h^h>>31)>>40)/(1<<23)) - 1
}

// srgb encodes linear values in steps of 1/4095.
var srgb = func() (t [4096]byte) {
	for i := range t {
		x := float64(i) / 4095
		if x <= 0.0031308 {
			x *= 12.92
		} else {
			x = 1.055*math.Pow(x, 1/2.4) - 0.055
		}
		t[i] = byte(x*255 + 0.5)
	}
	return t
}()

func encode(lin []mgl32.Vec3) []byte {
	out := make([]byte, 4*len(lin))
	for i, c := range lin {
		px := out[4*i:][:4]
		px[0], px[1], px[2], px[3] = encoded(c[0]), encoded(c[1]), encoded(c[2]), 255
	}
	return out
}

// encoded is on the path of every texel, where min and max cost more than
// these branches: they also order NaNs and signed zeros.
func encoded(x float32) byte {
	if x >= 1 {
		return srgb[4095]
	}
	if x <= 0 {
		return srgb[0]
	}
	return srgb[int(float32(x*4095)+0.5)]
}
