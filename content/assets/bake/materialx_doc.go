package bake

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"path"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

const (
	mxMaxElements = 50000
	mxMaxDepth    = 64
	mxMaxExprs    = 20000
	mxMaxScopes   = 10000
)

// mxElem is an XML element.
type mxElem struct {
	tag      string
	attrs    map[string]string
	parent   *mxElem
	children []*mxElem
	inputs   map[string]*mxElem
	named    map[string]*mxElem // the nodes and outputs in it
}

func (e *mxElem) name() string { return e.attrs["name"] }

// path names e in warnings.
func (e *mxElem) path() string {
	s := e.name()
	for p := e.parent; p != nil && p.parent != nil; p = p.parent {
		s = p.name() + "/" + s
	}
	if s == "" {
		return e.tag
	}
	return s
}

// inherited is the nearest value of an attribute that holds for all below.
func (e *mxElem) inherited(attr string) string {
	for ; e != nil; e = e.parent {
		if v := e.attrs[attr]; v != "" {
			return v
		}
	}
	return ""
}

// parseMX reads a document. Go's decoder expands no entities of the
// document's own.
func parseMX(data []byte, count *int) (*mxElem, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	var root, at *mxElem
	depth := 0
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %v", assets.ErrCorrupt, err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			*count++
			if depth++; depth > mxMaxDepth || *count > mxMaxElements {
				return nil, corrupt("more than %d elements or %d levels", mxMaxElements, mxMaxDepth)
			}
			e := &mxElem{tag: t.Name.Local, attrs: map[string]string{}, parent: at, inputs: map[string]*mxElem{}, named: map[string]*mxElem{}}
			for _, a := range t.Attr {
				e.attrs[a.Name.Local] = a.Value
			}
			switch {
			case at == nil && root != nil, at == nil && e.tag != "materialx":
				return nil, corrupt("not a MaterialX document")
			case at == nil:
				root = e
			default:
				at.adopt(e)
			}
			at = e
		case xml.EndElement:
			depth--
			at = at.parent
		}
	}
	if root == nil {
		return nil, corrupt("not a MaterialX document")
	}
	return root, nil
}

func (e *mxElem) adopt(c *mxElem) {
	c.parent = e
	e.children = append(e.children, c)
	set := e.named
	if c.tag == "input" {
		set = e.inputs
	}
	if set[c.name()] == nil {
		set[c.name()] = c
	}
}

// mxScope is one use of a node graph: a graph used twice gets other inputs.
type mxScope struct {
	graph  *mxElem  // the element that holds the nodes
	caller *mxElem  // the node or node graph whose inputs the graph sees
	outer  *mxScope // where the caller is
	def    *mxElem  // its nodedef, which has the defaults
	id     int
	depth  int
}

// mxValue is what an input or a node gives.
type mxValue struct {
	c       []*mxExpr
	text    string
	tangent bool // a direction relative to the surface, from -1 to 1
	world   bool // the surface's own direction, which needs no map
}

type mxMemo struct {
	scope  int
	node   *mxElem
	output string
}

// mxDoc evaluates a document's nodes.
type mxDoc struct {
	mxExprs
	in      *ImportContext
	root    *mxElem
	memo    map[mxMemo]*mxValue
	scopes  map[mxMemo]*mxScope
	busy    map[mxMemo]bool
	bitmaps map[string]*mxBitmap // by path and settings, nil for one that cannot be read
	files   map[string]*mxBitmap // by path
	warned  map[string]bool
	load    func(data []byte) (rgba []byte, w, h int, err error)
	err     error
}

func (d *mxDoc) warn(code string, e *mxElem, action, format string, args ...any) {
	element := "document"
	if e != nil {
		element = e.path()
	}
	reason := element + ": " + fmt.Sprintf(format, args...)
	if d.warned[reason] {
		return
	}
	d.warned[reason] = true
	d.in.warnings = append(d.in.warnings, Warning{Code: code, Element: element, Reason: reason, Action: action})
}

