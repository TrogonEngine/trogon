package screen

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math"
	"path"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Ext is the extension of screen files.
const Ext = ".screen"

// Errors are all mistakes in a screen and the forms it uses.
type Errors []*Error

func (e Errors) Error() string {
	lines := make([]string, len(e))
	for i, x := range e {
		lines[i] = x.Error()
	}
	return strings.Join(lines, "\n")
}

// Options say how screen files become widgets. The zero value shows files
// without a program, as it has no data.
type Options struct {
	Files   fs.FS    // the folder of the file, for forms and images
	Library *Library // nil is [NewLibrary]
	Look    *Look    // nil is a dark Material 3 theme
	Data    Data
	// Size is that of the screen in points, for the when blocks of files. Zero
	// is 1280 × 720. A [Screen] sets it to the space it has.
	Size geometry.Size
	// Direction is the direction of the screen's layout, such as
	// [widget.RightToLeft] for a program in Arabic or Hebrew, which mirrors
	// it. The zero value keeps the window's; see [widget.LayoutDirectionOf].
	Direction widget.ReadingDirection
	// Shaper lays out and paints the texts of the screen in fonts of the
	// program's own, such as those a game registers with the engine's text
	// module. Nil leaves them to the window's canvas. A text with effects
	// keeps the canvas's; see [primitives.TextWidget.Shaper].
	Shaper widget.ParagraphShaper
}

// defaultSize is what files are made for if nothing else is known.
var defaultSize = geometry.Sz(1280, 720)

// View is a screen made of widgets.
type View struct {
	Root widget.Widget
	File *File // what it was made from

	widgets map[*Node]widget.Widget
	nodes   map[widget.Widget]*Node
	ids     map[string]widget.Widget
	names   map[widget.Widget]string
	files   []string // forms and pictures it uses
	looks   map[*Node]func() []textfx.Effect
	size    geometry.Size
	tests   []Test // of the file and its forms
	parts   []*HudPart
}

// Widget returns the widget with an id, or nil. One inside a form has the id
// of the form before its own, such as "health.bar".
func (v *View) Widget(id string) widget.Widget { return v.ids[id] }

// ID returns the id of a widget, or "".
func (v *View) ID(w widget.Widget) string { return v.names[w] }

// Files returns the names of the other files that the screen uses: forms and
// pictures.
func (v *View) Files() []string { return slices.Sorted(slices.Values(v.files)) }

// WidgetOf returns the widget made from a node of the file. Its bounds are
// those of the node, with the width, height and anchor the file gives it.
func (v *View) WidgetOf(n *Node) widget.Widget { return v.widgets[n] }

// NodeOf returns the node of the file that a widget was made from, or nil.
// A widget inside a form belongs to the node that uses the form.
func (v *View) NodeOf(w widget.Widget) *Node { return v.nodes[w] }

// Suits reports whether the view is also right for another size: whether the
// same when blocks apply.
func (v *View) Suits(size geometry.Size) bool {
	return !slices.ContainsFunc(v.tests, func(t Test) bool { return t.Holds(size) != t.Holds(v.size) })
}

// Sizes returns sizes of the screen between which the when blocks of the files
// change what applies, the one the view was made for first. An editor can show
// the layout for each.
func (v *View) Sizes() []geometry.Size {
	all := []geometry.Size{v.size}
	add := func(s geometry.Size) {
		if s.Width >= 1 && s.Height >= 1 && !slices.Contains(all, s) {
			all = append(all, s)
		}
	}
	for _, t := range v.tests {
		n := float32(math.Round(t.Num.Num()))
		switch t.Name {
		case "width": //nolint:goconst // names of properties
			for _, w := range []float32{n - 1, n, n + 1} {
				add(geometry.Sz(w, v.size.Height))
			}
		case "height": //nolint:goconst // names of properties
			for _, h := range []float32{n - 1, n, n + 1} {
				add(geometry.Sz(v.size.Width, h))
			}
		default:
			add(geometry.Sz(v.size.Height, v.size.Width))
		}
	}
	return all
}

// Load reads a screen file and makes its widgets. The error is an [Errors]
// with all mistakes, unless the file cannot be read.
func Load(name string, o Options) (*View, error) {
	if o.Files == nil {
		return nil, errors.New("screen: no files to load " + name + " from")
	}
	src, err := fs.ReadFile(o.Files, name)
	if err != nil {
		return nil, err
	}
	f, err := Parse(name, string(src))
	if err != nil {
		return nil, asErrors(err)
	}
	return Build(name, f, o)
}

func asErrors(err error) error {
	if e := (*Error)(nil); errors.As(err, &e) {
		return Errors{e}
	}
	return err
}

