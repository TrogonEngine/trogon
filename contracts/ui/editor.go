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
	Dirty                      bool
	Revision                   uint64
}

const (
	EditorLeft   = 238
	EditorRight  = 258
	EditorTop    = 54
	NumberTop    = 196
	NumberStride = 47
	EditorRow    = 32
	EditorFirst  = 108
	EditorBottom = 100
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
	MenuTab   = 92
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
	return image.Rectangle{Min: image.Pt(left, EditorTop), Max: image.Pt(w-right, h-bottom)}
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
	if !p.HasLight {
		return 0
	}
	_, _, b := p.Dock.Sizes(p.Width, p.Height)
	visible := max(1, (p.Height-b-NumberTop-5+NumberStride-EditorRow)/NumberStride)
	return max(0, LightRows-visible)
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
	Play, Palette, Fields, Light, Rooms image.Rectangle
	Tools                               [4]image.Rectangle
	Document                            image.Rectangle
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
	if end-start >= 286 {
		c.Palette = image.Rect(end-200, 10, end, 44)
		end -= 214
	} else if end-start >= 116 {
		c.Palette = image.Rect(end-36, 10, end, 44)
		end -= 48
	}
	if end > start+56 {
		c.Document = image.Rect(start, 10, end, 44)
	}
	if p.Playing {
		return c
	}
	c.Rooms = image.Rect(l-49, EditorTop+11, l-12, EditorFirst-11)
	c.Fields = image.Rect(p.Width-111, EditorTop+10, p.Width-14, EditorFirst-12)
	if r < 244 {
		c.Fields.Min.X = p.Width - 76
	}
	if !p.HasLight && NumberTop+3*NumberStride+42 < p.Height-b {
		y := NumberTop + 3*NumberStride + 7
		c.Light = image.Rect(x+16, y, p.Width-16, y+34)
	}
	if !p.HasLight && !c.Light.Empty() && c.Light.Max.Y+102 < p.Height-b {
		y := c.Light.Max.Y + 50
		for i := range c.Tools {
			c.Tools[i] = image.Rect(x+16+(r-32)*i/4, y, x+16+(r-32)*(i+1)/4-3, y+34)
		}
	}
	return c
}

// VisibilityTarget is the eye icon's hit area for a visible row.
func (p *Editor) VisibilityTarget(index int) image.Rectangle {
	l, _, _ := p.Dock.Sizes(p.Width, p.Height)
	y := EditorFirst + index*EditorRow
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
