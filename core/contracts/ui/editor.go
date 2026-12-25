package ui

import "image"

const AssetCardWidth = 196

func AssetColumns(width int) int { return max(1, (width-100)/AssetCardWidth) }

type AssetCard struct {
	Name, Kind string
	Image      *image.RGBA
}

type CheckoutPanel struct {
	Documents    []string
	Start, Total int
}

type ConflictPanel struct {
	Document, Path, Reason, Base, Ours, Theirs string
	Index, Count                               int
}

type RecoveryPanel struct {
	Document, Reason, Archive string
	Record                    int
}

// Marker labels an editor-only handle at a projected pivot.
type Marker struct {
	Center   image.Point
	Label    string
	Selected bool
}

// Editor is the visible subset of the hierarchy and the current inspector.
type Editor struct {
	Shaper                          TextShaper
	Lab                             *Lab
	Empty                           bool // The scene has no entities, independent of hierarchy filters.
	Fields                          *FieldPanel
	TransformLabel                  string
	HasLight                        bool
	Light                           [7]float32
	LightMixed                      [7]bool
	LightFocus                      int // 1..7 for range, intensity, RGB and cone. Zero for transform.
	LightRGB                        [3]byte
	LightSpot, LightTypeMixed       bool
	LightShadows, LightShadowsMixed bool
	InspectorFirst                  int

	Halos                      []Halo    // Under the markers and handles.
	Agents                     *AgentBar // Nil while no agent works here.
	Markers                    []Marker
	Recovery                   *RecoveryPanel
	Conflict                   *ConflictPanel
	Checkout                   *CheckoutPanel
	Marquee                    image.Rectangle
	Browsing, MoreAssets       bool
	Assets                     []AssetCard
	AssetStatus                string
	Material                   *MaterialPanel
	Mixed                      [3]bool
	NumberFocus                bool
	NumberText                 string
	Dock                       Dock
	SelectionCount             int
	Menu                       CommandMenu
	Handles                    [3]Handle
	Orientation                [3][3]float32
	Tool                       string
	Width, Height              int
	Document, Status, Name, ID string
	Rows                       []string
	Icons                      []EntityIcon
	Hidden                     []bool
	ActiveIcon                 EntityIcon
	RowCount, ToolIndex        int
	Playing, LevelView         bool
	Marked                     []bool
	Selected, Axis             int
	XYZ                        [3]float32
	// Transform holds position, rotation in degrees and scale, one row
	// each, for the side-by-side inspector; NumberRow is the edited row.
	Transform      [3][3]float32
	TransformMixed [3][3]bool
	NumberRow      int
	Dirty          bool
	Revision       uint64
	Filter         string // hierarchy name filter
	FilterFocus    bool
}

const (
	EditorLeft   = 238
	EditorRight  = 258
	EditorTop    = 54
	NumberTop    = 196
	NumberStride = 47
	EditorRow    = 32
	EditorFirst  = 108 // bottom of the panel headings
	// HierarchyFirst is the first hierarchy row, below the filter field.
	HierarchyFirst = EditorFirst + 44
	EditorBottom   = 100
	// The document tabs and the viewport toolbar sit between the top bar
	// and the scene: ViewTabs high, then the toolbar down to ViewTop.
	ViewTabs = 34
	ViewTop  = EditorTop + 72
)

// Handle is one projected viewport axis and its hit target.
type Handle struct {
	From, To [2]float32
	Visible  bool
}

// CommandMenu is a visible slice of the editor command registry.
type CommandMenu struct {
	Groups             []string
	Title              string
	X, Width, Selected int
	Items              []CommandItem
}
type CommandItem struct {
	Label, Shortcut string
	Disabled        bool
}

const (
	MenuStart = 104
	MenuTab   = 64
	MenuWidth = 380
)

// Dock stores split ratios in ten-thousandths of the window. Zero
// retains the original fixed size, including for older session files.
type Dock struct {
	Left, Right, Bottom          int
	SelectionTab, SelectionFirst bool
}

const DockTabWidth = 120

func (d Dock) Valid() bool {
	return d.Left >= 0 && d.Left <= 4000 && d.Right >= 0 && d.Right <= 4000 && d.Bottom >= 0 && d.Bottom <= 5000
}

func (d Dock) Sizes(w, h int) (left, right, bottom int) {
	size := func(ratio, extent, defaultSize, minimum, maximum int) int {
		if ratio == 0 {
			return defaultSize
		}
		return min(maximum, max(minimum, (ratio*extent+5000)/10000))
	}
	return size(d.Left, w, EditorLeft, 174, w*4/10), size(d.Right, w, EditorRight, 216, w*4/10), size(d.Bottom, h, EditorBottom, 88, h/2)
}

