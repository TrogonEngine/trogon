package scene3d

import "image"

type textureKey struct {
	pixels    *image.NRGBA
	srgb      bool
	sampler   Sampler
	atlas     bool
	transform *TextureTransform
}

type materialKey struct {
	*Material
	cast   bool
	vertex *vertexProgram
}

type entry[V any] struct {
	value V
	used  bool
}

// Each frame marks live resources. Sweep in dependency order after extraction.
type cache[K comparable, V any] map[K]*entry[V]

func (c cache[K, V]) get(key K, create func(K) (V, error)) (V, error) {
	e := c[key]
	if e == nil {
		value, err := create(key)
		if err != nil {
			return value, err
		}
		e = &entry[V]{value: value}
		c[key] = e
	}
	e.used = true
	return e.value, nil
}

func (c cache[K, V]) sweep(destroy func(V) error) error {
	for key, e := range c {
		if e.used {
			e.used = false
			continue
		}
		if err := destroy(e.value); err != nil {
			return err
		}
		delete(c, key)
	}
	return nil
}

func (k textureKey) validImage() bool {
	p := k.pixels
	w, h := p.Rect.Dx(), p.Rect.Dy()
	return w > 0 && h > 0 && w <= len(p.Pix)/4 && p.Stride >= 4*w && h-1 <= (len(p.Pix)-4*w)/p.Stride
}

func (k textureKey) bytes() []byte {
	p := k.pixels
	size := 4 * p.Rect.Dx()
	if p.Stride == size {
		return p.Pix[:size*p.Rect.Dy()]
	}
	dst := make([]byte, size*p.Rect.Dy())
	for y := range p.Rect.Dy() {
		copy(dst[y*size:], p.Pix[y*p.Stride:y*p.Stride+size])
	}
	return dst
}
