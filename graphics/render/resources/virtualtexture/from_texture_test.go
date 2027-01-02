package virtualtexture

import (
	"bytes"
	"image"
	"math"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/media/bc"
)

func TestFromTextureBorders(t *testing.T) {
	for _, f := range []gfx.TextureFormat{gfx.FormatRGBA8UnormSRGB, gfx.FormatBC1RGBAUnormSRGB, gfx.FormatBC3RGBAUnormSRGB, gfx.FormatBC7RGBAUnormSRGB} {
		rgba := make([]byte, 16*16*4)
		for i := range 256 {
			copy(rgba[4*i:], []byte{byte(i), byte(i * 3), byte(i * 7), 255})
		}
		src := rgba
		if f.IsCompressed() {
			var err error
			src, err = bc.Encode(f, 16, 16, rgba)
			if err != nil {
				t.Fatal(err)
			}
			rgba, err = bc.Decode(f, 16, 16, src)
			if err != nil {
				t.Fatal(err)
			}
		}
		data := gfx.TextureData{Width: 16, Height: 16, Format: f, Mips: [][]byte{src}}
		c, err := FromTexture(&data, 4, 3)
		if err != nil {
			t.Fatal(err)
		}
		dst := image.NewNRGBA(image.Rect(-1, -1, 5, 5))
		for _, page := range []Page{{0, 3, 0}, {1, 2, 0}, {1, 0, 1}, {0, 0, 2}} {
			if err := c.cfg.Read(page, dst); err != nil {
				t.Fatal(err)
			}
			for y := -1; y <= 4; y++ {
				for x := -1; x <= 4; x++ {
					scale := 1 << page.Mip
					pixel := func(offset int) int { return max(0, min(15, offset*scale+scale/2)) }
					i := 4 * (16*pixel(4*page.Y+y) + pixel(4*page.X+x))
					j := dst.PixOffset(x, y)
					if !bytes.Equal(dst.Pix[j:j+4], rgba[i:i+4]) {
						t.Fatalf("%v page %+v pixel %d,%d", f, page, x, y)
					}
				}
			}
		}
	}
}

func TestFromTextureBakedMip(t *testing.T) {
	d := gfx.TextureData{Width: 8, Height: 8, Format: gfx.FormatRGBA8UnormSRGB, Mips: [][]byte{make([]byte, 256), bytes.Repeat([]byte{77}, 64)}}
	c, err := FromTexture(&d, 4, 2)
	if err != nil || c.atlas.Mips[0][0] != 77 {
		t.Fatalf("baked root not used: %v", err)
	}
	d.Mips[1] = d.Mips[1][:63]
	if _, err := FromTexture(&d, 4, 2); err == nil {
		t.Fatal("accepted truncated mip")
	}
}

func TestRepeatingBorder(t *testing.T) {
	pixels := make([]byte, 8*8*4)
	for i := range 64 {
		pixels[i*4] = byte(i)
	}
	c, err := FromRepeatingTexture(&gfx.TextureData{Width: 8, Height: 8, Format: gfx.FormatRGBA8UnormSRGB, Mips: [][]byte{pixels}}, 4, 2)
	if err != nil {
		t.Fatal(err)
	}
	dst := image.NewNRGBA(image.Rect(-1, -1, 5, 5))
	if err := c.cfg.Read(Page{}, dst); err != nil {
		t.Fatal(err)
	}
	if dst.NRGBAAt(-1, -1).R != 63 || dst.NRGBAAt(4, 0).R != 4 {
		t.Fatal("texture seams do not wrap")
	}
}

func TestFilteredLinearMip(t *testing.T) {
	for _, format := range []gfx.TextureFormat{gfx.FormatRGBA8Unorm, gfx.FormatBC3RGBAUnorm} {
		for invert := range 2 {
			data := make([]byte, 8*8*4)
			for y := range 8 {
				for x := range 8 {
					data[(y*8+x)*4+1] = byte(((x + y + invert) % 2) * 255)
					data[(y*8+x)*4+3] = 255
				}
			}
			if format.IsCompressed() {
				var err error
				data, err = bc.Encode(format, 8, 8, data)
				if err != nil {
					t.Fatal(err)
				}
			}
			tex := &gfx.TextureData{Width: 8, Height: 8, Format: format, Mips: [][]byte{data}}
			for _, repeat := range []bool{true, false} {
				read, err := textureSource(tex, 4, repeat, false)
				if err != nil {
					t.Fatal(err)
				}
				dst := image.NewNRGBA(image.Rect(-1, -1, 5, 5))
				if err = read(Page{Mip: 1}, dst); err != nil {
					t.Fatal(err)
				}
				for i := 1; i < len(dst.Pix); i += 4 {
					if g := dst.Pix[i]; g < 127 || g > 128 {
						t.Fatalf("format %v, inverted %d, repeat %t: roughness %d at %d", format, invert, repeat, g, i/4)
					}
				}
			}
		}
	}
}