// Viewport is the part of the overlay reserved for the scene.
func (d Dock) Viewport(w, h int) image.Rectangle {
	left, right, bottom := d.Sizes(w, h)
	return image.Rectangle{Min: image.Pt(left, ViewTop), Max: image.Pt(w-right, h-bottom)}
}

// MaterialPanel is a display-only snapshot of the active material.
type MaterialPanel struct {
	Preview            *image.RGBA // immutable after publication
	PreviewFailed      bool
	Name, Hex, Texture string
	RGB                [3]byte
	Emission           [3]float32
	Dirty, Typing      bool
}

const (
	MaterialWidth  = 336
	MaterialHex    = 162
	MaterialSlider = 214
	MaterialStride = 50
)

// Inspector rows below the transform, range, intensity and linear RGB.
const (
	LightTypeRow = 8 + iota
	LightShadowsRow
	LightInnerRow
	LightOuterRow
	LightRows
)

// InspectorLimit keeps the last field above the bottom splitter.
func (p *Editor) InspectorLimit() int {
	if p.Empty || !p.HasLight {
		return 0
	}
	_, _, b := p.Dock.Sizes(p.Width, p.Height)
	visible := max(1, (p.Height-b-NumberTop-5+NumberStride-EditorRow)/NumberStride)
	return max(0, LightRows-visible)
}

// TransformLabelWidth is the row label column before the X, Y and Z
// cells of the position, rotation and scale rows.
const TransformLabelWidth = 64

// TransformColumn is the axis under x in a transform row, or -1 over the
// label or outside the inspector.
func TransformColumn(width, right, x int) int {
	x0, x1 := width-right+16+TransformLabelWidth, width-16
	if x < x0 || x >= x1 {
		return -1
	}
	return min(2, (x-x0)*3/(x1-x0))
}

// TransformCell is one axis cell of the visible inspector row.
func TransformCell(width, right, row, col int) image.Rectangle {
	x0, x1 := width-right+16+TransformLabelWidth, width-16
	y := NumberTop + row*NumberStride
	return image.Rect(x0+col*(x1-x0)/3, y, x0+(col+1)*(x1-x0)/3-4, y+EditorRow)
}

type FieldLine struct {
	Label, Value string
	Swatch       [4]byte // straight sRGB and linear alpha
	HasSwatch    bool
	ReadOnly     bool
}
type FieldPanel struct {
	Title                  string
	Rows                   []FieldLine
	First, Selected, Total int
	Caret, Anchor          int // UTF-8 byte offsets within the edited value.
	CanScrub               bool
	Editing                bool
	Message, Doc           string
	// Preedit is the byte range of an input method composition within the
	// edited value, drawn underlined; empty when not composing. NoCaret
	// hides the caret when the input method shows none.
	Preedit [2]int
	NoCaret bool
}

const FieldTop = 64

func FieldBounds(width, height int) (image.Rectangle, int) {
	n := max(1, min(16, (height-180)/EditorRow))
	w, h := min(830, width), FieldTop+n*EditorRow+96
	x, y := (width-w)/2, max(0, (height-h)/2)
	return image.Rect(x, y, x+w, y+h), n
}

// EntityIcon is the primary component shown beside a hierarchy row.
type EntityIcon uint8

const (
	EntityNode EntityIcon = iota
	EntityMesh
	EntityLight
	EntityModel
)

// EditorControls shares the physical bounds between the shell and input.
// All rectangles exclude splitter hit zones. Empty means unavailable.
type EditorControls struct {
	Playtests                                     image.Rectangle
	FirstBlock, EmptyBlock, EmptyAssets           image.Rectangle
	Play, Palette, Fields, Light, Rooms, AddBlock image.Rectangle
	Undo, Redo, Space, Frame                      image.Rectangle
	Tools                                         [4]image.Rectangle // In the viewport toolbar.
	Tab, Info, Snap                               image.Rectangle    // Paint only: document tab, viewport pill and snap steps.
	Filter                                        image.Rectangle    // Hierarchy name filter.
	EmptyCard                                     image.Rectangle    // Paint only: the hierarchy's empty-state card.
	AgentBar, AgentPause                          image.Rectangle    // Over the viewport; the button is inside the bar.
}