// include replaces the document's includes by the elements of their files.
func (d *mxDoc) include(root *mxElem, from string, open map[string]bool, count *int) error {
	children := root.children
	root.children, root.inputs, root.named = nil, map[string]*mxElem{}, map[string]*mxElem{}
	for _, c := range children {
		if c.tag != "include" {
			root.adopt(c)
			continue
		}
		p, err := resolvePath(from, c.attrs["href"])
		if err != nil {
			return err
		}
		if open[p] {
			return corrupt("%s includes itself", p)
		}
		data, err := d.in.ReadFile(p)
		if errors.Is(err, assets.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
			// Exporters include the standard library, which is built in.
			d.warn(MaterialXFile, nil, "Copy the included file beside the source if the material needs it.", "the include %s was not found", c.attrs["href"])
			continue
		}
		if err != nil {
			return err
		}
		sub, err := parseMX(data, count)
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		open[p] = true
		if err := d.include(sub, p, open, count); err != nil {
			return err
		}
		delete(open, p)
		for _, e := range sub.children {
			// The included document's own settings hold for its elements.
			for _, k := range []string{"colorspace", "namespace"} {
				if v := sub.attrs[k]; v != "" && e.attrs[k] == "" {
					e.attrs[k] = v
				}
			}
			prefix := sub.attrs["fileprefix"]
			if rel := relativeDir(d.in.Path, p); !strings.HasPrefix(prefix, "/") {
				prefix = rel + prefix
			}
			if e.attrs["fileprefix"] == "" && prefix != "" {
				e.attrs["fileprefix"] = prefix
			}
			root.adopt(e)
		}
	}
	return nil
}

// relativeDir is the folder of p as an absolute reference, or "" if it is
// the folder of from.
func relativeDir(from, p string) string {
	if path.Dir(from) == path.Dir(p) {
		return ""
	}
	return "/" + path.Dir(p) + "/"
}

func (d *mxDoc) constant(v ...float64) *mxValue {
	out := &mxValue{}
	for _, x := range v {
		out.c = append(out.c, d.num(x))
	}
	return out
}

// mxSize is how many numbers a type has, 0 for text.
func mxSize(t string) int {
	switch t {
	case "float", "integer", "boolean":
		return 1
	case "vector2":
		return 2
	case "color3", "vector3":
		return 3
	case "color4", "vector4":
		return 4
	}
	return 0
}

// parse reads a value written in the document.
func (d *mxDoc) parse(e *mxElem) *mxValue {
	text, typ := e.attrs["value"], e.attrs["type"]
	out := &mxValue{text: text}
	n := mxSize(typ)
	if n == 0 {
		return out
	}
	if typ == "boolean" {
		v := 0.0
		if strings.TrimSpace(text) == "true" {
			v = 1
		}
		out.c = []*mxExpr{d.num(v)}
		return out
	}
	fields := strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' })
	for i := range n {
		v := 0.0
		if i < len(fields) {
			x, err := strconv.ParseFloat(fields[i], 64)
			if err != nil || math.Abs(x) > math.MaxFloat32 || math.IsNaN(x) {
				d.fail("%s: the value %q is not a %s", e.path(), text, typ)
			} else {
				v = x
			}
		} else {
			d.fail("%s: the value %q is not a %s", e.path(), text, typ)
		}
		out.c = append(out.c, d.num(v))
	}
	if strings.HasPrefix(typ, "color") {
		out.c = d.convertColor(e, out.c, e.inherited("colorspace"))
	}
	return out
}

func (d *mxDoc) fail(format string, args ...any) {
	if d.err == nil {
		d.err = corrupt(format, args...)
	}
}

// Colour spaces, by the names that MaterialX and OpenColorIO's ACES
// configurations use. The transfer function is undone first.
const (
	mxLinear = iota
	mxSRGB
	mxGamma22
	mxGamma18
	mxRec709
)

func mxColorSpace(name string) (transfer int, primaries string, ok bool) {
	switch name {
	case "", "lin_rec709", "lin_rec709_scene", "lin_srgb", "none", "raw", "Raw", "data":
		return mxLinear, "", true
	case "srgb_texture", "srgb_rec709_scene", "srgb_rec709_display", "sRGB":
		return mxSRGB, "", true
	case "gamma22", "g22_rec709", "g22_rec709_scene":
		return mxGamma22, "", true
	case "gamma18", "g18_rec709", "g18_rec709_scene":
		return mxGamma18, "", true
	case "rec709_display":
		return mxRec709, "", true
	case "acescg", "lin_ap1", "lin_ap1_scene", "ACEScg":
		return mxLinear, "ap1", true
	case "g22_ap1", "g22_ap1_scene":
		return mxGamma22, "ap1", true
	case "lin_displayp3", "lin_p3d65", "lin_p3d65_scene":
		return mxLinear, "p3", true
	case "srgb_displayp3", "srgb_p3d65_scene":
		return mxSRGB, "p3", true
	case "adobergb":
		return mxGamma22, "adobe", true
	case "lin_adobergb":
		return mxLinear, "adobe", true
	}
	return mxLinear, "", false
}

