package weather

import (
	"errors"
	"image"
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// Kinds of cloud for [CloudTexel].Type. Values between them blend.
const (
	CloudStratus      = 0      // a low, flat sheet
	CloudCumulus      = 1. / 3 // heaps with flat bottoms
	CloudCumulonimbus = 2. / 3 // towers as high as the layer, with an anvil
	CloudCirrus       = 1      // thin streaks of ice high above the others
)

// CloudTexel is the weather over one place. All values are 0 to 1.
type CloudTexel struct {
	Coverage float32 // the share of the sky that clouds hide
	Type     float32 // CloudStratus to CloudCirrus
	Height   float32 // how tall they grow, for their type
	Rain     float32 // falls from their bottoms and darkens them
}

// CloudMap paints clouds over the world. X goes with the world's X and Y
// with its Z. Fill Texels or use Paint, and raise Version after each change.
// Do not change a map while a packet that uses it is being rendered. A game
// that renders on another thread paints a second map and swaps the two.
type CloudMap struct {
	Width, Height int
	// Texels are four bytes each: coverage, type, height and rain.
	Texels  []byte
	Version uint64
}

// NewCloudMap returns a map of a clear sky.
func NewCloudMap(width, height int) *CloudMap {
	return &CloudMap{Width: width, Height: height, Texels: make([]byte, 4*width*height), Version: 1}
}

// CloudMapFromImage reads a painted picture: red is coverage, green type,
// blue height, and rain is one minus alpha, so that a picture without
// alpha is dry.
func CloudMapFromImage(img image.Image) (*CloudMap, error) {
	b := img.Bounds()
	m := NewCloudMap(b.Dx(), b.Dy())
	if err := m.Validate(); err != nil {
		return nil, err
	}
	straight, _ := img.(*image.NRGBA)
	for y := range m.Height {
		for x := range m.Width {
			out := m.Texels[4*(y*m.Width+x):]
			if straight != nil {
				c := straight.NRGBAAt(b.Min.X+x, b.Min.Y+y)
				out[0], out[1], out[2], out[3] = c.R, c.G, c.B, 255-c.A
				continue
			}
			r, g, bl, a := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			if a > 0 {
				out[0], out[1], out[2] = uint8(r*255/a), uint8(g*255/a), uint8(bl*255/a)
			}
			out[3] = 255 - uint8(a>>8)
		}
	}
	return m, nil
}

// Validate reports a map that cannot be drawn.
func (m *CloudMap) Validate() error {
	if m.Width < 1 || m.Height < 1 || m.Width > 4096 || m.Height > 4096 {
		return errors.New("gfx: a cloud map has 1 to 4096 texels a side")
	}
	if len(m.Texels) != 4*m.Width*m.Height {
		return errors.New("gfx: a cloud map has four bytes a texel")
	}
	return nil
}

func (m *CloudMap) texel(x, y int) mgl32.Vec4 {
	t := m.Texels[4*(y*m.Width+x):]
	return mgl32.Vec4{float32(t[0]), float32(t[1]), float32(t[2]), float32(t[3])}.Mul(1. / 255)
}

// Paint blends brush into a disc, full in its middle and soft to its edge.
// The place and the radius are shares of the map's width and height, and
// strength is 0 to 1. A disc across an edge comes in on the other side.
func (m *CloudMap) Paint(u, v, radius float32, brush CloudTexel, strength float32) {
	if !(radius > 0) || !(strength > 0) || m.Validate() != nil {
		return
	}
	want := [4]float32{brush.Coverage, brush.Type, brush.Height, brush.Rain}
	w, h := float32(m.Width), float32(m.Height)
	left, columns := brushSpan(u*w, radius*w, m.Width)
	top, rows := brushSpan(v*h, radius*h, m.Height)
	for row := top; row < top+rows; row++ {
		for column := left; column < left+columns; column++ {
			x, y := (float32(column)+.5)/w-u, (float32(row)+.5)/h-v
			d := float32(math.Hypot(float64(x), float64(y))) / radius
			if d >= 1 {
				continue
			}
			s := min(strength, 1) * (1 - d*d) * (1 - d*d)
			out := m.Texels[4*(wrapInt(row, m.Height)*m.Width+wrapInt(column, m.Width)):]
			// What was clear has no type or height to mix in.
			was, is := float32(out[0])/255*(1-s), want[0]*s
			for i, x := range want {
				share := s
				if (i == 1 || i == 2) && was+is > 0 {
					share = is / (was + is)
				}
				old := float32(out[i])
				out[i] = uint8(min(max(old+(255*x-old)*share, 0), 255) + .5)
			}
		}
	}
	m.Version++
}

// brushSpan returns the texels that a brush can reach on an axis of n, before
// they wrap. A brush wider than the axis gets each once, where it is nearest.
func brushSpan(at, reach float32, n int) (from, count int) {
	if r := int(min(reach, float32(n))) + 1; 2*r < n {
		return int(math.Floor(float64(at))) - r, 2*r + 1
	}
	return int(math.Ceil(float64(at) - .5*float64(n) - .5)), n
}

func wrapInt(i, n int) int { return ((i % n) + n) % n }

// CloudResolution controls sampling of the painted sky.
type CloudResolution uint8

const (
	// CloudHalf marches one ray per 2x2 block, reprojecting prior frames.
	CloudHalf CloudResolution = iota
	// CloudAdaptive fills missing samples on cuts, fast flight and depth edges.
	CloudAdaptive
	// CloudFull marches all pixels without temporal reuse.
	CloudFull
)

// CloudCover puts a [CloudMap] into the sky. The sun, the moon and the sky
// light the clouds, and they shade the world below. With a map set the
// frame's CloudLayer is not drawn.
type CloudCover struct {
	Resolution CloudResolution
	// Map is nil for none. It must not change while a packet uses it.
	Map *CloudMap
	// Center is the world's X and Z in the middle of the map, and Size is
	// how many metres the map covers. 0 is 32000.
	Center, Size mgl32.Vec2
	Repeat       bool // tile the map. Otherwise the sky is clear outside it
	// Base is the world height of the clouds' flat bottoms, 0 is 1200
	// metres. Thickness is how high the tallest rise above it, 0 is 5000.
	Base, Thickness float32
	// Density is the extinction per metre in the thick of a cloud. 0 is
	// 0.04. Scale is the size of the heaps in metres. 0 is 1400.
	Density, Scale float32
	// Offset carries the map and the clouds along: the wind's velocity
	// times the time. Churn moves their billows, in metres.
	Offset mgl32.Vec2
	Churn  float32
	// Shadow is how much of the light they hold back reaches the ground as
	// shadow. 0 is all of it, and a negative number is none.
	Shadow float32
	// Distance is how far away clouds are drawn. 0 is 60000 metres.
	Distance float32
}

// Resolved returns c with its defaults.
func (c CloudCover) Resolved() CloudCover {
	set := func(v *float32, d float32) {
		if *v == 0 {
			*v = d
		}
	}
	set(&c.Size[0], 32000)
	set(&c.Size[1], c.Size[0])
	set(&c.Base, 1200)
	set(&c.Thickness, 5000)
	set(&c.Density, .04)
	set(&c.Scale, 1400)
	set(&c.Shadow, 1)
	set(&c.Distance, 60000)
	c.Shadow = min(max(c.Shadow, 0), 1)
	return c
}

// Validate reports settings that cannot be drawn.
func (c *CloudCover) Validate() error {
	if c.Resolution > CloudFull {
		return errors.New("gfx: invalid cloud resolution")
	}
	if c.Map == nil {
		return nil
	}
	if err := c.Map.Validate(); err != nil {
		return err
	}
	r := c.Resolved()
	sum := r.Center[0] + r.Center[1] + r.Size[0] + r.Size[1] + r.Base + r.Thickness + r.Density + r.Scale + r.Offset[0] + r.Offset[1] + r.Churn + r.Shadow + r.Distance
	if sum-sum != 0 || r.Size[0] <= 0 || r.Size[1] <= 0 || r.Thickness <= 0 || r.Density < 0 || r.Scale <= 0 || r.Distance <= 0 {
		return errors.New("gfx: a cloud cover needs finite, positive sizes")
	}
	return nil
}

// At returns the weather over a place, as the clouds are drawn there: Rain is
// how hard it rains, which it does only where there is Coverage. A game asks
// it for wet ground, sounds and particles.
func (c *CloudCover) At(x, z float32) CloudTexel {
	if c.Map == nil || c.Validate() != nil {
		return CloudTexel{}
	}
	r, m := c.Resolved(), c.Map
	u, v := (x-r.Center[0]-r.Offset[0])/r.Size[0]+.5, (z-r.Center[1]-r.Offset[1])/r.Size[1]+.5
	if !c.Repeat && (u < 0 || u > 1 || v < 0 || v > 1) {
		return CloudTexel{}
	}
	fx, fy := u*float32(m.Width)-.5, v*float32(m.Height)-.5
	x0, y0 := float32(math.Floor(float64(fx))), float32(math.Floor(float64(fy)))
	at := func(x, y int) mgl32.Vec4 {
		if c.Repeat {
			return m.texel(wrapInt(x, m.Width), wrapInt(y, m.Height))
		}
		return m.texel(min(max(x, 0), m.Width-1), min(max(y, 0), m.Height-1))
	}
	fx, fy = fx-x0, fy-y0
	i, j := int(x0), int(y0)
	t := at(i, j).Mul((1 - fx) * (1 - fy)).Add(at(i+1, j).Mul(fx * (1 - fy))).Add(at(i, j+1).Mul((1 - fx) * fy)).Add(at(i+1, j+1).Mul(fx * fy))
	if t[0] < .004 {
		t[3] = 0 // as cloud_weather in cloud_cover.wgsl
	}
	return CloudTexel{t[0], t[1], t[2], t[3]}
}

// CloudLayer is a horizontal bank of drifting volumetric clouds. Density
// zero disables it. Offset includes wind travel and origin compensation.
type CloudLayer struct {
	BaseHeight, Thickness, Density float32
	Coverage, Scale, Distance      float32
	ShadowStrength                 float32 // direct sunlight attenuation, 0 disables, 1 uses full extinction
	Offset                         mgl32.Vec2
	Steps                          int
}
