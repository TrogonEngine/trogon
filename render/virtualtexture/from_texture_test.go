package virtualtexture

import (
	"bytes"
	"image"
	"testing"

	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/render/bc"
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
	}
	read, err := textureSource(&tex, 4, true, true)
	if err != nil {
		t.Fatal(err)
	}
	dst := image.NewNRGBA(image.Rect(-1, -1, 5, 5))
	if err = read(Page{X: 1, Y: 1}, dst); err != nil {
		t.Fatal(err)
	}
	// Virtual centres (7.5,7.5) and (8.5,8.5) in the 8x8 addressing grid.
	if dst.NRGBAAt(3, 3).R != 18 || dst.NRGBAAt(4, 4).R != 1 {
		t.Fatal("wrapped edge", dst.NRGBAAt(3, 3), dst.NRGBAAt(4, 4))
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