// mxPrimaries turn a linear colour into linear Rec. 709 with a white of D65.
// The first adapts the white of ACES by Bradford's method.
var mxPrimaries = map[string][3][3]float64{
	"ap1":   {{1.7050510, -0.6217921, -0.0832589}, {-0.1302564, 1.1408047, -0.0105483}, {-0.0240034, -0.1289690, 1.1529724}},
	"p3":    {{1.2249402, -0.2249402, 0}, {-0.0420570, 1.0420570, 0}, {-0.0196376, -0.0786361, 1.0982736}},
	"adobe": {{1.3983557, -0.3983557, 0}, {0, 1, 0}, {0, -0.0429290, 1.0429290}},
}

func mxDecode(transfer int, v float64) float64 {
	switch transfer {
	case mxSRGB:
		if v <= .04045 {
			return v / 12.92
		}
		return math.Pow((v+.055)/1.055, 2.4)
	case mxGamma22:
		return math.Pow(max(v, 0), 2.2)
	case mxGamma18:
		return math.Pow(max(v, 0), 1.8)
	case mxRec709:
		return math.Pow(max(v, 0), 2.4)
	}
	return v
}

// convertColor turns constants of a colour space into the engine's.
func (d *mxDoc) convertColor(e *mxElem, c []*mxExpr, space string) []*mxExpr {
	transfer, primaries, ok := mxColorSpace(space)
	if !ok {
		d.warn(MaterialXInput, e, "Use srgb_texture, lin_rec709 or acescg.", "the colour space %q is not known and is read as linear", space)
	}
	for i := range min(3, len(c)) {
		c[i] = d.num(mxDecode(transfer, c[i].k))
	}
	return d.primaries(c, primaries)
}

func (d *mxDoc) primaries(c []*mxExpr, name string) []*mxExpr {
	m, ok := mxPrimaries[name]
	if !ok || len(c) < 3 {
		return c
	}
	out := append([]*mxExpr(nil), c...)
	for i, row := range m {
		out[i] = d.max(d.num(0), d.dot([]*mxExpr{d.num(row[0]), d.num(row[1]), d.num(row[2])}, c[:3]))
	}
	return out
}

// connection follows an input or an output, wherever its value is from. It
// returns nil if the document gives it none.
func (d *mxDoc) connection(s *mxScope, e *mxElem) *mxValue {
	if e == nil {
		return nil
	}
	if name := e.attrs["interfacename"]; name != "" {
		if s.caller != nil {
			if v := d.connection(s.outer, s.caller.inputs[name]); v != nil {
				return swizzled(d, e, v)
			}
		}
		if s.def != nil && s.def.inputs[name] != nil {
			if v := d.parsedDefault(s.def.inputs[name]); v != nil {
				return swizzled(d, e, v)
			}
		}
	}
	output := e.attrs["output"]
	if name := e.attrs["nodegraph"]; name != "" {
		g, outer := d.findGraph(s, name)
		if g == nil {
			d.fail("%s: no node graph %q", e.path(), name)
			return nil
		}
		return swizzled(d, e, d.graph(outer, g, g, nil, output))
	}
	if name := e.attrs["nodename"]; name != "" {
		n := s.graph.named[name]
		if n == nil {
			d.fail("%s: no node %q", e.path(), name)
			return nil
		}
		if n.tag == "nodegraph" {
			return swizzled(d, e, d.graph(s, n, n, nil, output))
		}
		return swizzled(d, e, d.node(s, n, output))
	}
	if output != "" && e.tag == "input" {
		if o := s.graph.named[output]; o != nil && o.tag == "output" {
			return swizzled(d, e, d.connection(s, o))
		}
	}
	if _, ok := e.attrs["value"]; ok {
		return d.parse(e)
	}
	return nil
}

func (d *mxDoc) parsedDefault(e *mxElem) *mxValue {
	if _, ok := e.attrs["value"]; ok {
		return d.parse(e)
	}
	if prop := e.attrs["defaultgeomprop"]; prop != "" {
		return d.geomprop(e, prop)
	}
	return nil
}

// findGraph looks for a node graph beside the scope's nodes and further out.
func (d *mxDoc) findGraph(s *mxScope, name string) (*mxElem, *mxScope) {
	for ; s != nil; s = s.outer {
		if g := s.graph.named[name]; g != nil && g.tag == "nodegraph" {
			return g, s
		}
	}
	return nil, nil
}

// swizzled applies the channels attribute of MaterialX 1.38.
func swizzled(d *mxDoc, e *mxElem, v *mxValue) *mxValue {
	if ch := e.attrs["channels"]; ch != "" && v != nil {
		return d.swizzle(e, v, ch)
	}
	return v
}

