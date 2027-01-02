package bake

import (
	"bytes"
	"cmp"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"image"
	"io"
	"slices"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

const (
	aseMagic      = 0xA5E0
	aseFrameMagic = 0xF1FA
	aseMaxFrames  = 4096
)

type aseLayer struct {
	name       string
	visible    bool
	background bool
	tiles      bool
	blend      int
	opacity    int
	parent     int // the group it is composited in, or -1 for the picture
	order      int // among the layers of its parent
	children   int
}

type aseCel struct {
	layer, x, y, opacity, z int
	group                   bool // the picture of the group in layer
	w, h, depth             int
	pix                     []byte // as in the file
}

type aseFile struct {
	w, h, depth int
	clear       int // the transparent palette index
	opacity     bool
	groups      bool            // groups have an opacity and a blend mode of their own
	palette     [256][4]uint8   // of the frame being read or drawn
	palettes    [][256][4]uint8 // of each frame
	layers      []aseLayer
	parents     []int // the layer at each level
	roots       int   // layers without a parent
	frames      [][]aseCel
	budget      int // bytes of pixels the file may still unpack
}

// decodeAseprite reads an Aseprite file. The frames of an animation lie side
// by side, from the left, in one strip.
func decodeAseprite(data []byte, lim assets.Limits) (*image.NRGBA, error) {
	r := &reader{b: data, order: binary.LittleEndian}
	r.take(6)
	frames := r.u16()
	f := &aseFile{w: r.u16(), h: r.u16(), depth: r.u16()}
	flags := r.u32()
	f.opacity, f.groups = flags&1 != 0, flags&2 != 0
	r.take(10)
	f.clear = r.u8()
	r.take(99)
	if r.short || frames < 1 || f.depth != 8 && f.depth != 16 && f.depth != 32 {
		return nil, corruptf("not an Aseprite header")
	}
	if frames > aseMaxFrames {
		return nil, fmt.Errorf("%w: %d Aseprite frames", assets.ErrLimit, frames)
	}
	if err := checkSize("Aseprite", frames*f.w, f.h, lim); err != nil {
		return nil, fmt.Errorf("%w (%d frames side by side)", err, frames)
	}
	f.budget = int(lim.MaxFileBytes)
	for range frames {
		size := r.u32()
		fr := &reader{b: r.take(size - 4), order: binary.LittleEndian}
		if fr.u16() != aseFrameMagic {
			return nil, corruptf("Aseprite frame %d", len(f.frames))
		}
		chunks := fr.u16()
		fr.take(4)
		if n := fr.u32(); n != 0 {
			chunks = n
		}
		f.frames = append(f.frames, nil)
		old := true
		for i := 0; i < chunks && !fr.short; i++ {
			n := fr.u32()
			c := &reader{b: fr.take(n - 4), order: binary.LittleEndian}
			kind := c.u16()
			var err error
			switch {
			case c.short:
				err = corruptf("Aseprite chunk")
			case kind == 0x2019:
				old = false
				err = f.newPalette(c)
			case kind == 0x0004 && old:
				err = f.oldPalette(c)
			case kind == 0x2004:
				err = f.layer(c)
			case kind == 0x2005:
				err = f.cel(c)
			}
			if err != nil {
				return nil, err
			}
		}
		if fr.short {
			return nil, corruptf("Aseprite frame %d ends early", len(f.frames)-1)
		}
		f.palettes = append(f.palettes, f.palette)
	}
	img := image.NewNRGBA(image.Rect(0, 0, frames*f.w, f.h))
	for i, cels := range f.frames {
		f.palette = f.palettes[i]
		items := map[int][]aseCel{}
		seen := map[int]bool{-1: true}
		for _, c := range cels {
			at := f.layers[c.layer].parent
			items[at] = append(items[at], c)
			for !seen[at] {
				seen[at] = true
				up := f.layers[at].parent
				items[up] = append(items[up], aseCel{layer: at, group: true})
				at = up
			}
		}
		frame := &image.NRGBA{Pix: img.Pix[4*i*f.w:], Stride: img.Stride, Rect: image.Rect(0, 0, f.w, f.h)}
		if err := f.compose(frame, items, -1); err != nil {
			return nil, err
		}
	}
	return img, nil
}

// compose draws the cels and groups of one parent over dst.
func (f *aseFile) compose(dst *image.NRGBA, items map[int][]aseCel, parent int) error {
	// The z-index moves a cel among the layers beside it.
	cels := items[parent]
	slices.SortStableFunc(cels, func(a, b aseCel) int {
		return cmp.Or(cmp.Compare(f.layers[a.layer].order+a.z, f.layers[b.layer].order+b.z), cmp.Compare(a.z, b.z), cmp.Compare(a.layer, b.layer))
	})
	for _, c := range cels {
		if !c.group {
			if err := f.draw(dst, c); err != nil {
				return err
			}
			continue
		}
		// A group is a picture of its own, laid over the ones below.
		size := 4 * dst.Rect.Dx() * dst.Rect.Dy()
		if size > f.budget {
			return fmt.Errorf("%w: the Aseprite groups need too much memory", assets.ErrLimit)
		}
		f.budget -= size
		own := image.NewNRGBA(dst.Rect)
		if err := f.compose(own, items, c.layer); err != nil {
			return err
		}
		c.w, c.h, c.depth, c.opacity, c.pix = f.w, f.h, 32, 255, own.Pix
		if err := f.draw(dst, c); err != nil {
			return err
		}
		f.budget += size
	}
	return nil
}

func (f *aseFile) newPalette(c *reader) error {
	c.take(4)
	from, to := c.u32(), c.u32()
	c.take(8)
	if from > to || to > 255 {
		return corruptf("Aseprite palette from %d to %d", from, to)
	}
	for i := from; i <= to; i++ {
		named := c.u16()&1 != 0
		copy(f.palette[i][:], c.take(4))
		if named {
			c.take(c.u16())
		}
	}
	if c.short {
		return corruptf("Aseprite palette ends early")
	}
	return nil
}

func (f *aseFile) oldPalette(c *reader) error {
	i := 0
	for range c.u16() {
		i += c.u8()
		n := c.u8()
		if n == 0 {
			n = 256
		}
		for ; n > 0; n, i = n-1, i+1 {
			rgb := c.take(3)
			if rgb == nil || i > 255 {
				return corruptf("Aseprite palette")
			}
			f.palette[i] = [4]uint8{rgb[0], rgb[1], rgb[2], 255}
		}
	}
	return nil
}

func (f *aseFile) layer(c *reader) error {
	flags, kind, level := c.u16(), c.u16(), c.u16()
	c.take(4)
	l := aseLayer{parent: -1, order: len(f.layers), blend: c.u16(), opacity: c.u8(), background: flags&8 != 0, tiles: kind == 2}
	c.take(3)
	l.name = string(c.take(c.u16()))
	if c.short || level > len(f.parents) {
		return corruptf("Aseprite layer %d", len(f.layers))
	}
	if group := kind == 1; !group && !f.opacity || group && !f.groups {
		l.opacity = 255
	}
	l.visible = flags&1 != 0 && flags&64 == 0 // 64: a reference image
	f.parents = f.parents[:level]
	if level > 0 {
		l.visible = l.visible && f.layers[f.parents[level-1]].visible
	}
	if f.groups {
		siblings := &f.roots
		if level > 0 {
			l.parent = f.parents[level-1]
			siblings = &f.layers[l.parent].children
		}
		l.order = *siblings
		*siblings++
	}
	// Any layer may stand as a parent; only groups have children.
	f.parents = append(f.parents, len(f.layers))
	f.layers = append(f.layers, l)
	return nil
}

func (f *aseFile) cel(c *reader) error {
	layer, x, y, opacity, kind, z := c.u16(), int(int16(c.u16())), int(int16(c.u16())), c.u8(), c.u16(), int(int16(c.u16()))
	c.take(5)
	if c.short || layer >= len(f.layers) {
		return corruptf("Aseprite cel of layer %d", layer)
	}
	if !f.layers[layer].visible {
		return nil
	}
	cel := aseCel{layer: layer, x: x, y: y, opacity: opacity, z: z, depth: f.depth}
	at := len(f.frames) - 1
	switch kind {
	case 1: // linked
		from := c.u16()
		if from >= at {
			return corruptf("Aseprite frame %d links to %d", at, from)
		}
		i := slices.IndexFunc(f.frames[from], func(o aseCel) bool { return o.layer == layer })
		if i < 0 {
			return nil // linked to an empty cel
		}
		linked := f.frames[from][i]
		cel.w, cel.h, cel.pix = linked.w, linked.h, linked.pix
	case 0, 2:
		cel.w, cel.h = c.u16(), c.u16()
		n := cel.w * cel.h * f.depth / 8
		if f.budget -= n; f.budget < 0 {
			return fmt.Errorf("%w: the Aseprite file unpacks to too much", assets.ErrLimit)
		}
		if kind == 0 {
			cel.pix = c.take(n)
		} else {
			if n > 1100*len(c.b) { // more than zlib can pack
				return corruptf("Aseprite cel ends early")
			}
			z, err := zlib.NewReader(bytes.NewReader(c.b))
			if err != nil {
				return corruptf("Aseprite cel: %v", err)
			}
			defer z.Close()
			cel.pix = make([]byte, n)
			if _, err := io.ReadFull(z, cel.pix); err != nil {
				return corruptf("Aseprite cel: %v", err)
			}
		}
		if c.short {
			return corruptf("Aseprite cel ends early")
		}
	default:
		return fmt.Errorf("%w: Aseprite layer %q holds a tilemap; convert it to a normal layer", assets.ErrUnsupported, f.layers[layer].name)
	}
	f.frames[at] = append(f.frames[at], cel)
	return nil
}

// draw lays a cel over dst.
func (f *aseFile) draw(dst *image.NRGBA, c aseCel) error {
	l := &f.layers[c.layer]
	mix := aseBlend(l.blend)
	if mix == nil {
		return fmt.Errorf("%w: Aseprite layer %q has blend mode %d; use normal, multiply, screen, darken, lighten, addition or subtract", assets.ErrUnsupported, l.name, l.blend)
	}
	opacity := div255(c.opacity * l.opacity)
	for y := max(0, -c.y); y < c.h && c.y+y < f.h; y++ {
		for x := max(0, -c.x); x < c.w && c.x+x < f.w; x++ {
			var s [4]uint8
			switch i := y*c.w + x; c.depth {
			case 32:
				copy(s[:], c.pix[4*i:])
			case 16:
				v := c.pix[2*i]
				s = [4]uint8{v, v, v, c.pix[2*i+1]}
			default:
				if v := int(c.pix[i]); v != f.clear || l.background {
					s = f.palette[v]
				}
			}
			sa := div255(int(s[3]) * opacity)
			if sa == 0 {
				continue
			}
			d := dst.Pix[(c.y+y)*dst.Stride+4*(c.x+x):]
			da := int(d[3])
			out := 255*sa + da*(255-sa) // alpha times 255
			for k := range 3 {
				src, back := int(s[k]), int(d[k])
				src = div255(src*(255-da) + mix(back, src)*da)
				d[k] = uint8((src*sa*255 + back*da*(255-sa) + out/2) / out)
			}
			d[3] = uint8(div255(out))
		}
	}
	return nil
}

// div255 is v/255 to the nearest whole number.
func div255(v int) int { return (v + 127) / 255 }

func aseBlend(mode int) func(back, src int) int {
	switch mode {
	case 0:
		return func(_, s int) int { return s }
	case 1:
		return func(b, s int) int { return div255(b * s) }
	case 2:
		return func(b, s int) int { return b + s - div255(b*s) }
	case 4:
		return func(b, s int) int { return min(b, s) }
	case 5:
		return func(b, s int) int { return max(b, s) }
	case 16:
		return func(b, s int) int { return min(b+s, 255) }
	case 17:
		return func(b, s int) int { return max(b-s, 0) }
	}
	return nil
}
