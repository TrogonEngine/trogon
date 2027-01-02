package geometrypages

import "github.com/go-gl/mathgl/mgl32"

// ColourMode replaces each instance tint while retaining alpha, textures,
// motion and the material shader. Natural restores the original tint.
type ColourMode uint8

const (
	Natural ColourMode = iota
	ByPage
	ByLevel
	ByDetail
)

// Debug operates on one stream on the renderer thread. Freeze retains the
// last complete draw selection, including any active collapse weights.
// Cameras, transforms and instance counts remain live.
type Debug struct {
	Colour ColourMode
	Freeze bool
}

type selection struct {
	page   int
	weight float32
}

func (s *Stream) SetDebug(d Debug) { s.debug = d }

// SelectedPage describes one patch of the current cut. Page bounds remain
// in object space. The same cut is drawn at every placement.
type SelectedPage struct {
	Page
	Index, Level int
	Collapse     float32
}

func (s *Stream) Selection(dst []SelectedPage) []SelectedPage {
	for _, d := range s.drawn {
		dst = append(dst, SelectedPage{s.nodes[d.page].page, d.page, s.level(d.page), d.weight})
	}
	return dst
}

func (s *Stream) level(i int) int {
	level := 0
	for i = s.nodes[i].page.Parent; i >= 0; i = s.nodes[i].page.Parent {
		level++
	}
	return level
}

func (s *Stream) colour(i int, a float32) mgl32.Vec4 {
	switch s.debug.Colour {
	case ByLevel:
		i = s.level(i)
	case ByDetail:
		if len(s.nodes[i].children) == 0 {
			return mgl32.Vec4{.08, .9, .32, a}
		}
		if s.nodes[i].split == s.frame {
			return mgl32.Vec4{1, .12, .06, a}
		}
		return mgl32.Vec4{.12, .36, .95, a}
	}
	key := uint32(i+1) * 0x9e3779b9
	lane := func(shift uint) float32 { return .12 + .88*float32((key>>shift)&255)/255 }
	return mgl32.Vec4{lane(0), lane(8), lane(16), a}
}