func TestRectangleAndDetailResampling(t *testing.T) {
	tex := gfx.TextureData{Width: 6, Height: 3, Format: gfx.FormatRGBA8UnormSRGB, Mips: [][]byte{make([]byte, 6*3*4)}}
	for i := range 18 {
		tex.Mips[0][4*i] = byte(i + 1)
		tex.Mips[0][4*i+3] = byte(i * 12)
	}
	// A bilinear sample of the source at a texel centre of the 8x8 grid.
	alpha := func(x, y float64) float64 {
		x, y = x/8*6-.5, y/8*3-.5
		sum := 0.0
		for k := range 4 {
			u, v := math.Floor(x)+float64(k%2), math.Floor(y)+float64(k/2)
			w := (1 - math.Abs(x-u)) * (1 - math.Abs(y-v))
			sum += w * float64(tex.Mips[0][4*((int(v)+3)%3*6+(int(u)+6)%6)+3])
		}
		return sum
	}
	read, err := textureSource(&tex, 4, true, true)
	if err != nil {
		t.Fatal(err)
	}
	dst := image.NewNRGBA(image.Rect(-1, -1, 5, 5))
	for _, page := range []Page{{X: 0, Y: 0}, {X: 1, Y: 1}} {
		if err = read(page, dst); err != nil {
			t.Fatal(err)
		}
		for y := -1; y <= 4; y++ {
			for x := -1; x <= 4; x++ {
				got, want := float64(dst.NRGBAAt(x, y).A), alpha(float64(page.X*4+x)+.5, float64(page.Y*4+y)+.5)
				if math.Abs(got-want) > .51 {
					t.Fatalf("page %+v texel %d,%d: %v, want %v", page, x, y, got, want)
				}
			}
		}
	}
	// The gutter past the last texel is the first texel of the image.
	edge := dst.NRGBAAt(4, 4)
	if err = read(Page{}, dst); err != nil {
		t.Fatal(err)
	}
	if edge != dst.NRGBAAt(0, 0) {
		t.Fatal("wrapped edge", edge, dst.NRGBAAt(0, 0))
	}
	normal := gfx.TextureData{Width: 2, Height: 2, Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{bytes.Repeat([]byte{77, 88, 0, 255}, 4)}}
	c, err := FromMaterial(&tex, &normal, nil, 4, 2, true)
	if err != nil {
		t.Fatal(err)
	}
	if c.detail.Mips[0][0] != 77 || c.detail.Mips[0][1] != 88 {
		t.Fatal("normal missing from root")
	}
}

// A single level finer than the pages is averaged, not decimated, and a
// compressed source gives the same texels as its decoded pixels.
func TestStretchedMinification(t *testing.T) {
	pixels := make([]byte, 24*12*4)
	for i := range 24 * 12 {
		pixels[4*i+1] = byte((i%24 + i/24) % 2 * 255)
		pixels[4*i+3] = 255
	}
	tex := &gfx.TextureData{Width: 24, Height: 12, Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{pixels}}
	read, err := sourceAt(tex, 4, 32, true, false)
	if err != nil {
		t.Fatal(err)
	}
	dst := image.NewNRGBA(image.Rect(-1, -1, 5, 5))
	if err := read(Page{Mip: 3}, dst); err != nil {
		t.Fatal(err)
	}
	for i := 1; i < len(dst.Pix); i += 4 {
		if g := dst.Pix[i]; g < 60 || g > 195 {
			t.Fatalf("roughness %d at %d", g, i/4)
		}
	}
	blocks, err := bc.Encode(gfx.FormatBC3RGBAUnorm, 24, 12, pixels)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := bc.Decode(gfx.FormatBC3RGBAUnorm, 24, 12, blocks)
	if err != nil {
		t.Fatal(err)
	}
	want := image.NewNRGBA(dst.Rect)
	for _, page := range []Page{{X: 7, Y: 2}, {X: 1, Y: 1, Mip: 2}} {
		for k, src := range []*gfx.TextureData{
			{Width: 24, Height: 12, Format: gfx.FormatBC3RGBAUnorm, Mips: [][]byte{blocks}},
			{Width: 24, Height: 12, Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{decoded}},
		} {
			read, err := sourceAt(src, 4, 32, true, false)
			if err != nil {
				t.Fatal(err)
			}
			if err := read(page, []*image.NRGBA{dst, want}[k]); err != nil {
				t.Fatal(err)
			}
		}
		if !bytes.Equal(dst.Pix, want.Pix) {
			t.Fatalf("page %+v differs when compressed", page)
		}
	}
}

func TestExtent(t *testing.T) {
	for _, tc := range []struct {
		w, h uint32
		want int
	}{{1024, 1024, 1024}, {1024, 256, 1024}, {300, 1500, 2048}, {1, 1, 128}, {0, 8, 0}, {1 << 20, 4, 0}, {512 << 10, 1, 512 << 10}} {
		if got := Extent(tc.w, tc.h, 128); got != tc.want {
			t.Errorf("%dx%d: %d, want %d", tc.w, tc.h, got, tc.want)
		}
	}
}
