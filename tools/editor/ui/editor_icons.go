package ui

import (
	"image"
	"image/color"
	"image/draw"

	"github.com/trogonengine/trogon/foundation/core/contracts/ui"
	"github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// Small line drawings on a shared 20-unit grid. Rasterize each mask once,
// independent of the row colour, with four subpixels along each axis.
type symbol uint8

const (
	cube symbol = iota
	stack
	lamp
	node
	eye
	closedEye
	search
	play
	sliders
	plus
	move
	cursor
	turn
	resize
	console
	folder
	sheet
	shortcut
	check
	branch
	chevron
	undo
	redo
	logo
	sun
	camera
	upload
	close
	globe
	gridSnap
	angleSnap
	bulb
	shadedCube
	gizmoAxes
	more
	gear
	gitBranch
	nSymbols
)

func (s symbol) strokes() [][]int {
	switch s {
	case cube:
		return [][]int{{10, 2, 18, 6, 18, 14, 10, 18, 2, 14, 2, 6, 10, 2}, {2, 6, 10, 10, 18, 6}, {10, 10, 10, 18}}
	case stack:
		return [][]int{{1, 6, 10, 2, 19, 6, 10, 10, 1, 6}, {2, 10, 10, 14, 18, 10}, {2, 14, 10, 18, 18, 14}}
	case lamp:
		return [][]int{{7, 14, 7, 12, 5, 10, 4, 7, 5, 4, 8, 2, 12, 2, 15, 4, 16, 7, 15, 10, 13, 12, 13, 14, 7, 14}, {8, 17, 12, 17}}
	case node:
		return [][]int{{10, 3, 17, 10, 10, 17, 3, 10, 10, 3}, {9, 10, 11, 10}}
	case eye:
		return [][]int{{1, 10, 4, 6, 8, 4, 12, 4, 16, 6, 19, 10, 16, 14, 12, 16, 8, 16, 4, 14, 1, 10}, {7, 10, 8, 8, 10, 7, 12, 8, 13, 10, 12, 12, 10, 13, 8, 12, 7, 10}}
	case closedEye:
		return [][]int{{2, 8, 4, 11, 8, 13, 12, 13, 16, 11, 18, 8}, {5, 12, 3, 15}, {10, 13, 10, 17}, {15, 12, 17, 15}}
	case search:
		return [][]int{{2, 8, 3, 5, 5, 3, 8, 2, 11, 3, 13, 5, 14, 8, 13, 11, 11, 13, 8, 14, 5, 13, 3, 11, 2, 8}, {13, 13, 18, 18}}
	case play:
		return [][]int{{5, 3, 16, 10, 5, 17, 5, 3}, {7, 7, 12, 10, 7, 13, 7, 7}, {8, 9, 8, 11}}
	case sliders:
		return [][]int{{2, 5, 5, 5}, {9, 5, 18, 5}, {2, 10, 11, 10}, {15, 10, 18, 10}, {2, 15, 5, 15}, {9, 15, 18, 15}, {6, 3, 9, 3, 9, 7, 6, 7, 6, 3}, {11, 8, 14, 8, 14, 12, 11, 12, 11, 8}, {6, 13, 9, 13, 9, 17, 6, 17, 6, 13}}
	case plus:
		return [][]int{{10, 3, 10, 17}, {3, 10, 17, 10}}
	case cursor:
		return [][]int{{3, 2, 7, 17, 10, 12, 15, 18, 18, 15, 12, 10, 17, 7, 3, 2}}
	case move:
		return [][]int{{1, 10, 19, 10}, {10, 1, 10, 19}, {7, 4, 10, 1, 13, 4}, {7, 16, 10, 19, 13, 16}, {4, 7, 1, 10, 4, 13}, {16, 7, 19, 10, 16, 13}}
	case turn:
		return [][]int{{3, 8, 5, 5, 9, 3, 13, 4, 16, 7, 17, 11, 15, 15, 12, 17, 7, 17, 4, 14}, {3, 3, 3, 8, 8, 8}}
	case resize:
		return [][]int{{3, 11, 3, 17, 9, 17}, {11, 3, 17, 3, 17, 9}, {3, 17, 17, 3}}
	case console:
		return [][]int{{3, 5, 8, 10, 3, 15}, {10, 15, 17, 15}}
	case folder:
		return [][]int{{2, 5, 8, 5, 10, 7, 18, 7, 18, 16, 2, 16, 2, 5}, {2, 9, 18, 9}}
	case sheet:
		return [][]int{{4, 2, 12, 2, 16, 6, 16, 18, 4, 18, 4, 2}, {12, 2, 12, 6, 16, 6}, {7, 10, 13, 10}, {7, 13, 12, 13}}
	case shortcut:
		return [][]int{{3, 8, 3, 3, 8, 3}, {12, 3, 17, 3, 17, 8}, {3, 12, 3, 17, 8, 17}, {12, 17, 17, 17, 17, 12}, {8, 8, 12, 8, 12, 12, 8, 12, 8, 8}}
	case check:
		return [][]int{{3, 10, 8, 15, 17, 5}}
	case chevron:
		return [][]int{{5, 8, 10, 13, 15, 8}}
	case branch:
		return [][]int{{3, 3, 7, 3, 7, 7, 3, 7, 3, 3}, {5, 7, 5, 15, 11, 15}, {11, 13, 17, 13, 17, 17, 11, 17, 11, 13}, {5, 9, 11, 9}, {11, 7, 17, 7, 17, 11, 11, 11, 11, 7}}
	}
	return nil
}

// svgName is the bundled SVG drawn for a symbol, or "" for the
// symbols that keep their stroke list.
func (s symbol) svgName() string {
	return map[symbol]string{
		cube: "cube", stack: "hierarchy", lamp: "light", search: "search", play: "play",
		sliders: "inspector", plus: "add", move: "move-tool", cursor: "select-tool",
		turn: "rotate-tool", resize: "scale-tool", console: "console", folder: "assets",
		sheet: "scene-file", shortcut: "selection", chevron: "chevron-down", undo: "undo",
		redo: "redo", logo: "trogon-logo", sun: "light", camera: "camera", upload: "import-asset",
		close: "close", globe: "global-local", gridSnap: "grid-snap", angleSnap: "angle-snap",
		bulb: "shaded-lit", shadedCube: "shaded-cube", gizmoAxes: "transform-gizmo",
		more: "more-options", gear: "settings", gitBranch: "git-branch",
	}[s]
}

// size is the icon's raster height in pixels.
func (s symbol) size() int {
	switch s {
	case eye, closedEye, cube, lamp, node, sheet, folder, console, shortcut:
		return 16
	case logo:
		return 24
	}
	return 18
}

func (s symbol) layers() []iconLayer {
	if name := s.svgName(); name != "" {
		icon, err := loadIcon(name)
		if err != nil {
			panic(err) // embedded at build time; covered by TestIcons
		}
		return rasterIcon(icon, s.size())
	}
	return []iconLayer{{mask: s.raster()}}
}

func (s symbol) raster() *image.Alpha {
	const n = 4
	size := 18
	switch s {
	case eye, closedEye, cube, lamp, node, sheet, folder, console, shortcut:
		size = 16
	}
	paths := s.strokes()
	a := image.NewAlpha(image.Rect(0, 0, size, size))
	for y := range size {
		for x := range size {
			hits := 0
			for i := range n * n {
				px := 20 * (float64(n*x+i%n) + .5) / float64(size*n)
				py := 20 * (float64(n*y+i/n) + .5) / float64(size*n)
				if covers(paths, px, py) {
					hits++
				}
			}
			a.SetAlpha(x, y, color.Alpha{A: uint8((hits*255 + 8) / 16)})
		}
	}
	return a
}
func covers(paths [][]int, x, y float64) bool {
	for _, path := range paths {
		for i := 2; i < len(path); i += 2 {
			ax, ay := float64(path[i-2]), float64(path[i-1])
			dx, dy := float64(path[i])-ax, float64(path[i+1])-ay
			t := max(0., min(1., ((x-ax)*dx+(y-ay)*dy)/(dx*dx+dy*dy)))
			u, v := x-ax-t*dx, y-ay-t*dy
			if u*u+v*v <= .88*.88 {
				return true
			}
		}
	}
	return false
}
func (cache *EditorPainter) icon(dst *image.RGBA, s symbol, x, y int, c uint32) {
	layers := cache.masks[s]
	if layers == nil {
		layers = s.layers()
		cache.masks[s] = layers
	}
	for _, l := range layers {
		b := l.mask.Bounds()
		fg := c
		if l.colour != 0 {
			fg = l.colour & 0xffffff
		}
		draw.DrawMask(dst, b.Add(image.Pt(x-b.Dx()/2, y-b.Dy()/2)), solid(fg), image.Point{}, l.mask, image.Point{}, draw.Over)
	}
}
func typeIcon(k ui.EntityIcon) (symbol, uint32) {
	switch k {
	case ui.EntityLight:
		return lamp, studio.Warn
	case ui.EntityMesh:
		return cube, studio.AxisZ
	case ui.EntityModel:
		return stack, studio.Violet
	default:
		return node, typeQuiet
	}
}
