package screen

import (
	"image"
	"image/draw"
	_ "image/jpeg" // pictures of an Image
	_ "image/png"
	"path"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/core/checkbox"
	"github.com/trogonengine/trogon/presentation/ui/core/dropdown"
	"github.com/trogonengine/trogon/presentation/ui/core/progressbar"
	"github.com/trogonengine/trogon/presentation/ui/core/radio"
	"github.com/trogonengine/trogon/presentation/ui/core/scrollview"
	"github.com/trogonengine/trogon/presentation/ui/core/slider"
	"github.com/trogonengine/trogon/presentation/ui/core/textfield"
	"github.com/trogonengine/trogon/presentation/ui/drawing/icon"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx/looks"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

var (
	directions = []string{"vertical", "horizontal"} //nolint:goconst // a table
	aligns     = []string{wordStart, wordCenter, wordEnd, "stretch"}
	justifies  = []string{wordStart, wordCenter, wordEnd, "between", "around", "evenly"}
	enabled    = Prop{Name: "enabled", Kind: KindBool, Live: true, Doc: "Whether the user can use it."}
	//nolint:goconst // a table
	textProps = []Prop{
		{Name: "text", Kind: KindText, Live: true, Doc: "The text."},
		{Name: "textKey", Kind: KindKey, Doc: "Key of the text in the user's language, instead of text."},
		{Name: "format", Kind: KindText, Doc: `Text around the value, which takes the place of {}, such as "{} gold".`},
		{Name: "decimals", Kind: KindNumber, Doc: "Digits after the point if text is a number. The default is as many as it has."},
	}
	antialias = Prop{Name: "antialias", Kind: KindChoice, Choices: []string{"normal", "high", "off"},
		Doc: "How smooth the edges of the letters and their effects are. The default is what the program says, or else normal."}
	//nolint:goconst // a table
	boxProps = []Prop{
		{Name: "style", Kind: KindBoxStyle, Doc: "A container style of the look, such as panel."},
		{Name: "gap", Kind: KindNumber, Doc: "Space between the children."},
		{Name: "background", Kind: KindColor, Doc: "Fill color."},
		{Name: "radius", Kind: KindNumber, Doc: "Radius of the corners."},
		{Name: "border", Kind: KindNumber, Doc: "Width of the border."},
		{Name: "borderColor", Kind: KindColor, Doc: "Color of the border."},
		{Name: "shadow", Kind: KindNumber, Doc: "Height above the background, from 0 to 5."},
	}
	lineProps = []Prop{
		{Name: "direction", Kind: KindChoice, Choices: directions, Doc: "Where the next child stands: vertical is below, as in a Column, and horizontal beside, as in a Row."}, //nolint:goconst // a table
		{Name: "align", Kind: KindChoice, Choices: aligns, Doc: "Where children stand across the direction. stretch makes them as large as the largest."},
		{Name: "justify", Kind: KindChoice, Choices: justifies, Doc: "Where children stand along the direction, or how the space that is left is shared out."},
	}
)

func props(groups ...[]Prop) []Prop {
	var all []Prop
	for _, g := range groups {
		all = append(all, g...)
	}
	return all
}

// NewLibrary returns a library with the widgets of this toolkit.
//
//nolint:funlen,goconst,maintidx // a table
func NewLibrary() *Library {
	l := &Library{types: map[string]*Type{}}
	for _, t := range []*Type{
		{Name: "Column", Group: "Layout", Example: `Column { padding: 8; gap: 8 }`, Doc: "Children below each other.", Children: ManyChildren, Props: props(boxProps, lineProps),
			New: func(a *Args) widget.Widget { return line(a, primitives.VBox(a.Children...)) }},
		{Name: "Row", Group: "Layout", Example: `Row { padding: 8; gap: 8; align: center }`, Doc: "Children next to each other.", Children: ManyChildren,
			Props: props(boxProps, lineProps, []Prop{{Name: "wrap", Kind: KindBool, Doc: "Whether children that do not fit go on a new line."}}),
			New: func(a *Args) widget.Widget {
				return line(a, primitives.HBox(a.Children...)).Wrap(a.Bool("wrap", false))
			}},
		{Name: "Reading", Group: "Layout", Example: `Reading { direction: rightToLeft; Row { gap: 8 } }`, Children: OneChild,
			Doc:   "Lays its child out in a direction. Right to left mirrors it, as for Arabic or Hebrew: the first child of a row is at the right, and so are start alignment and the left padding. Left to right keeps a part of a mirrored screen as it is.",
			Props: []Prop{{Name: "direction", Kind: KindChoice, Choices: []string{"auto", "leftToRight", "rightToLeft"}, Doc: "The default, auto, is that of the screen."}},
			New: func(a *Args) widget.Widget {
				return primitives.DirectionScope(choice[widget.ReadingDirection](a, "direction"), a.Children[0])
			}},
		{Name: "Stack", Group: "Layout", Example: `Stack { width: 200; height: 120 }`, Doc: "Children over each other, the last one on top. Each stands at its anchor.", Children: ManyChildren, Props: boxProps,
			New: func(a *Args) widget.Widget { return box(a, primitives.Stack(a.Children...)) }},
		{Name: "GlassPane", Group: "Layout", Example: `GlassPane { padding: 16; radius: 24; blur: 4 }`, Children: ManyChildren, Props: props(glassProps, boxProps), New: newGlass,
			Doc: "A Stack on a pane of glass, which blurs and bends what is behind the window. Where a program cannot show that, it has its background."},
		{Name: "Circle", Group: "Layout", Example: `Circle { gap: 8 }`, Doc: "Children around a circle, clockwise from the top.", Children: ManyChildren, Props: props(circleProps, boxProps),
			New: func(a *Args) widget.Widget {
				return circle(a, box(a, primitives.Box(a.Children...).SetDirection(primitives.DirectionCircle)))
			}},
		{Name: "Hud", Group: "Layout", Example: `Hud { gap: 8 }`, hud: true, Children: ManyChildren, Props: boxProps, New: newHud,
			Doc: "The parts of a HUD, each at its anchor. Those at the same one stand in a column, the first one next to the edge, unless they have an x or a y. The user can arrange those with an id."},
		autoGridType(), wrapType(), relativeType(),
		gridType(),
		{Name: "ListView", Group: "Lists", Example: `ListView { width: 280; height: 160; items: ["Forest", "Harbor", "Summit", "Valley", "Grotto"]; selected: 0 }`, Doc: "Scrollable list of selectable text rows. Renders visible items only.",
			Props: listViewProps(), New: newListView},
		{Name: "GridView", Group: "Lists", Example: `GridView { width: 318; height: 130; items: ["Apple", "Pear", "Berry", "Melon", "Plum", "Peach"]; selected: 0 }`, Doc: "Scrollable inventory list of selectable tiles. The column count follows the available width.",
			Props: gridViewProps(), New: newGridView},
		{Name: "List", Group: "Lists", Example: `List { items: app.items; gap: 8; Text { text: item.name } }`, Doc: "Makes the widget inside it for each item of the program.", Children: OneChild, rows: true,
			Props: props([]Prop{
				{Name: "items", Kind: KindItems, Live: true, Doc: "The items. In the widget inside, item.name is a value of one."},
				{Name: "direction", Kind: KindChoice, Choices: []string{"vertical", "horizontal", "circle"}, Doc: "The default is vertical."},
				{Name: "columns", Kind: KindNumber, Doc: "Number of columns, or the limit when minCellWidth is set."},
				{Name: "minCellWidth", Kind: KindNumber, Doc: "Use an adaptive grid for vertical lists, with this minimum column width."},
			}, circleProps, boxProps, lineProps[1:2]), New: newList},
		{Name: safeAreaName, Group: "Layout", Example: `SafeArea { Column { gap: 8 } }`, Doc: "Keeps its child away from the edges, where a TV may cut the picture off.", Children: OneChild, fills: true,
			Props: []Prop{{Name: "margin", Kind: KindNumber, Doc: "The part of the width and the height that stays free at each edge. The default is 0.05."}},
			New: func(a *Args) widget.Widget {
				m := a.Number("margin", .05)
				if m < 0 || m > .5 {
					a.Failf("margin", "margin must be from 0 to 0.5")
				}
				s := &safeArea{BoxWidget: primitives.Stack(a.Children...), margin: m}
				s.SetSelf(s)
				return s
			}},
		{Name: "Scroll", Group: "Layout", Example: `Scroll { height: 160; Column { gap: 8 } }`, Doc: "One child that can be larger than the space there is.", Children: OneChild,
			Props: []Prop{{Name: "direction", Kind: KindChoice, Choices: []string{"vertical", "horizontal", "both"}, Doc: "The default is vertical."}},
			New: func(a *Args) widget.Widget {
				o := []scrollview.Option{scrollview.DirectionOpt(choice[scrollview.ScrollDirection](a, "direction"))}
				if p := a.Look().ScrollView; p != nil {
					o = append(o, scrollview.PainterOpt(p))
				}
				return scrollview.New(a.Children[0], o...)
			}},
		{Name: "Spacer", Group: "Layout", Doc: "Takes the space that is left and pushes its neighbors apart. With a width or height it is a gap of that size.",
			New: func(a *Args) widget.Widget {
				if a.Has("width") || a.Has("height") {
					return primitives.Box()
				}
				return primitives.Spacer()
			}},
		{Name: "Divider", Group: "Layout", Doc: "A thin line across its container.",
			Props: []Prop{{Name: "color", Kind: KindColor}, {Name: "vertical", Kind: KindBool, Doc: "For a Row."}},
			New: func(a *Args) widget.Widget {
				c, ok := a.Color("color")
				if !ok {
					c = a.Look().Colors["divider"]
				}
				b := primitives.Box().Background(c)
				if a.Bool("vertical", false) {
					return primitives.Sized(b.Width(1), primitives.Fixed(1), primitives.Fill())
				}
				return primitives.Sized(b.Height(1), primitives.Fill(), primitives.Fixed(1))
			}},
		{Name: "Text", Group: "Text and media", Example: `Text { text: "Text" }`, Doc: "Text, or a value of the program. It wraps where its width ends. Effects stand inside it.", Children: EffectChildren,
			Props: props(textProps, []Prop{
				{Name: "style", Kind: KindTextStyle, Doc: "A text style of the look, such as title."},
				{Name: "size", Kind: KindNumber, Doc: "Font size."},
				{Name: "minSize", Kind: KindNumber, Doc: "How small the font may get before the text is cut off or a word is split. Without it the size stays."},
				{Name: "color", Kind: KindColor, Doc: "Text color."},
				{Name: "bold", Kind: KindBool}, {Name: "italic", Kind: KindBool},
				{Name: "weight", Kind: KindNumber, Doc: "How heavy the letters are, from 100 (thin) to 900 (black): 400 is regular and 700 bold. It wins over bold."},
				{Name: "font", Kind: KindText, Doc: "Font family: one the program registered, such as a game's own font."},
				{Name: "align", Kind: KindChoice, Choices: []string{"left", "center", "right", wordStart, wordEnd},
					Doc: "Where lines stand in the widget's width. start and end follow the direction of the text, so start is the right edge for Arabic or Hebrew. The default is start."},
				{Name: "lineHeight", Kind: KindNumber, Doc: "Line height as a multiple of the font size."},
				{Name: "maxLines", Kind: KindNumber, Doc: "The most lines to show. 1 turns wrapping off."},
				{Name: "wrap", Kind: KindBool, Doc: "Whether lines wider than the widget go on to the next line. The default is true. Without it, lines break only where the text does, and those too wide are cut off."},
				{Name: "ellipsis", Kind: KindBool, Doc: "Whether text that is cut off ends in three dots."},
				antialias,
			}), New: newText},
		{Name: "Button", Group: "Controls", Example: `Button { text: "Button" }`, Doc: "Runs an action. Effects inside it are those of its text.", Children: EffectChildren, Props: props(textProps, []Prop{
			{Name: "action", Kind: KindAction, Doc: "What it does."},
			{Name: "variant", Kind: KindChoice, Choices: []string{"filled", "outlined", "text", "tonal"}, Doc: "How much it stands out. The default is filled."},
			{Name: "size", Kind: KindChoice, Choices: []string{"small", "medium", "large"}, Doc: "The default is medium."},
			antialias, enabled,
		}), New: newButton},
		{Name: "Icon", Group: "Text and media", Example: `Icon { name: "gear" }`, Doc: "One of the built-in icons.", Props: []Prop{
			{Name: "name", Kind: KindText, Doc: `Name of the icon, such as "play" or "settings".`},
			{Name: "size", Kind: KindNumber, Doc: "The default is 24."},
			{Name: "color", Kind: KindColor, Live: true},
			{Name: wordMirror, Kind: KindBool, Doc: "Whether it is flipped in a right-to-left layout. The default is true for icons that point the way text reads, such as arrow_back and chevron_right."},
		}, New: newIcon},
		{Name: "Image", Group: "Text and media", Doc: "A picture in a PNG or JPEG file.", Props: []Prop{
			{Name: "source", Kind: KindText, Live: true, Doc: "The file, from the folder of the screen file."},
			{Name: "fit", Kind: KindChoice, Choices: []string{"contain", "cover", "fill", "none"}, Doc: "How it fits the widget. The default is contain."},
			{Name: "radius", Kind: KindNumber, Doc: "Radius of the corners."},
			{Name: "ink", Kind: KindColor, Doc: "Color for a picture in one white, gray or black, such as an icon. Others stay as they are."},
			{Name: "alt", Kind: KindText, Doc: "Description for people who cannot see it."},
		}, New: newImage},
		{Name: "Slider", Group: "Values", Example: `Slider { value: 0.5 }`, Doc: "Changes a number by dragging.", Props: []Prop{
			{Name: "value", Kind: KindNumber, Live: true, Doc: "The number."},
			{Name: "min", Kind: KindNumber, Doc: "The default is 0."}, {Name: "max", Kind: KindNumber, Doc: "The default is 1."},
			{Name: "step", Kind: KindNumber, Doc: "Distance between the values it stops at."},
			{Name: "onChange", Kind: KindAction, Doc: "Runs after a change."}, enabled,
		}, New: newSlider},
		{Name: "Checkbox", Group: "Controls", Example: `Checkbox { text: "Option" }`, Doc: "Turns something on and off.", Props: props(textProps[:2], []Prop{
			{Name: "checked", Kind: KindBool, Live: true, Doc: "Whether it is on."},
			{Name: "onChange", Kind: KindAction, Doc: "Runs after a change."}, enabled,
		}), New: newCheckbox},
		{Name: "TextField", Group: "Controls", Example: `TextField { placeholder: "Type here" }`, Doc: "A line of text the user can edit.", Props: []Prop{
			{Name: "value", Kind: KindText, Live: true, Doc: "The text."},
			{Name: "placeholder", Kind: KindText, Doc: "Shown while it is empty."},
			{Name: "kind", Kind: KindChoice, Choices: []string{"text", "password", "number", "email"}, Doc: "The default is text."},
			{Name: "maxLength", Kind: KindNumber, Doc: "The most characters."},
			{Name: "onSubmit", Kind: KindAction, Doc: "Runs on Enter."}, enabled,
		}, New: newTextField},
		{Name: "Dropdown", Group: "Controls", Example: `Dropdown { items: ["One", "Two"]; selected: 0 }`, Doc: "Chooses one of several items from a menu.", Props: []Prop{
			{Name: "items", Kind: KindTexts, Live: true, Doc: "The items."},
			{Name: "selected", Kind: KindNumber, Live: true, Doc: "Position of the chosen item, from 0."},
			{Name: "placeholder", Kind: KindText, Doc: "Shown while nothing is chosen."},
			{Name: "searchable", Kind: KindBool, Doc: "Whether the menu has a field to search in."},
			{Name: "onChange", Kind: KindAction, Doc: "Runs after a change."}, enabled,
		}, New: newDropdown},
		{Name: "Radio", Group: "Controls", Example: `Radio { items: ["One", "Two"]; selected: "One" }`, Doc: "Chooses one of several items that are all visible.", Props: []Prop{
			{Name: "items", Kind: KindTexts, Live: true, Doc: "The items."},
			{Name: "selected", Kind: KindText, Live: true, Doc: "The chosen item."},
			{Name: "direction", Kind: KindChoice, Choices: []string{"vertical", "horizontal"}, Doc: "The default is vertical."},
			{Name: "columns", Kind: KindNumber, Doc: "Number of columns, if it is vertical. The default is 1."},
			{Name: "onChange", Kind: KindAction, Doc: "Runs after a change."}, enabled,
		}, New: newRadio},
		{Name: "ProgressBar", Group: "Values", Example: `ProgressBar { value: 0.5 }`, Doc: "Shows how much of something is done.", Props: []Prop{
			{Name: "value", Kind: KindNumber, Live: true, Doc: "From 0 to 1."},
			{Name: "label", Kind: KindBool, Doc: "Whether it shows the percentage."},
			{Name: "radius", Kind: KindNumber, Doc: "Radius of the corners."},
		}, New: newProgressBar},
		{Name: "Gauge", Group: "Values", Example: `Gauge { value: 0.5; shape: circle }`, Doc: "Shows a value such as the health as a bar, a circle or an arc. The width and the height are those of its shape, unless they are set.", Props: []Prop{
			{Name: "value", Kind: KindNumber, Live: true, Doc: "From 0 to 1."},
			{Name: "shape", Kind: KindChoice, Choices: []string{"bar", "circle", "arc", "column"}, Doc: "The default is bar. An arc is open at the bottom, and a column is a bar that stands."},
			{Name: "length", Kind: KindNumber, Doc: "How long a bar or a column is. The default is 220."},
			{Name: "diameter", Kind: KindNumber, Doc: "How large a circle or an arc is. The default is 72."},
			{Name: "thickness", Kind: KindNumber, Doc: "How thick a bar, or the line of a circle, is. The default is 12."},
			{Name: "segments", Kind: KindNumber, Doc: "Number of equal parts, with gaps. The default is 1."},
			{Name: "color", Kind: KindColor, Live: true, Doc: "Color of the value."}, {Name: "track", Kind: KindColor, Doc: "Color of the rest."},
			{Name: "low", Kind: KindNumber, Doc: "Up to this value it has the lowColor. The default is 0, which is never."},
			{Name: "lowColor", Kind: KindColor, Doc: "The default is the color error."},
			{Name: "label", Kind: KindText, Doc: "What it is, for people who cannot see it."},
		}, New: newGauge},
		{Name: "Shape", Group: "Values", Example: `Shape { path: "M50 5 L95 95 H5 Z"; viewBox: [100, 100] }`, Doc: "A drawing of your own in one color, such as the frame of a gauge or a needle. Put several into a Stack for a picture. The width and the height are those of the viewBox, unless they are set.", Props: []Prop{
			{Name: "path", Kind: KindText, Doc: "What it draws, as the attribute d of a path in an SVG file."},
			{Name: "viewBox", Kind: KindNumbers, Doc: "Width and height of the space that the numbers in the path are for. The default is [100, 100]."},
			{Name: "color", Kind: KindColor, Live: true, Doc: "The default is the color onSurface."},
			{Name: "line", Kind: KindNumber, Doc: "Width of a line along the path. Without it the path is filled."},
			{Name: "flat", Kind: KindBool, Doc: "Whether the ends and corners of the line are sharp instead of round."},
			{Name: "value", Kind: KindNumber, Live: true, Doc: "How much of it shows, from 0 to 1, such as the health. The default is 1."},
			{Name: "from", Kind: KindChoice, Choices: []string{"start", "left", "right", "top", "bottom"}, Doc: "Where the part that shows begins. The default is start, the beginning of the path, for a line, and left for what is filled."},
			{Name: "low", Kind: KindNumber, Doc: "Up to this value it has the lowColor. The default is 0, which is never."},
			{Name: "lowColor", Kind: KindColor, Doc: "The default is the color error."},
			{Name: "turn", Kind: KindNumber, Live: true, Doc: "Degrees clockwise around its middle, such as where the player looks."},
			{Name: "label", Kind: KindText, Doc: "What it is, for people who cannot see it."},
		}, Size: shapeSize, Draw: drawShape},
		{Name: "Crosshair", Group: "Values", Example: `Crosshair { anchor: center }`, Doc: "Shows where the player aims.", Props: []Prop{
			{Name: "shape", Kind: KindChoice, Choices: []string{"cross", "crossDot", "dot", "circle", "circleDot", "tee"}, Doc: "The default is cross."},
			{Name: "color", Kind: KindColor, Live: true, Doc: "The default is white."},
			{Name: "spread", Kind: KindNumber, Live: true, Doc: "How far it is open, in points. The default is 0."},
			{Name: "length", Kind: KindNumber, Doc: "How long the lines are. The default is 8."},
			{Name: "gap", Kind: KindNumber, Doc: "Distance of the lines or the circle from the center. The default is 5."},
			{Name: "thickness", Kind: KindNumber, Doc: "Width of the lines. The default is 2."},
			{Name: "outline", Kind: KindNumber, Doc: "Width of the dark edge. The default is 1."},
		}, New: newCrosshair},
	} {
		l.Register(*t)
	}
	for _, t := range effectTypes() {
		l.Register(*t)
	}
	for _, k := range looks.All() { //nolint:gocritic // a copy is what it keeps
		l.RegisterLook(k)
	}
	return l
}

// box applies the properties of containers. They hug their content: a
// filling child does not make them larger than the others do.
func box(a *Args, b *primitives.BoxWidget) *primitives.BoxWidget {
	s := a.Look().Box[a.String("style")]
	background, borderColor := s.Background, s.BorderColor
	if c, ok := a.Color("background"); ok {
		background, s.Glass, s.Paint = c, nil, nil
	}
	if c, ok := a.Color("borderColor"); ok {
		borderColor = c
	} else if borderColor.IsTransparent() {
		borderColor = a.Look().Colors["outline"]
	}
	a.padded = true
	pad := a.Sides("padding", s.Padding)
	return b.Hug(true).Glass(s.Glass).Paint(s.Paint).Background(background).Rounded(a.Number("radius", s.Radius)).
		PaddingLeft(pad.Left).PaddingTop(pad.Top).PaddingRight(pad.Right).PaddingBottom(pad.Bottom).
		Gap(a.Number("gap", s.Gap)).BorderStyle(a.Number("border", s.BorderWidth), borderColor).
		ShadowLevel(int(a.Number("shadow", float32(s.Shadow))))
}

func gridType() *Type {
	return &Type{Name: "Grid", Group: "Layout", Example: `Grid { columns: 3; padding: 8; gap: 8 }`, Doc: "Children in equal columns, row by row.", Children: ManyChildren,
		Props: props(boxProps, lineProps[1:2], []Prop{{Name: "columns", Kind: KindNumber, Doc: "Number of columns. The default is 2."}}),
		New: func(a *Args) widget.Widget {
			n := a.Number("columns", 2)
			if n < 1 || n != float32(int(n)) {
				a.Failf("columns", "columns must be a whole number from 1")
			}
			return align(a, box(a, primitives.Grid(int(n), a.Children...)))
		}}
}

func autoGridType() *Type {
	return &Type{Name: "AutoGrid", Group: autoLayoutGroup, Example: `AutoGrid { width: fill; minCellWidth: 144; gap: 12 }`,
		Doc: "Fits equal columns to the available width and flows remaining children to new rows.", Children: ManyChildren,
		Props: props([]Prop{
			{Name: "minCellWidth", Kind: KindNumber, Doc: "Preferred minimum width of each column in points. The default is 144."},
			{Name: "maxColumns", Kind: KindNumber, Doc: "Limit the number of columns. Leave empty for no limit."},
		}, lineProps[1:2], boxProps), New: newAutoGrid}
}

func wrapType() *Type {
	return &Type{Name: "Wrap", Group: autoLayoutGroup, Example: `Wrap { width: fill; gap: 8 }`,
		Doc: "Keeps each child's own width and starts a new line when it runs out of space.", Children: ManyChildren,
		Props: props(lineProps[1:], boxProps), New: func(a *Args) widget.Widget {
			return line(a, primitives.HBox(a.Children...)).Wrap(true)
		}}
}

func cellWidth(a *Args) float32 {
	width := a.Number("minCellWidth", 144)
	if width < 1 {
		a.Failf("minCellWidth", "minCellWidth must be at least 1")
	}
	return width
}

func newAutoGrid(a *Args) widget.Widget {
	grid := primitives.AutoGrid(cellWidth(a), a.Children...)
	if a.Has("maxColumns") {
		n := a.Number("maxColumns", 0)
		if n < 1 || n != float32(int(n)) {
			a.Failf("maxColumns", "maxColumns must be a positive whole number")
		}
		grid.Columns(int(n))
	}
	return align(a, box(a, grid))
}

func align(a *Args, b *primitives.BoxWidget) *primitives.BoxWidget {
	if a.Has("align") {
		b.CrossAlign(primitives.CrossAxisAlignment(a.Choice("align", 0)))
	}
	return b
}

func line(a *Args, b *primitives.BoxWidget) *primitives.BoxWidget {
	if a.Has("direction") {
		b.SetDirection([]primitives.Direction{primitives.DirectionVertical, primitives.DirectionHorizontal}[a.Choice("direction", 0)])
	}
	return align(a, box(a, b)).MainAlign(primitives.MainAxisAlignment(a.Choice("justify", 0)))
}

// label returns the text of a widget with the textProps.
func label(a *Args) state.ReadonlySignal[string] {
	s := a.Text("text", "textKey", int(a.Number("decimals", -1)))
	if !a.Has("format") {
		return s
	}
	format := a.String("format")
	if !strings.Contains(format, "{}") {
		a.Failf("format", "format needs {} where the value goes")
	}
	return mapSignal(s, func(v string) string { return strings.ReplaceAll(format, "{}", v) })
}

const bodyStyle = "body"

func newText(a *Args) widget.Widget {
	t := primitives.Text("").ContentSignal(label(a))
	s := a.Look().Text[bodyStyle]
	if a.Has("style") {
		s = a.Look().Text[a.String("style")]
	}
	if size := a.Number("size", s.Size); size > 0 {
		t.FontSize(size)
	}
	t.MinFontSize(a.Number("minSize", 0))
	if h := a.Number("lineHeight", s.LineHeight); h > 0 {
		t.LineHeight(h)
	}
	if a.Bool("bold", s.Bold) {
		t.Bold()
	}
	if a.Bool("italic", s.Italic) {
		t.Italic()
	}
	if a.Has("weight") {
		w := a.Number("weight", 0)
		if w < 1 || w > 1000 {
			a.Failf("weight", "weight is from 1 to 1000, such as 400 for regular and 700 for bold")
		}
		t.Weight(int(w))
	}
	if !a.Bool("wrap", true) {
		t.Wrap(false)
	}
	if sh := a.Shaper(); sh != nil {
		t.Shaper(sh)
	}
	if c, ok := a.Color("color"); ok {
		t.Color(c)
	} else if !s.Color.IsTransparent() {
		t.Color(s.Color)
	}
	if font := a.String("font"); font != "" {
		t.FontFamily(font)
	} else if s.Font != "" {
		t.FontFamily(s.Font)
	}
	if a.Bool("ellipsis", false) {
		t.Ellipsis()
	}
	if fx := a.Effects(func() float32 { return t.FittedFontSize() }); fx != nil {
		t.EffectsSignal(fx)
	}
	if a.Has("antialias") {
		t.Antialias(choice[textfx.Antialias](a, "antialias"))
	}
	align := widget.TextAlignStart
	if a.Has("align") {
		align = []widget.TextAlign{widget.TextAlignLeft, widget.TextAlignCenter, widget.TextAlignRight, widget.TextAlignStart, widget.TextAlignEnd}[a.Choice("align", 0)]
	}
	return t.Align(align).MaxLines(int(a.Number("maxLines", 0)))
}

// disabled returns the opposite of the enabled property, or nil.
func disabled(a *Args) func() bool {
	if !a.Has("enabled") {
		return nil
	}
	s := a.LiveBool("enabled", true)
	return func() bool { return !s.Get() }
}

func newButton(a *Args) widget.Widget {
	size := []button.Size{button.Small, button.Medium, button.Large}[a.Choice("size", 1)]
	o := []button.Option{button.TextReadonlySignal(label(a)), button.VariantOpt(choice[button.Variant](a, "variant")), button.SizeOpt(size)}
	if do := a.Action("action"); do != nil {
		o = append(o, button.OnClick(do))
	}
	metrics, ok := a.Look().Button.(button.LayoutMetrics)
	if !ok {
		metrics = button.DefaultPainter{}
	}
	if fx := a.Effects(func() float32 { return metrics.ButtonFontSize(size) }); fx != nil {
		o = append(o, button.EffectsReadonlySignal(fx))
	}
	if a.Has("antialias") {
		o = append(o, button.Antialias(choice[textfx.Antialias](a, "antialias")))
	}
	if a.Has("enabled") {
		o = append(o, button.DisabledReadonlySignal(mapSignal(a.LiveBool("enabled", true), func(v bool) bool { return !v })))
	}
	if p := a.Look().Button; p != nil {
		o = append(o, button.PainterOpt(p))
	}
	return button.New(o...)
}

func newIcon(a *Args) widget.Widget {
	name := a.String("name")
	data, ok := icon.DefaultRegistry().Get(name)
	if !ok {
		a.Failf("name", "there is no icon %q%s", name, near(name, icon.DefaultRegistry().Names()))
	}
	c, ok := a.LiveColor("color")
	if !ok {
		c = state.NewSignal(a.Look().Colors["onSurface"])
	}
	return icon.NewIcon(data, icon.Size(a.Number("size", 24)), icon.ColorSignal(c), icon.MirrorInRTL(a.Bool(wordMirror, icon.PointsAlongText(name))))
}

func newImage(a *Args) widget.Widget {
	load := func(source string) (primitives.ImageSource, error) {
		img, err := readImage(a, path.Join(path.Dir(a.b.name), source))
		if err != nil {
			return nil, err
		}
		if c, ok := a.Color("ink"); ok {
			return img.inked(c), nil
		}
		return img, nil
	}
	show := func(src primitives.ImageSource) *primitives.ImageWidget {
		w := primitives.Image(src).Rounded(a.Number("radius", 0)).Alt(a.String("alt"))
		return w.Fit([]primitives.ImageFit{primitives.ImageFitContain, primitives.ImageFitCover, primitives.ImageFitFill, primitives.ImageFitNone}[a.Choice("fit", 0)])
	}
	source := a.LiveText("source", -1)
	_, live := a.data("source")
	given := a.values["source"]
	if given.Kind == String && given.Text == "" && given.in != a.in {
		return primitives.Box() // a form that was given no picture
	}
	if a.Files() == nil || source.Get() == "" && !live {
		a.Failf("source", "an Image needs a source")
		return show(nil)
	}
	if a.named("source") {
		return show(nil)
	}
	if !live {
		src, err := load(source.Get())
		if err != nil {
			a.Failf("source", "cannot show %s: %v", source.Get(), err)
		}
		return show(src)
	}
	// An empty name, or one without a file, shows nothing.
	return follow(primitives.Stack(), source, func(name string) []widget.Widget {
		if name == "" {
			return nil
		}
		src, _ := load(name)
		// It is as large as the widget, where that has a size.
		var w, h primitives.Extent
		if a.Has("width") {
			w = primitives.Fill()
		}
		if a.Has("height") {
			h = primitives.Fill()
		}
		return []widget.Widget{primitives.Sized(show(src), w, h)}
	})
}

// inked returns a picture in another color if it has only one, and that is
// white, gray or black. It returns others as they are.
func inked(img image.Image, ink widget.Color) image.Image {
	const (
		faint  = 64 // such as the edges of lines, which have rounded colors
		apart  = 24 // how far colors are apart that count as one
		gray   = 48 // how far red, green and blue are apart in a gray
		opaque = 255
	)
	b := img.Bounds()
	out := image.NewNRGBA(b)
	draw.Draw(out, b, img, b.Min, draw.Src)
	low, high, solid := [3]uint8{opaque, opaque, opaque}, [3]uint8{}, true
	for i := 0; i < len(out.Pix); i += 4 {
		p := out.Pix[i : i+4 : i+4]
		solid = solid && p[3] == opaque
		if p[3] < faint {
			continue
		}
		for c := range low {
			low[c], high[c] = min(low[c], p[c]), max(high[c], p[c])
		}
		if max(p[0], p[1], p[2])-min(p[0], p[1], p[2]) > gray {
			return img
		}
	}
	for c := range low {
		if high[c] < low[c] || high[c]-low[c] > apart {
			return img
		}
	}
	if solid { // it has no shape
		return img
	}
	part := func(v float32) uint8 { return uint8(opaque*min(max(v, 0), 1) + .5) }
	for i := 0; i < len(out.Pix); i += 4 {
		out.Pix[i], out.Pix[i+1], out.Pix[i+2] = part(ink.R), part(ink.G), part(ink.B)
	}
	return out
}

func readImage(a *Args, name string) (*loadedPicture, error) {
	a.b.view.files = append(a.b.view.files, name)
	return loadPicture(a.Files(), name)
}

// set returns a signal that can be set: the program's, or one that only
// the widget uses.
func set[T any](a *Args, prop string, s state.ReadonlySignal[T]) state.Signal[T] {
	if w, ok := s.(state.Signal[T]); ok {
		return w
	}
	if _, ok := a.data(prop); ok {
		a.Failf(prop, "%s cannot be changed, and %s would change it", a.values[prop].Text, prop)
	}
	return state.NewSignal(s.Get())
}

func float32Signal(s state.Signal[float64]) state.Signal[float32] {
	to := func(v float64) float32 { return float32(v) }
	// Rounded to what a float32 can tell, so that 0.8 does not come back as
	// 0.800000011920929.
	from := func(v float32) float64 {
		f, _ := strconv.ParseFloat(strconv.FormatFloat(float64(v), 'g', -1, 32), 64)
		return f
	}
	return settable[float64, float32]{mapped[float64, float32]{s.AsReadonly(), to}, s, from}
}

func newSlider(a *Args) widget.Widget {
	low, high := a.Number("min", 0), a.Number("max", 1)
	if low >= high {
		a.Failf("max", "max must be greater than min")
	}
	o := []slider.Option{
		slider.Min(low), slider.Max(high),
		slider.ValueSignal(float32Signal(set(a, "value", a.LiveNumber("value", float64(low))))),
	}
	if a.Has("step") {
		o = append(o, slider.Step(a.Number("step", 0)))
	}
	if do := a.Action("onChange"); do != nil {
		o = append(o, slider.OnChange(func(float32) { do() }))
	}
	if off := disabled(a); off != nil {
		o = append(o, slider.DisabledFn(off))
	}
	if p := a.Look().Slider; p != nil {
		o = append(o, slider.PainterOpt(p))
	}
	return slider.New(o...)
}

func newCheckbox(a *Args) widget.Widget {
	o := []checkbox.Option{
		checkbox.LabelReadonlySignal(a.Text("text", "textKey", -1)),
		checkbox.CheckedSignal(set(a, "checked", a.LiveBool("checked", false))),
	}
	if do := a.Action("onChange"); do != nil {
		o = append(o, checkbox.OnToggle(func(bool) { do() }))
	}
	if off := disabled(a); off != nil {
		o = append(o, checkbox.DisabledFn(off))
	}
	if p := a.Look().Checkbox; p != nil {
		o = append(o, checkbox.PainterOpt(p))
	}
	return checkbox.New(o...)
}

func newTextField(a *Args) widget.Widget {
	o := []textfield.Option{
		textfield.ValueSignal(set(a, "value", a.LiveText("value", -1))), textfield.Placeholder(a.String("placeholder")),
		textfield.InputTypeOpt([]textfield.InputType{textfield.TypeText, textfield.TypePassword, textfield.TypeNumber, textfield.TypeEmail}[a.Choice("kind", 0)]),
	}
	if n := a.Number("maxLength", 0); n > 0 {
		o = append(o, textfield.MaxLength(int(n)))
	}
	if do := a.Action("onSubmit"); do != nil {
		o = append(o, textfield.OnSubmit(func(string) { do() }))
	}
	if off := disabled(a); off != nil {
		o = append(o, textfield.DisabledFn(off))
	}
	if p := a.Look().TextField; p != nil {
		o = append(o, textfield.PainterOpt(p))
	}
	return textfield.New(o...)
}

func newDropdown(a *Args) widget.Widget {
	selected := selectedIndex(a)
	o := []dropdown.Option{
		dropdown.ItemsReadonlySignal(a.LiveTexts("items")), dropdown.SelectedSignal(selected),
		dropdown.Placeholder(a.String("placeholder")), dropdown.Searchable(a.Bool("searchable", false)),
	}
	if do := a.Action("onChange"); do != nil {
		o = append(o, dropdown.OnChange(func(int, string) { do() }))
	}
	if off := disabled(a); off != nil {
		o = append(o, dropdown.DisabledFn(off))
	}
	if p := a.Look().Dropdown; p != nil {
		o = append(o, dropdown.PainterOpt(p))
	}
	return dropdown.New(o...)
}

func newRadio(a *Args) widget.Widget {
	o := []radio.GroupOption{
		radio.SelectedSignal(set(a, "selected", a.LiveText("selected", -1))),
		radio.DirectionOpt(radio.Direction(a.Choice("direction", 0))),
	}
	columns := a.Number("columns", 1)
	if columns < 1 || columns != float32(int(columns)) {
		a.Failf("columns", "columns must be a whole number from 1")
	}
	o = append(o, radio.Columns(int(columns)))
	if do := a.Action("onChange"); do != nil {
		o = append(o, radio.OnChange(func(string) { do() }))
	}
	if off := disabled(a); off != nil {
		o = append(o, radio.GroupDisabledFn(off))
	}
	if p := a.Look().Radio; p != nil {
		o = append(o, radio.GroupPainter(p))
	}
	group := func(texts []string) *radio.Group {
		items := make([]radio.ItemDef, 0, len(texts))
		for _, s := range texts {
			items = append(items, radio.ItemDef{Value: s, Label: s})
		}
		return radio.NewGroup(append([]radio.GroupOption{radio.Items(items...)}, o...)...)
	}
	texts := a.LiveTexts("items")
	if !a.named("items") {
		return group(texts.Get())
	}
	return follow(primitives.Box(), texts, func(v []string) []widget.Widget { return []widget.Widget{group(v)} })
}

func newProgressBar(a *Args) widget.Widget {
	o := []progressbar.Option{
		progressbar.ValueReadonlySignal(a.LiveNumber("value", 0)), progressbar.ShowLabel(a.Bool("label", false)),
	}
	if a.Has("radius") {
		o = append(o, progressbar.Radius(a.Number("radius", 0)))
	}
	if a.Has("height") {
		if h := a.Number("height", 0); h > 0 {
			o = append(o, progressbar.Height(h))
		}
	}
	if p := a.Look().ProgressBar; p != nil {
		o = append(o, progressbar.PainterOpt(p))
	}
	return progressbar.New(o...)
}

// safeArea pads its child by a part of the space there is.
type safeArea struct {
	*primitives.BoxWidget
	margin float32
}

// Layout sets the padding first.
func (s *safeArea) Layout(ctx widget.Context, c geometry.Constraints) geometry.Size {
	x, y := float32(0), float32(0)
	if c.HasBoundedWidth() {
		x = c.MaxWidth * s.margin
	}
	if c.HasBoundedHeight() {
		y = c.MaxHeight * s.margin
	}
	s.PaddingLeft(x).PaddingRight(x).PaddingTop(y).PaddingBottom(y)
	return s.BoxWidget.Layout(ctx, c)
}

// LayoutFlex makes it take all the space.
func (s *safeArea) LayoutFlex(bool) widget.Flex { return widget.FlexFill }
