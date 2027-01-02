package screen

import (
	"bytes"
	"crypto/sha256"
	"image"
	"io/fs"
	"runtime"
	"sync"
	"weak"

	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// loadedPicture is the picture of a file. All widgets that show it share it.
type loadedPicture struct {
	primitives.Pixels
	mu     sync.Mutex
	scaled map[image.Point]weak.Pointer[image.RGBA] // those that widgets show
	inks   map[widget.Color]weak.Pointer[loadedPicture]
	from   *loadedPicture // that this one has in another color, which stays loaded for it
}

// inked returns the picture in another color, or the same one if it has more
// than one color. Widgets with the same color share it.
func (p *loadedPicture) inked(ink widget.Color) *loadedPicture {
	p.mu.Lock()
	defer p.mu.Unlock()
	if other := p.inks[ink].Value(); other != nil {
		return other
	}
	img := p.Image()
	out := inked(img, ink)
	if out == img {
		return p
	}
	for c, old := range p.inks {
		if old.Value() == nil {
			delete(p.inks, c)
		}
	}
	if p.inks == nil {
		p.inks = map[widget.Color]weak.Pointer[loadedPicture]{}
	}
	other := &loadedPicture{Pixels: primitives.Picture(out), from: p}
	p.inks[ink] = weak.Make(other)
	return other
}

// Scaled returns the picture at another size. Widgets made again for the same
// screen show the one that those before them had.
func (p *loadedPicture) Scaled(size image.Point, scale func() *image.RGBA) *image.RGBA {
	p.mu.Lock()
	defer p.mu.Unlock()
	img := p.scaled[size].Value()
	if img == nil {
		img = scale()
		for s, old := range p.scaled {
			if old.Value() == nil {
				delete(p.scaled, s)
			}
		}
		if p.scaled == nil {
			p.scaled = map[image.Point]weak.Pointer[image.RGBA]{}
		}
		p.scaled[size] = weak.Make(img)
	}
	return img
}

// pictures has the pictures that widgets still show, by what is in their
// files. Every change in an editor builds the whole screen again, for each of
// its sizes, and decoding takes far longer than reading and comparing.
var pictures struct {
	sync.Mutex
	loaded map[[sha256.Size]byte]weak.Pointer[loadedPicture]
}

func loadPicture(files fs.FS, name string) (*loadedPicture, error) {
	data, err := fs.ReadFile(files, name)
	if err != nil {
		return nil, err
	}
	key := sha256.Sum256(data)
	pictures.Lock()
	p := pictures.loaded[key].Value()
	pictures.Unlock()
	if p != nil {
		return p, nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	p = &loadedPicture{Pixels: primitives.Picture(img)}
	pictures.Lock()
	defer pictures.Unlock()
	if other := pictures.loaded[key].Value(); other != nil {
		return other, nil // decoded at the same time
	}
	if pictures.loaded == nil {
		pictures.loaded = map[[sha256.Size]byte]weak.Pointer[loadedPicture]{}
	}
	pictures.loaded[key] = weak.Make(p)
	runtime.AddCleanup(p, forgetPicture, key)
	return p, nil
}

func forgetPicture(key [sha256.Size]byte) {
	pictures.Lock()
	defer pictures.Unlock()
	if p, ok := pictures.loaded[key]; ok && p.Value() == nil { // not loaded again since
		delete(pictures.loaded, key)
	}
}