// Controls lays out commands in the existing chrome, leaving all viewport
// pixels and numeric field hit targets intact.
func (p *Editor) Controls() EditorControls {
	var c EditorControls
	l, r, b := p.Dock.Sizes(p.Width, p.Height)
	x := p.Width - r
	start := MenuStart + len(p.Menu.Groups)*MenuTab + 8
	end := p.Width - 16
	if end-start >= 102 && !p.Playing {
		c.Play = image.Rect(end-102, 10, end, 44)
		end -= 114
	}
	if end-start >= 420 && !p.Playing {
		c.Redo = image.Rect(end-32, 11, end, 43)
		c.Undo = image.Rect(end-68, 11, end-36, 43)
		end -= 80
	}
	if !p.Playing && end-start >= 150 {
		c.Playtests = image.Rect(end-142, 10, end, 44)
		end -= 152
	} else if !p.Playing && end-start >= 80 {
		c.Playtests = image.Rect(end-78, 10, end, 44)
		end -= 84
	}
	// Centre the command search when it fits beside the menus, as most
	// editors do. Otherwise shrink it to the right, then to an icon.
	if w := min(420, 2*(p.Width/2-start-16), 2*(end-p.Width/2)); w >= 240 {
		c.Palette = image.Rect(p.Width/2-w/2, 10, p.Width/2+w/2, 44)
	} else if end-start >= 286 {
		c.Palette = image.Rect(end-200, 10, end, 44)
	} else if end-start >= 116 || p.Empty && end-start >= 36 {
		c.Palette = image.Rect(end-36, 10, end, 44)
	}
	view := p.Dock.Viewport(p.Width, p.Height)
	c.Tab = image.Rect(view.Min.X+8, EditorTop+6, view.Min.X+8+min(240, view.Dx()-16), EditorTop+ViewTabs)
	// The view pill sits in the viewport's top-left corner, hidden like
	// the compass when the view is cramped or the game is running.
	if !p.Playing && view.Dx() >= 450 && view.Dy() >= 320 {
		c.Info = image.Rect(view.Min.X+12, view.Min.Y+12, view.Min.X+12+min(300, view.Dx()/2), view.Min.Y+40)
	}
	if p.Playing {
		return c
	}
	c.AgentBar, c.AgentPause = p.agentBar()
	// Toolbar: tools on the left, then space and snap, Frame on the right.
	y0, y1 := EditorTop+ViewTabs+5, ViewTop-5
	tx := view.Min.X + 10
	for i := range c.Tools {
		c.Tools[i] = image.Rect(tx+i*34, y0, tx+i*34+32, y1)
	}
	tx += 4*34 + 10
	right := view.Max.X - 10
	if right-tx >= 106 {
		c.Space = image.Rect(tx, y0, tx+106, y1)
		tx += 116
	}
	if right-tx >= 104 {
		c.Frame = image.Rect(right-104, y0, right, y1)
		right -= 114
	}
	if right-tx >= 200 {
		c.Snap = image.Rect(tx, y0, tx+200, y1)
	}
	c.Rooms = image.Rect(l-44, EditorTop+13, l-12, EditorFirst-13)
	if p.Height-b > HierarchyFirst {
		c.Filter = image.Rect(12, EditorFirst+8, l-12, EditorFirst+36)
	}
	c.AddBlock = image.Rect(l-110, c.Rooms.Min.Y, l-50, c.Rooms.Max.Y)
	if l < 236 {
		c.AddBlock.Min.X = l - 82
	}
	if p.Empty {
		if h := p.Height - b - HierarchyFirst; p.RowCount == 0 && len(p.Rows) == 0 && h >= 212 && l >= 150 {
			top := HierarchyFirst + max(16, (h-196)/3)
			c.EmptyCard = image.Rect(12, top, l-12, top+196)
			y := top + 148
			mid := (c.EmptyCard.Min.X + c.EmptyCard.Max.X) / 2
			c.EmptyBlock = image.Rect(c.EmptyCard.Min.X+14, y, mid-4, y+32)
			c.EmptyAssets = image.Rect(mid+4, y, c.EmptyCard.Max.X-14, y+32)
		}
		if p.Height-b >= 410 {
			c.FirstBlock = image.Rect(x+16, 362, p.Width-16, 398)
		} else if p.Height-b >= 230 {
			c.FirstBlock = image.Rect(x+16, 191, p.Width-16, 227)
		}
		return c
	}
	c.Fields = image.Rect(p.Width-111, EditorTop+10, p.Width-14, EditorFirst-12)
	if r < 244 {
		c.Fields.Min.X = p.Width - 76
	}
	if !p.HasLight && NumberTop+3*NumberStride+42 < p.Height-b {
		y := NumberTop + 3*NumberStride + 7
		c.Light = image.Rect(x+16, y, p.Width-16, y+34)
	}
	return c
}

// VisibilityTarget is the eye icon's hit area for a visible row.
func (p *Editor) VisibilityTarget(index int) image.Rectangle {
	l, _, _ := p.Dock.Sizes(p.Width, p.Height)
	y := HierarchyFirst + index*EditorRow
	return image.Rect(l-38, y+2, l-8, y+EditorRow-2)
}