// Build makes the widgets of a parsed file. name is the file's name. Mistakes
// in when blocks are found also if they do not apply to the size.
func Build(name string, f *File, o Options) (*View, error) {
	v, err := build(name, f, o)
	if err != nil {
		return nil, err
	}
	err = v.checkSizes(func(size geometry.Size) error {
		o.Size = size
		_, err := build(name, f, o)
		return err
	})
	if err != nil {
		return nil, err
	}
	return v, nil
}

// checkSizes visits every reachable combination of when tests. Each numeric
// comparison changes once. The diagonal may split a rectangle between those
// breakpoints into portrait and landscape cases.
func (v *View) checkSizes(check func(geometry.Size) error) error {
	if len(v.tests) == 0 {
		return nil
	}
	inf := float32(math.Inf(1))
	widths, heights, orientation := v.sizeBreakpoints(inf)
	visit := func(w, h float32) error {
		size := geometry.Sz(w, h)
		if v.Suits(size) {
			return nil // already validated by the first build
		}
		return check(size)
	}
	for i, w := range widths[:len(widths)-1] {
		for j, h := range heights[:len(heights)-1] {
			if err := visit(w, h); err != nil {
				return err
			}
			if !orientation {
				continue
			}
			if w < h && h < widths[i+1] {
				if err := visit(h, h); err != nil {
					return err
				}
			} else if w >= h && math.Nextafter32(w, inf) < heights[j+1] {
				if err := visit(w, math.Nextafter32(w, inf)); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (v *View) sizeBreakpoints(inf float32) (widths, heights []float32, orientation bool) {
	widths, heights = []float32{1, inf}, []float32{1, inf}

	for _, t := range v.tests {
		if t.Op == "" {
			orientation = true
			continue
		}
		at := float32(t.Num.Num())
		if t.Op == ">" || t.Op == "<=" {
			at = math.Nextafter32(at, inf)
		}
		if at <= 1 || at >= inf {
			continue
		}
		if t.Name == "width" {
			widths = append(widths, at)
		} else {
			heights = append(heights, at)
		}
	}
	slices.Sort(widths)
	slices.Sort(heights)
	widths, heights = slices.Compact(widths), slices.Compact(heights)
	return widths, heights, orientation
}

func build(name string, f *File, o Options) (*View, error) {
	if o.Size.Width <= 0 || o.Size.Height <= 0 {
		o.Size = defaultSize
	}
	if o.Library == nil {
		o.Library = NewLibrary()
	}
	if o.Look == nil {
		o.Look = DefaultLook()
	}
	b := &builder{Options: o, name: name, forms: map[string]*form{}, view: &View{
		File: f, widgets: map[*Node]widget.Widget{}, nodes: map[widget.Widget]*Node{},
		ids: map[string]widget.Widget{}, names: map[widget.Widget]string{}, looks: map[*Node]func() []textfx.Effect{}, size: o.Size,
	}}
	top := &scope{file: name}
	// A form on its own shows the defaults of its properties.
	b.declare(top, f.Root, nil, nil)
	var w widget.Widget
	if b.role(f.Root, top) == effectRole {
		w = b.sample(f.Root, top)
	} else {
		w = b.node(f.Root, top, true)
	}
	if len(b.errs) > 0 {
		slices.SortStableFunc(b.errs, func(x, y *Error) int {
			if x.File != y.File {
				return strings.Compare(x.File, y.File)
			}
			return 1000*(x.Pos.Line-y.Pos.Line) + x.Pos.Column - y.Pos.Column
		})
		return nil, b.errs
	}
	if o.Direction != widget.ReadingAuto {
		w = primitives.DirectionScope(o.Direction, w)
	}
	b.view.Root = w
	for _, f := range b.forms {
		b.view.files = append(b.view.files, f.file)
	}
	return b.view, nil
}

type builder struct {
	Options
	name  string
	view  *View
	forms map[string]*form
	errs  Errors
	fails int // how often there was one, also the same one again
	depth int
	loop  bool // whether a form contains itself
}

// form is a file that other files use as a widget.
type form struct {
	file string
	root *Node // nil if it has mistakes
}

// scope is where the names in a node come from: the properties of the form
// it is in.
type scope struct {
	location *placement // the direct child of a Relative container
	file     string
	props    map[string]bound
	node     *Node    // that uses the form, in the screen's own file; nil outside forms
	part     *hudPart // of a Hud that it is in
	ids      string   // before the ids in the form

	row   bool           // whether it is a row of a List
	item  map[string]any // its values
	loose bool           // whether it only looks for mistakes
}

// bound is a value together with the scope its names belong to.
type bound struct {
	Value
	in *scope
	// missing is whether it is a property without a default, in a form that
	// is shown on its own.
	missing bool
}

func (b *builder) failf(s *scope, pos Pos, format string, args ...any) {
	e := &Error{File: s.file, Pos: pos, Msg: fmt.Sprintf(format, args...)}
	b.fails++
	// A form that is used twice has its mistakes once.
	if !slices.ContainsFunc(b.errs, func(x *Error) bool { return *x == *e }) {
		b.errs = append(b.errs, e)
	}
}

// items returns what a node has for the size of the screen: the values of the
// when blocks that apply stand in place of the others.
func (b *builder) items(n *Node) []*Item {
	if !slices.ContainsFunc(n.Items, func(it *Item) bool { return it.When != nil }) {
		return n.Items
	}
	all := make([]*Item, 0, len(n.Items))
	for _, it := range n.Items {
		if it.When == nil {
			all = append(all, it)
		}
	}
	for _, it := range n.Items {
		if it.When == nil {
			continue
		}
		for _, t := range it.When.Tests {
			if !slices.ContainsFunc(b.view.tests, func(x Test) bool { return x.String() == t.String() }) {
				b.view.tests = append(b.view.tests, t)
			}
		}
		if !it.When.Holds(b.Size) {
			continue
		}
		own := len(all)
		for _, x := range it.When.Values.Items {
			// A value that is there twice in one block stays, and is a mistake.
			if i := slices.IndexFunc(all[:own], func(y *Item) bool { return y.Child == nil && !y.Property && y.Name == x.Name }); i >= 0 {
				all[i] = x
			} else {
				all = append(all, x)
			}
		}
	}
	return all
}

// resolve follows the name of a form's property to the value it was given.
func (b *builder) resolve(v bound) bound {
	for range maxDepth {
		if v.Kind != Name || strings.Contains(v.Text, ".") || v.in == nil {
			return v
		}
		given, ok := v.in.props[v.Text]
		if !ok {
			return v
		}
		v = given
	}
	return v
}

// Words of the format that the code knows too.
const (
	wordTrue   = "true"
	wordFalse  = "false"
	wordFill   = "fill"
	wordHug    = "hug"
	wordCenter = "center"
	wordStart  = "start"
	wordEnd    = "end"
	wordMirror = "mirror"
)

// knows reports whether a name is a word of the property itself. It wins
// over a property of the form with the same name, so that "property title"
// does not change what "style: title" means.
func (b *builder) knows(p *Prop, v Value) bool {
	ok := false
	switch p.Kind {
	case KindID:
		ok = true
	case KindBool:
		ok = v.Text == wordTrue || v.Text == wordFalse
	case KindSize:
		ok = v.Text == wordFill || v.Text == wordHug
	case KindChoice:
		ok = slices.Contains(p.Choices, v.Text)
	case KindColor:
		_, ok = b.Look.Colors[v.Text]
	case KindTextStyle:
		_, ok = b.Look.Text[v.Text]
	case KindBoxStyle:
		_, ok = b.Look.Box[v.Text]
	}
	return ok && v.Kind == Name
}

// declare fills the scope of a form from its declarations and from the node
// that uses it, which is nil for a file shown on its own.
func (b *builder) declare(s *scope, root, use *Node, outer *scope) {
	s.props = map[string]bound{}
	for _, it := range root.Items {
		if !it.Property {
			continue
		}
		if _, twice := s.props[it.Name]; twice {
			b.failf(s, it.Pos, "property %s is declared twice", it.Name)
		}
		v := bound{Value: it.Value}
		if use != nil {
			for _, given := range b.items(use) {
				if given.Child == nil && given.Name == it.Name {
					v = bound{Value: given.Value, in: outer}
				}
			}
			if v.Kind == NoValue {
				b.failf(outer, use.Pos, "%s needs %s", use.Type, it.Name)
			}
		} else if v.Kind == NoValue {
			v = bound{Value: Value{Kind: Name, Text: it.Name, Pos: it.Pos}, missing: true}
		}
		if v.in == nil {
			v.in = &scope{file: s.file} // a default cannot use other properties
		}
		s.props[it.Name] = v
	}
}

// node makes the widget of a node and everything in it. top is whether it
// fills the space unless it has a size or a place, as the outermost one of
// a screen does.
func (b *builder) node(n *Node, s *scope, top bool) widget.Widget {
	t := b.typeOf(n, s)
	if t == nil {
		return b.use(n, s, top)
	}
	if t.IsEffect() {
		b.failf(s, n.Pos, "%s is an effect, and stands only inside a Text or a Button", n.Type)
		return nil
	}
	before := b.fails
	a := b.args(n, s, t)
	if t.Children == NoChildren && len(a.kids) > 0 {
		b.failf(s, a.kids[0].Pos, "%s cannot have widgets inside", n.Type)
	}
	if t.Children == OneChild && len(a.kids) != 1 {
		b.failf(s, n.Pos, "%s needs one widget inside, and has %d", n.Type, len(a.kids))
	}
	if t.Children == EffectChildren {
		a.effects = b.effects(n, a.kids, s)
		a.kids = nil
	}
	if t.relative {
		a.positions = make([]placement, len(a.kids))
	}
	if !t.rows {
		for i, kid := range a.kids {
			in := s
			if t.relative {
				child := *s
				child.location = &a.positions[i]
				child.location.node = kid
				in = &child
			}
			if t.hud {
				part := *s
				part.part = b.partOf(kid, s)
				in = &part
			}
			if w := b.node(kid, in, t.fills); w != nil {
				a.Children = append(a.Children, w)
			}
		}
	}
	if a.bad || b.fails > before || !t.rows && len(a.Children) != len(a.kids) {
		return nil
	}
	if t.Draw != nil {
		return b.finish(n, s, a, newDrawn(t, a), top)
	}
	return b.finish(n, s, a, t.New(a), top)
}

// args collects and checks the values of a node.
func (b *builder) args(n *Node, s *scope, t *Type) *Args {
	a := &Args{b: b, node: n, in: s, values: map[string]bound{}}
	before := b.fails
	for _, it := range b.items(n) {
		if it.Child != nil {
			a.kids = append(a.kids, it.Child)
			continue
		}
		if it.Property {
			if n != b.rootOf(s) {
				b.failf(s, it.Pos, "a property is declared in the outermost widget of a file")
			}
			continue
		}
		p := t.prop(it.Name)
		if p == nil {
			b.failf(s, it.Pos, "%s has no property %s%s", n.Type, it.Name, near(it.Name, t.props()))
			continue
		}
		if _, twice := a.values[it.Name]; twice {
			b.failf(s, it.Pos, "%s is set twice", it.Name)
		}
		v := bound{Value: it.Value, in: s}
		if !b.knows(p, it.Value) {
			v = b.resolve(v)
		}
		if v.in == nil {
			v.in = s
		}
		b.check(p, v)
		a.values[it.Name] = v
	}
	a.bad = b.fails > before
	return a
}

// rootOf returns the outermost node of the file a scope belongs to.
func (b *builder) rootOf(s *scope) *Node {
	if s.file == b.name {
		return b.view.File.Root
	}
	for _, f := range b.forms {
		if f.file == s.file {
			return f.root
		}
	}
	return nil
}

// use makes a widget from another file.
func (b *builder) use(n *Node, s *scope, top bool) widget.Widget {
	f := b.form(n, s)
	if f != nil && f.root != nil && b.role(n, s) == effectRole {
		b.failf(s, n.Pos, "%s is an effect, and stands only inside a Text or a Button", n.Type)
		return nil
	}
	inner, a := b.enter(n, s, f, &Type{Name: n.Type})
	if inner == nil {
		return nil
	}
	defer func() { b.depth-- }()
	w := b.node(f.root, inner, false)
	if w == nil || a.bad {
		return nil
	}
	return b.finish(n, s, a, w, top)
}

// enter makes the scope inside a form that a node uses. t is the type of the
// node, and a has what it sets besides the form's properties. inner is nil if
// that fails, and otherwise the caller takes one from b.depth in the end.
func (b *builder) enter(n *Node, s *scope, f *form, t *Type) (inner *scope, a *Args) {
	if f == nil || f.root == nil {
		return nil, nil
	}
	if b.loop {
		return nil, nil
	}
	if b.depth == 50 {
		b.loop = true
		b.failf(s, n.Pos, "%s contains itself", n.Type)
		return nil, nil
	}
	b.depth++
	inner = &scope{file: f.file, node: s.node, part: s.part, ids: s.ids, row: s.row}
	if inner.node == nil {
		inner.node = n
	}

	// What the user of the form sets besides its properties belongs to the
	// widget as a whole: its id, its size and its place.
	declared := map[string]bool{}
	var names []string
	for _, it := range f.root.Items {
		if it.Property {
			declared[it.Name] = true
			names = append(names, it.Name)
		}
	}
	own := &Node{Type: n.Type, Pos: n.Pos}
	for _, it := range b.items(n) {
		switch {
		case it.Child != nil:
			b.failf(s, it.Pos, "%s cannot have anything inside", n.Type)
		case it.Property:
			b.failf(s, it.Pos, "a property is declared in the outermost widget of a file")
		case !declared[it.Name]:
			own.Items = append(own.Items, it)
		}
	}
	t.Props = commonNames(names)
	a = b.args(own, s, t)
	b.declare(inner, f.root, n, s)
	if id, ok := a.values["id"]; ok {
		inner.ids = s.ids + id.Text + "."
	}
	return inner, a
}

// commonNames makes properties of a form known to the search for typos.
func commonNames(names []string) []Prop {
	props := make([]Prop, len(names))
	for i, n := range names {
		props[i].Name = n
	}
	return props
}

// form loads the file that a node uses.
func (b *builder) form(n *Node, s *scope) *form {
	if f, ok := b.forms[n.Type]; ok {
		return f
	}
	file := path.Join(path.Dir(b.name), n.Type+Ext)
	var src []byte
	err := fs.ErrNotExist
	if b.Files != nil && file != b.name {
		src, err = fs.ReadFile(b.Files, file)
	}
	if file == b.name {
		b.failf(s, n.Pos, "%s contains itself", n.Type)
		return nil
	}
	if err != nil {
		b.failf(s, n.Pos, "there is no widget %s%s", n.Type, near(n.Type, b.typeNames()))
		return nil
	}
	f := &form{file: file}
	b.forms[n.Type] = f
	parsed, err := Parse(file, string(src))
	if e := (*Error)(nil); errors.As(err, &e) {
		b.errs = append(b.errs, e)
		return f
	}
	f.root = parsed.Root
	return f
}

// typeOf returns the type of a node, or nil if it uses a form. A form wins over
// a look with its name, but for the file of the form itself, which can so add
// to the look.
func (b *builder) typeOf(n *Node, s *scope) *Type {
	t := b.Library.types[n.Type]
	if t == nil || t.look == nil || b.Files == nil {
		return t
	}
	file := path.Join(path.Dir(b.name), n.Type+Ext)
	if file == path.Clean(s.file) {
		return t
	}
	if _, err := fs.Stat(b.Files, file); err != nil {
		return t
	}
	return nil
}

// typeNames returns the widgets and forms a file can use.
func (b *builder) typeNames() []string {
	names := slices.Collect(maps.Keys(b.Library.types))
	if b.Files != nil {
		files, _ := fs.Glob(b.Files, path.Join(path.Dir(b.name), "*"+Ext))
		for _, f := range files {
			names = append(names, strings.TrimSuffix(path.Base(f), Ext))
		}
	}
	return names
}

// finish applies the properties that every widget has.
func (b *builder) finish(n *Node, s *scope, a *Args, w widget.Widget, top bool) widget.Widget {
	a.recordPlacement(s.location, n)
	out := b.place(n, s, a, w, top)

	node := n
	if s.node != nil {
		node = s.node
	}
	for _, x := range []widget.Widget{w, out} {
		b.view.nodes[x] = node
	}
	if s.node == nil && b.view.widgets[n] == nil { // the first row of a List stands for all
		b.view.widgets[n] = out
	}
	if id, ok := a.values["id"]; ok && !s.row {
		name := s.ids + id.Text
		if b.view.ids[name] != nil {
			b.failf(s, id.Pos, "the id %s is used twice", name)
		}
		b.view.ids[name] = w
		b.view.names[w], b.view.names[out] = name, name
	}
	return out
}

// place gives a widget its size and its place, if it has any of its own.
func (b *builder) place(n *Node, s *scope, a *Args, w widget.Widget, top bool) widget.Widget {
	width, height := a.extent("width", "minWidth", "maxWidth"), a.extent("height", "minHeight", "maxHeight")
	margin, pad := a.spacing()
	anchored, part := a.Has("anchor"), s.part != nil && s.part.node == n
	if top && !anchored {
		if !a.Has("width") {
			width = primitives.Fill()
		}
		if !a.Has("height") {
			height = primitives.Fill()
		}
	}
	if margin.IsZero() && pad.IsZero() && !part && !top && !anchored && !a.Has("x") && !a.Has("y") && !a.Has("visible") &&
		width == (primitives.Extent{}) && height == (primitives.Extent{}) {
		return w
	}
	if part && b.Data.Parts != nil {
		w = b.zoom(s.part, primitives.Sized(w, width, height))
		width, height = primitives.Extent{}, primitives.Extent{}
	}
	sized := primitives.Sized(w, width, height).Spacing(margin, pad).
		Anchor(choice[primitives.Anchor](a, "anchor")).
		Offset(a.Number("x", 0), a.Number("y", 0))
	if a.Has("visible") {
		sized.ShowSignal(a.LiveBool("visible", true))
	}
	if part {
		b.arrange(s.part, sized, a)
	}
	return sized
}

// check reports a value that does not fit its property.
func (b *builder) check(p *Prop, v bound) {
	if v.missing && (!b.Data.Preview || !p.Live && p.Kind != KindAction) {
		b.failf(v.in, v.Pos, "%s needs a default to be shown on its own, such as property %s: 1", v.Text, v.Text)
		return
	}
	if v.Kind == Name && p.Live && !b.literal(p, v) {
		b.checkLive(p, v)
		return
	}
	if b.fits(p, v) {
		b.checkContent(p, v)
		return
	}
	what, found := p.Kind.String(), v.String()
	if p.Kind == KindChoice {
		what = "one of " + strings.Join(p.Choices, ", ")
		if v.Kind == Name {
			found += near(v.Text, p.Choices)
		}
	}
	b.failf(v.in, v.Pos, "%s takes %s, not %s", p.Name, what, found)
}

// fits reports whether a value has the form that its property takes.
func (b *builder) fits(p *Prop, v bound) bool { //nolint:gocyclo,cyclop // one case after the other
	switch p.Kind {
	case KindNumber:
		return v.Kind == Number
	case KindText, KindKey:
		return v.Kind == String
	case KindBool:
		return v.Kind == Name && (v.Text == wordTrue || v.Text == wordFalse)
	case KindChoice:
		return v.Kind == Name && slices.Contains(p.Choices, v.Text)
	case KindColor:
		_, ok := parseColor(v.Text)
		return v.Kind == Name || v.Kind == String && ok
	case KindTextStyle, KindBoxStyle, KindAction:
		return v.Kind == Name
	case KindSize:
		return v.Kind == Number || v.Kind == Percent || v.Kind == Name && (v.Text == wordFill || v.Text == wordHug)
	case KindSides, KindTexts, KindNumbers, KindColors:
		return b.fitsList(p, v)
	case KindItems:
		return false // only the program has them
	case KindID:
		return v.Kind == Name && !strings.Contains(v.Text, ".")
	}
	return true
}

// fitsList is fits for the properties that take several values.
func (b *builder) fitsList(p *Prop, v bound) bool {
	all := func(k ValueKind) bool {
		return !slices.ContainsFunc(v.List, func(e Value) bool { return e.Kind != k })
	}
	switch p.Kind {
	case KindSides:
		return v.Kind == Number || v.Kind == List && (len(v.List) == 2 || len(v.List) == 4) && all(Number)
	case KindTexts:
		return v.Kind == List && all(String)
	case KindNumbers:
		return v.Kind == List && len(v.List) > 0 &&
			!slices.ContainsFunc(v.List, func(e Value) bool { return b.element(v, e).Kind != Number })
	}
	return v.Kind == List && len(v.List) > 0 // checkContent looks at the colors
}

// checkContent reports a value that has the right form, but names something
// that does not exist or is out of range.
func (b *builder) checkContent(p *Prop, v bound) {
	switch p.Kind {
	case KindKey:
		if b.Data.Text == nil {
			return
		}
		if _, ok := b.Data.Text(v.Text); !ok && !b.Data.Preview {
			b.failf(v.in, v.Pos, "there is no text for %s", v)
		}
	case KindColor:
		if v.Kind == Name {
			checkName(b, v, "color", b.Look.Colors)
		}
	case KindColors:
		for _, e := range v.List {
			b.check(&Prop{Name: p.Name, Kind: KindColor}, b.element(v, e))
		}
	case KindTextStyle:
		checkName(b, v, "text style", b.Look.Text)
	case KindBoxStyle:
		checkName(b, v, "container style", b.Look.Box)
	case KindSize:
		if v.Kind != Name && v.Num() < 0 {
			b.failf(v.in, v.Pos, "%s cannot be less than 0", p.Name)
		}
	case KindAction:
		if _, ok, loose := b.action(v); !ok && !loose {
			b.failf(v.in, v.Pos, "there is no action %s%s", v.Text, near(v.Text, b.names(v, true)))
		}
	}
}

// checkName reports a name that the look does not have.
func checkName[T any](b *builder, v bound, what string, names map[string]T) {
	if _, ok := names[v.Text]; !ok {
		b.failf(v.in, v.Pos, "there is no %s %s%s", what, v.Text, near(v.Text, slices.Collect(maps.Keys(names))))
	}
}

// element returns one of a list. It may be the name of a form's property.
func (b *builder) element(list bound, e Value) bound {
	v := bound{Value: e, in: list.in}
	if _, ok := b.Look.Colors[e.Text]; e.Kind == Name && ok {
		return v
	}
	if v = b.resolve(v); v.in == nil {
		v.in = list.in
	}
	return v
}

// literal reports whether a name stands for itself in a live property.
func (b *builder) literal(p *Prop, v bound) bool {
	switch p.Kind {
	case KindBool:
		return v.Text == wordTrue || v.Text == wordFalse
	case KindColor:
		return !strings.Contains(v.Text, ".")
	}
	return false
}

// checkLive reports a name that is no value, or one of the wrong type.
func (b *builder) checkLive(p *Prop, v bound) {
	data, ok, loose := b.value(v)
	if !ok {
		if !loose {
			b.failf(v.in, v.Pos, "there is no value %s%s", v.Text, near(v.Text, b.names(v, false)))
		}
		return
	}
	switch p.Kind {
	case KindNumber:
		_, ok = numberSignal(data)
	case KindText:
		_, ok = textSignal(data, -1)
	case KindBool:
		_, ok = boolSignal(data)
	case KindColor:
		_, ok = colorSignal(data)
	case KindTexts:
		_, ok = textsSignal(data)
	case KindItems:
		_, ok = itemsSignal(data)
	}
	if !ok {
		b.failf(v.in, v.Pos, "%s takes %s, and %s is a %T", p.Name, p.Kind, v.Text, data)
	}
}

// Args are the values of a widget, for [Type.New]. They have been checked,
// and the methods return def for a property that is not set.
type Args struct {
	padded    bool // box already applied its own padding
	Children  []widget.Widget
	positions []placement

	b      *builder
	node   *Node
	in     *scope
	kids   []*Node
	values map[string]bound
	bad    bool

	effects []effect
	quiet   bool // whether mistakes were reported already
	drawn   bool // whether they are those of a Type.Draw
}

// Look returns the look of the screen.
func (a *Args) Look() *Look { return a.b.Look }

// Shaper returns the [Options.Shaper] of the screen, or nil.
func (a *Args) Shaper() widget.ParagraphShaper { return a.b.Shaper }

// Files returns the folder of the screen files, or nil.
func (a *Args) Files() fs.FS { return a.b.Files }

// Failf reports a mistake in a property, at its place in the file.
func (a *Args) Failf(prop, format string, args ...any) {
	if a.quiet {
		return
	}
	if v, ok := a.values[prop]; ok {
		a.b.failf(v.in, v.Pos, format, args...)
		return
	}
	a.b.failf(a.in, a.node.Pos, format, args...)
}

// Has reports whether a property is set.
func (a *Args) Has(prop string) bool { return a.values[prop].Kind != NoValue }

// Number returns a number. One that follows the program is as it is now.
func (a *Args) Number(prop string, def float32) float32 {
	switch v := a.values[prop]; v.Kind {
	case Number:
		return float32(v.Num())
	case Name:
		return float32(a.LiveNumber(prop, float64(def)).Get())
	}
	return def
}

// Numbers returns a list of numbers.
func (a *Args) Numbers(prop string) []float32 {
	v := a.values[prop]
	all := make([]float32, len(v.List))
	for i, e := range v.List {
		all[i] = float32(a.b.element(v, e).Num())
	}
	return all
}

// Bool returns true or false. One that follows the program is as it is now.
func (a *Args) Bool(prop string, def bool) bool { return a.LiveBool(prop, def).Get() }

// Choice returns the position of the value in the property's choices.
func (a *Args) Choice(prop string, def int) int {
	v := a.values[prop]
	t := a.b.Library.types[a.node.Type]
	if t == nil {
		t = &Type{}
	}
	p := t.prop(prop)
	if p == nil {
		return def
	}
	if i := a.chosenShape(p); i >= 0 {
		return i
	}
	if v.Kind == Name {
		return slices.Index(p.Choices, v.Text)
	}
	return def
}

// choice returns the position of a choice as a type that counts the same way.
// The first one is the default.
func choice[T ~uint8](a *Args, prop string) T {
	return T(a.Choice(prop, 0))
}

// String returns a text, or the name that a style or an id has.
func (a *Args) String(prop string) string { return a.values[prop].Text }

// Sides returns the sizes of a property such as padding.
func (a *Args) Sides(prop string, def float32) geometry.Insets {
	v := a.values[prop]
	n := func(i int) float32 { return float32(v.List[i].Num()) }
	switch {
	case v.Kind == Number:
		return geometry.UniformInsets(float32(v.Num()))
	case len(v.List) == 2:
		return geometry.SymmetricInsets(n(0), n(1))
	case len(v.List) == 4:
		return geometry.Insets{Left: n(0), Top: n(1), Right: n(2), Bottom: n(3)}
	}
	return geometry.UniformInsets(def)
}

func (a *Args) spacing() (margin, padding geometry.Insets) {
	if a.node.Type != safeAreaName {
		margin = a.Sides("margin", 0)
	}
	padding = a.Sides("padding", 0)
	if margin.Min(geometry.Insets{}) != (geometry.Insets{}) {
		a.Failf("margin", "margin cannot be negative")
	}
	if padding.Min(geometry.Insets{}) != (geometry.Insets{}) {
		a.Failf("padding", "padding cannot be negative")
	}
	if a.padded {
		padding = geometry.Insets{}
	}
	return margin, padding
}

// Action returns what a name does, or nil.
func (a *Args) Action(prop string) func() {
	if !a.Has(prop) {
		return nil
	}
	if do, _, _ := a.b.action(a.values[prop]); do != nil {
		return do
	}
	return func() {}
}

// data returns the value of the program that a property names.
func (a *Args) data(prop string) (any, bool) {
	v := a.values[prop]
	if v.Kind != Name {
		return nil, false
	}
	d, ok, _ := a.b.value(v)
	return d, ok
}

// named reports whether the property names a value that the program lacks,
// which only a preview lets through.
func (a *Args) named(prop string) bool {
	_, ok := a.data(prop)
	return a.values[prop].Kind == Name && !ok
}

// LiveNumber returns a number that follows the value of the program. It is
// a [state.Signal] if the program's value can be set.
func (a *Args) LiveNumber(prop string, def float64) state.ReadonlySignal[float64] {
	if d, ok := a.data(prop); ok {
		s, _ := numberSignal(d)
		return s
	}
	if v := a.values[prop]; v.Kind == Number {
		def = v.Num()
	} else if a.named(prop) {
		def = .5
	}
	return state.NewSignal(def)
}

// LiveBool is like [Args.LiveNumber].
func (a *Args) LiveBool(prop string, def bool) state.ReadonlySignal[bool] {
	if d, ok := a.data(prop); ok {
		s, _ := boolSignal(d)
		return s
	}
	if v := a.values[prop]; v.Kind == Name && (v.Text == wordTrue || v.Text == wordFalse) {
		def = v.Text == wordTrue
	}
	return state.NewSignal(def)
}

// LiveText is like [Args.LiveNumber]. Numbers are shown with the given
// decimals, or with as many as they need if it is negative.
func (a *Args) LiveText(prop string, decimals int) state.ReadonlySignal[string] {
	if d, ok := a.data(prop); ok {
		s, _ := textSignal(d, decimals)
		return s
	}
	v := a.values[prop]
	if v.Kind == Name {
		return state.NewSignal("{" + v.Text + "}")
	}
	return state.NewSignal(v.Text)
}

// LiveTexts is like [Args.LiveNumber].
func (a *Args) LiveTexts(prop string) state.ReadonlySignal[[]string] {
	if d, ok := a.data(prop); ok {
		s, _ := textsSignal(d)
		return s
	}
	var all []string
	for _, e := range a.values[prop].List {
		all = append(all, e.Text)
	}
	if a.named(prop) {
		all = []string{"{" + a.values[prop].Text + "}"}
	}
	return state.NewSignal(all)
}

// LiveItems is like [Args.LiveNumber]. There are none without a value of the
// program.
func (a *Args) LiveItems(prop string) state.ReadonlySignal[Items] {
	if d, ok := a.data(prop); ok {
		s, _ := itemsSignal(d)
		return s
	}
	return state.NewSignal[Items](nil)
}

// LiveColor is like [Args.LiveNumber]. ok is whether the property is set.
func (a *Args) LiveColor(prop string) (color state.ReadonlySignal[widget.Color], ok bool) {
	if !a.Has(prop) {
		return nil, false
	}
	v := a.values[prop]
	if d, ok := a.data(prop); ok && strings.Contains(v.Text, ".") {
		s, _ := colorSignal(d)
		return s, true
	}
	c, ok := a.b.Look.Colors[v.Text]
	if v.Kind == String {
		c, ok = parseColor(v.Text)
	}
	if !ok {
		c = widget.ColorGray
	}
	return state.NewSignal(c), true
}

// Color returns a color as it is now. ok is whether the property is set.
func (a *Args) Color(prop string) (c widget.Color, ok bool) {
	if prop == propColor {
		if c, ok = parseColor(a.chosen().Color); ok {
			return c, true
		}
	}
	s, ok := a.LiveColor(prop)
	if !ok {
		return widget.Color{}, false
	}
	return s.Get(), true
}

// Colors returns a list of colors.
func (a *Args) Colors(prop string) []widget.Color {
	v := a.values[prop]
	all := make([]widget.Color, len(v.List))
	for i, e := range v.List {
		all[i], _ = a.Look().Color(a.b.element(v, e).Value)
	}
	return all
}

// Text returns the widget's text from a pair of properties, one with the
// text or the name of a value and one with a text key.
func (a *Args) Text(prop, key string, decimals int) state.ReadonlySignal[string] {
	if !a.Has(key) {
		return a.LiveText(prop, decimals)
	}
	if a.Has(prop) {
		a.Failf(key, "use %s or %s, not both", prop, key)
	}
	k := a.values[key].Text
	if a.b.Data.Text != nil {
		if s, ok := a.b.Data.Text(k); ok {
			return state.NewSignal(s)
		}
	}
	return state.NewSignal(k)
}

// extent returns a width or a height with its limits.
func (a *Args) extent(size, low, high string) primitives.Extent {
	var e primitives.Extent
	switch v := a.values[size]; {
	case v.Kind == Number:
		e = primitives.Fixed(float32(v.Num()))
	case v.Kind == Percent:
		e = primitives.Part(float32(v.Num() / 100))
	case v.Text == wordFill:
		e = primitives.Fill().Weight(a.Number("weight", 1))
	case v.Text == wordHug:
		e = primitives.Hug()
	}
	if a.Has(low) {
		e = e.Min(a.Number(low, 0))
	}
	if a.Has(high) {
		e = e.Max(a.Number(high, 0))
	}
	return e
}