func (d *mxDoc) swizzle(e *mxElem, v *mxValue, channels string) *mxValue {
	out := &mxValue{}
	for _, r := range channels {
		i := strings.IndexRune("rgba", r)
		if i < 0 {
			i = strings.IndexRune("xyzw", r)
		}
		switch {
		case r == '0' || r == '1':
			out.c = append(out.c, d.num(float64(r-'0')))
		case i >= 0 && i < len(v.c):
			out.c = append(out.c, v.c[i])
		case i >= 0 && len(v.c) == 1:
			out.c = append(out.c, v.c[0])
		default:
			d.fail("%s: no channel %q", e.path(), r)
			return v
		}
	}
	return out
}

func (d *mxDoc) scope(outer *mxScope, g, caller, def *mxElem) *mxScope {
	k := mxMemo{scope: outer.id, node: caller, output: g.name()}
	if s := d.scopes[k]; s != nil {
		return s
	}
	s := &mxScope{graph: g, caller: caller, outer: outer, def: def, id: len(d.scopes) + 1, depth: outer.depth + 1}
	d.scopes[k] = s
	return s
}

// graph gives an output of a node graph. caller holds the graph's inputs.
func (d *mxDoc) graph(outer *mxScope, g, caller, def *mxElem, output string) *mxValue {
	if outer.depth > mxMaxDepth {
		d.fail("%s: node graphs are nested too deep", g.path())
		return nil
	}
	s, out := d.scope(outer, g, caller, def), d.output(g, output)
	if out == nil {
		return nil
	}
	k := mxMemo{scope: s.id, node: out}
	if d.busy[k] {
		d.fail("%s: a cycle of node graphs", out.path())
		return nil
	}
	if len(d.busy) > 1000 {
		d.fail("%s: the graph is too large", out.path())
		return nil
	}
	d.busy[k] = true
	defer delete(d.busy, k)
	return d.connection(s, out)
}

func (d *mxDoc) output(g *mxElem, output string) *mxElem {
	var first *mxElem
	for _, c := range g.children {
		if c.tag == "output" && (output == "" || c.name() == output) {
			return c
		}
		if c.tag == "output" && first == nil {
			first = c
		}
	}
	if first == nil {
		d.fail("%s: no output %q", g.path(), output)
	}
	return first
}

// implementation finds the node graph of a node that the document defines.
func (d *mxDoc) implementation(n *mxElem) (g, def *mxElem) {
	for _, c := range d.root.children {
		if c.tag != "nodedef" || c.attrs["node"] != n.tag {
			continue
		}
		if want := n.attrs["nodedef"]; want != "" && want != c.name() {
			continue
		}
		if out := d.output(c, ""); out != nil && n.attrs["type"] != "multioutput" && n.attrs["type"] != out.attrs["type"] {
			continue
		}
		for _, g := range d.root.children {
			if g.tag == "nodegraph" && g.attrs["nodedef"] == c.name() {
				return g, c
			}
			if g.tag == "implementation" && g.attrs["nodedef"] == c.name() && d.root.named[g.attrs["nodegraph"]] != nil {
				return d.root.named[g.attrs["nodegraph"]], c
			}
		}
	}
	return nil, nil
}

// node gives an output of a node. It never returns nil unless the document
// is broken.
func (d *mxDoc) node(s *mxScope, n *mxElem, output string) *mxValue {
	k := mxMemo{s.id, n, output}
	if v := d.memo[k]; v != nil {
		return v
	}
	if d.busy[k] {
		d.fail("%s: a cycle of nodes", n.path())
	}
	if len(d.all) > mxMaxExprs || len(d.scopes) > mxMaxScopes || len(d.busy) > 1000 {
		d.fail("%s: the graph is too large", n.path())
	}
	if d.err != nil {
		return nil
	}
	d.busy[k] = true
	defer delete(d.busy, k)
	var v *mxValue
	if n.tag == "output" {
		v = d.connection(s, n)
	} else if g, def := d.implementation(n); g != nil {
		sc := d.scope(s, g, n, def)
		if sc.depth > mxMaxDepth {
			d.fail("%s: node graphs are nested too deep", n.path())
			return nil
		}
		v = d.connection(sc, d.output(g, output))
	} else {
		c := &mxCall{mxDoc: d, s: s, n: n, size: mxSize(n.attrs["type"]), output: output}
		v = c.eval()
	}
	if v == nil {
		v = d.constant(make([]float64, max(1, mxSize(n.attrs["type"])))...)
	}
	d.memo[k] = v
	return v
}
