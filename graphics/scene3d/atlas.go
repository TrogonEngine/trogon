package scene3d

import (
	"encoding/binary"
	"errors"
	"image"
	"math"

	"github.com/qmuntal/gltf"
)

// One descriptor and up to fourteen mip levels per texture. All offsets
// count RGBA8 texels from the start of the atlas, including the header.
// See graphics/render/shaders/layer_sampler.wgsl and the WebGL overflow sampler.
// The last six words hold two rows of an optional affine UV transform.
const atlasWords = 22

// The two low pairs describe addressing. Bits 4 and 5 select nearest
// magnification and minification. Bits 6 and 7 control mip selection.
func (s Sampler) mode() uint32 {
	wrap := func(mode gltf.WrappingMode) uint32 {
		switch mode {
		case gltf.WrapClampToEdge:
			return 1
		case gltf.WrapMirroredRepeat:
			return 2
		}
		return 0
	}
	mode := wrap(s.S) | wrap(s.T)<<2
	if s.Mag == gltf.MagNearest {
		mode |= 16
	}
	switch s.Min {
	case gltf.MinNearest, gltf.MinNearestMipMapLinear, gltf.MinNearestMipMapNearest:
		mode |= 32
	}
	switch s.Min {
	case gltf.MinLinearMipMapNearest, gltf.MinNearestMipMapNearest:
		mode |= 64
	case gltf.MinLinear, gltf.MinNearest:
		mode |= 128
	}
	return mode
}

// RGB is averaged in linear light, even for maps that use alpha as a
// separate, linear roughness or coverage channel.
var linearByte = func() (v [256]float64) {
	for i := range v {
		x := float64(i) / 255
		if x <= .04045 {
			v[i] = x / 12.92
		} else {
			v[i] = math.Pow((x+.055)/1.055, 2.4)
		}
	}
	return
}()

var encodedByte = func() (v [4097]byte) {
	for i := range v {
		x := float64(i) / 4096
		if x <= .0031308 {
			x *= 12.92
		} else {
			x = 1.055*math.Pow(x, 1/2.4) - .055
		}
		v[i] = byte(x*255 + .5)
	}
	return
}()

func reduceMap(dst, src []byte, width, height int, srgb bool) {
	w, h := max(1, width/2), max(1, height/2)
	for y := range h {
		y0, y1 := y*height/h, (y+1)*height/h
		for x := range w {
			x0, x1 := x*width/w, (x+1)*width/w
			count := (x1 - x0) * (y1 - y0)
			for c := range 4 {
				var sum float64
				for sy := y0; sy < y1; sy++ {
					for sx := x0; sx < x1; sx++ {
						b := src[4*(sy*width+sx)+c]
						if srgb && c < 3 {
							sum += linearByte[b]
						} else {
							sum += float64(b)
						}
					}
				}
				mean := sum / float64(count)
				if srgb && c < 3 {
					dst[4*(y*w+x)+c] = encodedByte[int(mean*4096+.5)]
				} else {
					dst[4*(y*w+x)+c] = byte(mean + .5)
				}
			}
		}
	}
}

// A mip chain is shared even when the same image has several samplers.
// No resizing or channel packing is required when the maps use different
// dimensions or UV coordinates. The zero key denotes an absent slot.
type atlasKey [MapCount + ShaderTextureCount]textureKey

func (maps atlasKey) build() (textureKey, error) {
	// Plan the flattened mip chains before allocating the upload.
	type chain struct {
		key    textureKey
		offset int
	}
	var chains []chain
	var header [len(maps)][atlasWords]uint32
	texels := len(maps) * atlasWords
	for i, k := range maps {
		if k.pixels == nil {
			continue
		}
		w, h := k.pixels.Rect.Dx(), k.pixels.Rect.Dy()
		if !k.validImage() || w > 8192 || h > 8192 {
			return textureKey{}, errors.New("scene3d: invalid layer texture dimensions")
		}
		d := &header[i]
		d[0] = uint32(w) | uint32(h)<<16
		d[1] = k.sampler.mode()
		if k.srgb {
			d[1] |= 256
		}
		if k.transform != nil {
			d[1] |= 512
			for j, f := range k.transform.rows() {
				if !finite(f) {
					return textureKey{}, errors.New("scene3d: invalid texture transform")
				}
				d[16+j] = math.Float32bits(f)
			}
			k.transform = nil
		}
		k.sampler = Sampler{}
		offset := texels
		for _, c := range chains {
			if c.key == k {
				offset = c.offset
				break
			}
		}
		fresh := offset == texels
		if fresh {
			chains = append(chains, chain{k, offset})
		}
		for level := 0; ; level++ {
			d[2+level] = uint32(offset)
			offset += w * h
			if w == 1 && h == 1 {
				break
			}
			w, h = max(1, w/2), max(1, h/2)
		}
		if fresh {
			texels = offset
			if texels > 8192*8192 {
				return textureKey{}, errors.New("scene3d: material layer atlas exceeds 8192² texels")
			}
		}
	}
	width := 32
	for width*width < texels {
		width *= 2
	}
	atlas := image.NewNRGBA(image.Rect(0, 0, width, (texels+width-1)/width))
	for slot, desc := range header {
		for i, v := range desc {
			binary.LittleEndian.PutUint32(atlas.Pix[4*(slot*atlasWords+i):], v)
		}
	}
	for _, c := range chains {
		k := c.key
		w, h := k.pixels.Rect.Dx(), k.pixels.Rect.Dy()
		dst := atlas.Pix[4*c.offset:]
		copy(dst, k.bytes())
		for w != 1 || h != 1 {
			next := dst[4*w*h:]
			reduceMap(next, dst, w, h, k.srgb)
			dst = next
			w, h = max(1, w/2), max(1, h/2)
		}
	}
	return textureKey{pixels: atlas, atlas: true}, nil
}