// Bounds centers a short picker around its actual contents. Long panels
// keep the stable page height and row offsets used by scrolling.
func (f *FieldPanel) Bounds(width, height int) image.Rectangle {
	b, n := FieldBounds(width, height)
	h := b.Dy() - (n-min(n, len(f.Rows)))*EditorRow
	y := max(0, (height-h)/2)
	return image.Rect(b.Min.X, y, b.Max.X, y+h)
}

// CubeFace is one visible face of the viewport's view cube, in overlay
// pixels. Face is 0..5 for +X, -X, +Y, -Y, +Z and -Z; Facing is how
// squarely it faces the camera, from 0 (edge-on) to 1.
type CubeFace struct {
	Face    int
	Corners [4][2]float32
	Facing  float32
}

// ViewCubeHalf is half the cube's edge in pixels before projection.
const ViewCubeHalf = 24

// ViewCubeCenter is the cube's centre in the viewport's top-right corner.
func ViewCubeCenter(view image.Rectangle) image.Point {
	return image.Pt(view.Max.X-54, view.Min.Y+58)
}

// ViewCube projects the cube with the camera's orientation (world axes in
// camera space) and returns the faces turned towards the camera, back to
// front. It is hidden like the compass: in Play or a cramped viewport.
func (p *Editor) ViewCube() []CubeFace {
	view := p.Dock.Viewport(p.Width, p.Height)
	o := p.Orientation
	if p.Playing || view.Dx() < 450 || view.Dy() < 320 || o == ([3][3]float32{}) {
		return nil
	}
	c := ViewCubeCenter(view)
	project := func(w [3]float32) [2]float32 {
		var x, y float32
		for i := range 3 {
			x += w[i] * o[i][0]
			y += w[i] * o[i][1]
		}
		return [2]float32{float32(c.X) + x*ViewCubeHalf, float32(c.Y) - y*ViewCubeHalf}
	}
	var faces []CubeFace
	for face := range 6 {
		axis, sign := face/2, float32(1-2*(face%2))
		facing := sign * o[axis][2]
		if facing <= .02 {
			continue
		}
		u, v := (axis+1)%3, (axis+2)%3
		f := CubeFace{Face: face, Facing: facing}
		for k, uv := range [4][2]float32{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}} {
			var w [3]float32
			w[axis], w[u], w[v] = sign, uv[0], uv[1]
			f.Corners[k] = project(w)
		}
		faces = append(faces, f)
	}
	for i := 1; i < len(faces); i++ {
		for j := i; j > 0 && faces[j].Facing < faces[j-1].Facing; j-- {
			faces[j], faces[j-1] = faces[j-1], faces[j]
		}
	}
	return faces
}

// ViewCubeHit is the front-most face under pt, or -1.
func (p *Editor) ViewCubeHit(pt image.Point) int {
	faces := p.ViewCube()
	for i := len(faces) - 1; i >= 0; i-- {
		if faces[i].Contains(float32(pt.X)+.5, float32(pt.Y)+.5) {
			return faces[i].Face
		}
	}
	return -1
}

// Contains tests a point against the convex projected face.
func (f CubeFace) Contains(x, y float32) bool {
	var pos, neg bool
	for k := range 4 {
		a, b := f.Corners[k], f.Corners[(k+1)%4]
		cross := (b[0]-a[0])*(y-a[1]) - (b[1]-a[1])*(x-a[0])
		pos = pos || cross > 0
		neg = neg || cross < 0
	}
	return !(pos && neg)
}

// CompassCenter is the world-axis compass beside the view cube.
func CompassCenter(view image.Rectangle) image.Point {
	return image.Pt(view.Max.X-156, view.Min.Y+58)
}

// CompassReach is the projected length of a unit axis in the compass.
const CompassReach = 34

// CompassHit maps a click on a compass axis tip to the view cube face it
// looks at (+X right, +Y top, +Z front), or -1. Tips foreshortened under
// the centre dot are not targets; the nearer of two overlapping tips wins.
func (p *Editor) CompassHit(pt image.Point) int {
	if p.ViewCube() == nil {
		return -1
	}
	c := CompassCenter(p.Dock.Viewport(p.Width, p.Height))
	best, depth := -1, float32(-2)
	for i, v := range p.Orientation {
		tip := c.Add(image.Pt(int(v[0]*CompassReach), int(-v[1]*CompassReach)))
		if v[0]*v[0]+v[1]*v[1] < .1 || !pt.In(image.Rect(-10, -10, 11, 11).Add(tip)) {
			continue
		}
		if v[2] > depth {
			best, depth = 2*i, v[2]
		}
	}
	return best
}
