package ui

import (
	"image"
	"image/draw"
	"sync"
)

type iconKey struct {
	name string
	size int
}

var iconCache sync.Map // iconKey to []iconLayer

// DrawIcon paints the bundled icon called name over dst, size pixels high
// and centred on at, in the packed colour c. Colours fixed by the icon, such
// as the logo's, stay. An unknown name draws nothing and returns false.
func DrawIcon(dst *image.RGBA, name string, at image.Point, size int, c uint32) bool {
	key := iconKey{name, size}
	layers, ok := iconCache.Load(key)
	if !ok {
		icon, err := loadIcon(name)
		if err != nil || size < 1 {
			return false
		}
		layers, _ = iconCache.LoadOrStore(key, rasterIcon(icon, size))
	}
	for _, l := range layers.([]iconLayer) {
		b := l.mask.Bounds()
		fg := c
		if l.colour != 0 {
			fg = l.colour & 0xffffff
		}
		draw.DrawMask(dst, b.Add(at.Sub(image.Pt(b.Dx()/2, b.Dy()/2))), solid(fg), image.Point{}, l.mask, image.Point{}, draw.Over)
	}
	return true
}
