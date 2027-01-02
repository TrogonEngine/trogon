package neuraltexture

import (
	"bytes"
	"io"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestPages(t *testing.T) {
	const w, h = 128, 64
	tex := gfx.TextureData{Width: w, Height: h, Format: gfx.FormatRGBA8UnormSRGB}
	for l := range gfx.MipCount(w, h) {
		x, y := gfx.MipSize(w, h, l)
		b := make([]byte, x*y*4)
		for i := range b {
			b[i] = byte(i*17 + i/23 + int(l))
		}
		tex.Mips = append(tex.Mips, b)
	}
	data, err := Compress(&tex)
	if err != nil {
		t.Fatal(err)
	}
	d, err := Open(data)
	if err != nil {
		t.Fatal(err)
	}
	p, err := OpenPages(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, PageBytes)
	for level, mip := range d.info.Mips {
		x, y := gfx.MipSize(w, h, uint32(level))
		cols, rows := (int(x)+3)/4, (int(y)+3)/4
		for j := range (rows + 7) / 8 {
			for i := range (cols + 7) / 8 {
				if err = p.ReadPage(level, i, j, buf); err != nil {
					t.Fatal(err)
				}
				for b := range 64 {
					vx, vy := i*8+b%8, j*8+b/8
					got := buf[b*16 : b*16+16]
					if vx >= cols || vy >= rows {
						if !bytes.Equal(got, make([]byte, 16)) {
							t.Fatal("stale edge")
						}
					} else if !bytes.Equal(got, mip[(vy*cols+vx)*16:(vy*cols+vx+1)*16]) {
						t.Fatal(level, i, j, b)
					}
				}
			}
		}
	}
	for _, src := range []io.ReaderAt{nil, bytes.NewReader(data[:531]), bytes.NewReader(make([]byte, len(data)))} {
		if _, e := OpenPages(src); e == nil {
			t.Fatal("invalid header")
		}
	}
	if p.ReadPage(0, 4, 0, buf) == nil || p.ReadPage(1, -1, 0, buf) == nil || p.ReadPage(31, 0, 0, buf) == nil || p.ReadPage(0, 0, 0, buf[:40]) == nil {
		t.Fatal("invalid request")
	}
	short, err := OpenPages(bytes.NewReader(data[:len(data)-1]))
	if err != nil || short.ReadPage(len(tex.Mips)-1, 0, 0, buf) != io.EOF {
		t.Fatal("truncated tail", err)
	}
}
