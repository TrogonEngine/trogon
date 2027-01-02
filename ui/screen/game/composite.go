package game

import (
	"encoding/binary"
	"image"
	"image/draw"
)

// composite draws src over dst with one opacity for all of it. The pixels are
// those of [draw.DrawMask] with a uniform mask, or of [draw.Draw] if alpha is
// 255. Those take a slow path for the mask, and look at each pixel where src
// is empty, as most of a screen over a game is. dst and src must not share
// memory.
func composite(dst *image.RGBA, r image.Rectangle, src *image.RGBA, sp image.Point, alpha uint8, op draw.Op) {
	by := sp.Sub(r.Min)
	r = r.Intersect(dst.Rect).Intersect(src.Rect.Sub(by))
	if r.Empty() || alpha == 0 && op == draw.Over {
		return
	}
	wide := 4 * r.Dx()
	for y := r.Min.Y; y < r.Max.Y; y++ {
		i, j := dst.PixOffset(r.Min.X, y), src.PixOffset(r.Min.X+by.X, y+by.Y)
		d, s := dst.Pix[i:i+wide], src.Pix[j:j+wide]
		switch {
		case op == draw.Over:
			blendRow(d, s, alpha)
		case alpha == 255:
			copy(d, s)
		default:
			fadeRow(d, s, alpha)
		}
	}
}

const (
	most  = 1<<16 - 1           // the largest 16-bit color
	lanes = 0x000000ff_000000ff // two channels, with room to multiply them
	ones  = 0x00000001_00000001 // 1 in both
	low16 = 0x0000ffff_0000ffff // the lower half of both
)

// narrow divides both halves of x by most*256, which makes 8-bit colors of
// products of 16-bit ones. It is exact for halves below most<<16.
func narrow(x uint64) uint64 {
	return (x + x>>16&low16 + ones) >> 24 & lanes
}

// split returns the red and blue, and the green and alpha of a pixel, each in
// half of a number.
func split(v uint32) (rb, ga uint64) {
	x := uint64(v) | uint64(v)<<16
	return x & lanes, x >> 8 & lanes
}

// join is the opposite of split.
func join(rb, ga uint64) uint32 {
	x := rb | ga<<8
	return uint32(x | x>>16) //nolint:gosec // the low half is the pixel
}

// blendRow draws a row of pixels over another of the same length.
func blendRow(d, s []byte, alpha uint8) {
	le := binary.LittleEndian
	d = d[:len(s)]
	for i := 0; i+4 <= len(s); {
		from, v := i, le.Uint32(s[i:i+4])
		i += 4
		if v>>24 == 255 && alpha == 255 {
			for i+4 <= len(s) && s[i+3] == 255 {
				i += 4
			}
			copy(d[from:i], s[from:i])
			continue
		}
		// Most of a screen is empty or of few colors: take equal pixels at once.
		for two := uint64(v)<<32 | uint64(v); i+8 <= len(s) && le.Uint64(s[i:i+8]) == two; {
			i += 8
		}
		switch {
		case v == 0:
		case i-from > 4:
			blendRun(d[from:i], v, alpha)
		default:
			for i+8 <= len(s) && le.Uint32(s[i:i+4]) != le.Uint32(s[i+4:i+8]) {
				i += 4
			}
			blendEach(d[from:i], s[from:i], alpha)
		}
	}
}

// blendEach draws pixels over others in the way of image/draw, which also keeps
// only the low byte when a color is brighter than its alpha allows.
//
//nolint:gosec // see above
func blendEach(d, s []byte, alpha uint8) {
	d = d[:len(s)]
	if alpha == 255 {
		for i := 0; i+4 <= len(s); i += 4 {
			d, s := d[i:i+4:i+4], s[i:i+4:i+4]
			k := (most - uint32(s[3])*257) * 257
			d[0] = uint8((uint32(d[0])*k/most + uint32(s[0])*257) >> 8)
			d[1] = uint8((uint32(d[1])*k/most + uint32(s[1])*257) >> 8)
			d[2] = uint8((uint32(d[2])*k/most + uint32(s[2])*257) >> 8)
			d[3] = uint8((uint32(d[3])*k/most + uint32(s[3])*257) >> 8)
		}
		return
	}
	ma := uint32(alpha) * 257
	for i := 0; i+4 <= len(s); i += 4 {
		d, s := d[i:i+4:i+4], s[i:i+4:i+4]
		k := (most - uint32(s[3])*257*ma/most) * 257
		d[0] = uint8((uint32(d[0])*k + uint32(s[0])*257*ma) / most >> 8)
		d[1] = uint8((uint32(d[1])*k + uint32(s[1])*257*ma) / most >> 8)
		d[2] = uint8((uint32(d[2])*k + uint32(s[2])*257*ma) / most >> 8)
		d[3] = uint8((uint32(d[3])*k + uint32(s[3])*257*ma) / most >> 8)
	}
}

// blendRun draws one color over pixels.
func blendRun(d []byte, v uint32, alpha uint8) {
	a := v >> 24
	if max(v&0xff, v>>8&0xff, v>>16&0xff) > a {
		// Not a valid premultiplied color. It overflows, as in image/draw.
		var one [4]byte
		binary.LittleEndian.PutUint32(one[:], v)
		for ; len(d) >= 4; d = d[4:] {
			blendEach(d[:4], one[:], alpha)
		}
		return
	}
	le := binary.LittleEndian
	ma := uint32(alpha) * 257
	k := uint64((most - a*257*ma/most) * 257)
	rb, ga := split(v)
	rb, ga = rb*uint64(ma*257), ga*uint64(ma*257)
	for i := 0; i+4 <= len(d); i += 4 {
		x, y := split(le.Uint32(d[i : i+4]))
		le.PutUint32(d[i:i+4], join(narrow(x*k+rb), narrow(y*k+ga)))
	}
}

// fadeRow replaces a row of pixels with a paler one of the same length.
func fadeRow(d, s []byte, alpha uint8) {
	le := binary.LittleEndian
	by := uint64(alpha) * 257 * 257
	d = d[:len(s)]
	for i := 0; i+4 <= len(s); {
		v := le.Uint32(s[i : i+4])
		rb, ga := split(v)
		pale := join(narrow(rb*by), narrow(ga*by))
		le.PutUint32(d[i:i+4], pale)
		i += 4
		// The next ones are often the same.
		two, pales := uint64(v)<<32|uint64(v), uint64(pale)<<32|uint64(pale)
		for ; i+8 <= len(s) && le.Uint64(s[i:i+8]) == two; i += 8 {
			le.PutUint64(d[i:i+8], pales)
		}
	}
}
