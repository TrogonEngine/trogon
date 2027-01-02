package screen

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"text/scanner"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Pos is a place in a screen file. Lines and columns count from 1.
type Pos struct{ Line, Column int }

// Error is a mistake in a screen file.
type Error struct {
	File string
	Pos  Pos
	Msg  string
}

func (e *Error) Error() string {
	at := fmt.Sprintf("%d:%d: %s", e.Pos.Line, e.Pos.Column, e.Msg)
	if e.File == "" {
		return at
	}
	return e.File + ":" + at
}

// File is a parsed screen file. Together with [Format] it keeps every
// comment, so a tool can change a file that people also edit by hand.
type File struct {
	Before []string // comments above the widget; "" is a blank line
	Root   *Node
	After  string   // comment on the line of the last brace
	End    []string // comments below it
}

// Node is a widget: a type and what stands between its braces.
type Node struct {
	Type    string
	Pos     Pos
	Open    string // comment on the line of the opening brace
	Items   []*Item
	End     []string // comments above the closing brace
	OneLine bool     // written on one line
}

// Item is one entry of a [Node]: a value, a property or a child.
type Item struct {
	Before []string // comments above it; "" is a blank line
	Pos    Pos
	Name   string // of a value or a property
	// Property marks a declaration, "property hp: 1". Its Value is the
	// default, or the zero Value if there is none.
	Property bool
	Value    Value
	Child    *Node  // nil for a value or a property
	When     *When  // instead of all that: values for some sizes of the screen
	After    string // comment on the same line
}

// When are values that a widget has only while all tests hold. They replace
// those outside, and of several blocks that apply the last one wins.
type When struct {
	Tests  []Test
	Values *Node // its Type is empty, and it has no children
}

// Test compares the size of the screen: "width < 600", or the word portrait
// or landscape alone.
type Test struct {
	Name string // width, height, portrait or landscape
	Op   string // <, <=, > or >=; "" for a word alone
	Num  Value
}

func (t Test) String() string {
	if t.Op == "" {
		return t.Name
	}
	return t.Name + " " + t.Op + " " + t.Num.String()
}

// Holds reports whether the test is true for a size in points.
func (t Test) Holds(size geometry.Size) bool {
	v := size.Width
	switch t.Name {
	case "portrait":
		return size.Width < size.Height
	case "landscape":
		return size.Width >= size.Height
	case "height": //nolint:goconst // names of properties
		v = size.Height
	}
	n := float32(t.Num.Num())
	switch t.Op {
	case "<":
		return v < n
	case "<=":
		return v <= n
	case ">":
		return v > n
	}
	return v >= n
}

// Holds reports whether all tests are true for a size in points.
func (w *When) Holds(size geometry.Size) bool {
	return !slices.ContainsFunc(w.Tests, func(t Test) bool { return !t.Holds(size) })
}

func (w *When) head() string {
	all := make([]string, len(w.Tests))
	for i, t := range w.Tests {
		all[i] = t.String()
	}
	return "when " + strings.Join(all, " and ")
}

// ValueKind tells what a [Value] is.
type ValueKind uint8

// Kinds of values.
const (
	NoValue ValueKind = iota
	Number            // 12.5
	String            // "text"
	Name              // fill, true, player.hp
	List              // [1, 2]
	Percent           // 50%
)

// Value is the right side of "name: value".
type Value struct {
	Kind ValueKind
	Text string // as written; of a String, what is between the quotes, unescaped
	List []Value
	Pos  Pos
}

// Num returns the value of a Number, and 50 for the Percent "50%".
func (v Value) Num() float64 {
	f, _ := strconv.ParseFloat(strings.TrimSuffix(v.Text, "%"), 64)
	return f
}

// String returns the value as a screen file has it.
func (v Value) String() string {
	switch v.Kind {
	case String:
		return quote(v.Text)
	case List:
		parts := make([]string, len(v.List))
		for i, e := range v.List {
			parts[i] = e.String()
		}
		return "[" + strings.Join(parts, ", ") + "]"
	}
	return v.Text
}

// quote escapes only what would not read back, so that accents and other
// scripts stay readable.
func quote(s string) string {
	return strconv.QuoteToGraphic(s)
}

// NumberValue, StringValue and NameValue make values for [Node.Set].
func NumberValue(f float64) Value {
	return Value{Kind: Number, Text: strconv.FormatFloat(f, 'f', -1, 64)}
}

// StringValue returns a quoted text.
func StringValue(s string) Value { return Value{Kind: String, Text: s} }

// NameValue returns a name such as fill, true or player.hp.
func NameValue(s string) Value { return Value{Kind: Name, Text: s} }

// ColorValue returns a color as a file has it, such as "#ff8800".
func ColorValue(c widget.Color) Value {
	part := func(v float32) int { return int(min(max(v, 0), 1)*255 + .5) }
	s := fmt.Sprintf("#%02x%02x%02x", part(c.R), part(c.G), part(c.B))
	if a := part(c.A); a < 255 {
		s += fmt.Sprintf("%02x", a)
	}
	return StringValue(s)
}

// maxDepth bounds how deep widgets and lists nest, so that a broken file
// cannot exhaust the stack.
const maxDepth = 200

var lineEnds = strings.NewReplacer("\r\n", "\n", "\r", "\n")

type parser struct {
	s     scanner.Scanner
	tok   rune
	text  string
	pos   Pos
	line  int // where the previous token ended
	depth int
	err   *Error

	// Comments since the last item took them: those on the line of the
	// token before them, and those on lines of their own.
	same, own []string
}

// Parse reads a screen file. name is only used in errors.
func Parse(name, src string) (*File, error) {
	p := &parser{}
	p.s.Init(strings.NewReader(lineEnds.Replace(src)))
	p.s.Mode = scanner.ScanIdents | scanner.ScanFloats | scanner.ScanStrings | scanner.ScanComments
	p.s.Error = func(s *scanner.Scanner, msg string) {
		at := s.Position
		if !at.IsValid() {
			at = s.Pos()
		}
		p.failf(Pos{at.Line, at.Column}, "%s", msg)
	}
	p.next()
	f := &File{Before: p.above(true)}
	pos, typ := p.pos, p.text
	p.want(scanner.Ident, "a widget such as Column")
	f.Root = p.node(typ, pos)
	f.After = p.beside()
	if p.tok != scanner.EOF {
		p.failf(p.pos, "a screen has one widget at the top, so %s must go inside %s", p.found(), typ)
	}
	f.End = trimBlank(p.above(false))
	if p.err != nil {
		p.err.File = name
		return nil, p.err
	}
	return f, nil
}

func (p *parser) failf(pos Pos, format string, args ...any) {
	if p.err == nil {
		p.err = &Error{Pos: pos, Msg: fmt.Sprintf(format, args...)}
	}
}

func (p *parser) found() string {
	if p.tok == scanner.EOF {
		return "the end of the file"
	}
	return p.text
}

// next moves to the next token and collects the comments before it.
func (p *parser) next() {
	if p.err != nil {
		p.tok = scanner.EOF // the rest of the file would only add noise
		return
	}
	p.line = p.pos.Line + strings.Count(p.text, "\n")
	end := p.line
	for {
		p.tok = p.s.Scan()
		p.text, p.pos = p.s.TokenText(), Pos{p.s.Line, p.s.Column}
		if p.tok == scanner.EOF {
			at := p.s.Pos()
			p.pos = Pos{at.Line, at.Column}
		}
		if p.pos.Line > end+1 && end > 0 && (len(p.own) == 0 || p.own[len(p.own)-1] != "") {
			p.own = append(p.own, "")
		}
		if p.tok != scanner.Comment {
			return
		}
		text := strings.TrimRight(p.text, " \t")
		if p.pos.Line == end && len(p.own) == 0 {
			p.same = append(p.same, text)
		} else {
			p.own = append(p.own, text)
		}
		end = p.pos.Line + strings.Count(p.text, "\n")
	}
}

// beside takes the comments on the line of what was just read.
func (p *parser) beside() string {
	if p.pos.Line == p.line && p.tok != scanner.EOF && p.tok != ';' && p.tok != '}' {
		return "" // they stand before something else on the same line
	}
	c := strings.Join(p.same, " ")
	p.same = nil
	return c
}

// above takes the comments before the current token. The first entry of a
// block has no blank line before it.
func (p *parser) above(first bool) []string {
	c := slices.Concat(p.same, p.own)
	p.same, p.own = nil, nil
	for first && len(c) > 0 && c[0] == "" {
		c = c[1:]
	}
	if len(c) == 0 {
		return nil
	}
	return c
}

func trimBlank(c []string) []string {
	for len(c) > 0 && c[len(c)-1] == "" {
		c = c[:len(c)-1]
	}
	return c
}

func (p *parser) want(tok rune, what string) bool {
	if p.tok != tok {
		p.failf(p.pos, "expected %s, found %s", what, p.found())
		return false
	}
	p.next()
	return true
}

func (p *parser) deeper(pos Pos) bool {
	p.depth++
	if p.depth > maxDepth {
		p.failf(pos, "nested more than %d deep", maxDepth)
		return false
	}
	return true
}

func (p *parser) node(typ string, pos Pos) *Node {
	n := &Node{Type: typ, Pos: pos}
	defer func() { p.depth-- }()
	if !p.deeper(pos) || !p.want('{', "{ after "+typ) {
		return n
	}
	if p.pos.Line != p.line {
		n.Open = p.beside()
	}
	for p.tok != '}' && p.err == nil {
		if p.tok == scanner.EOF {
			p.failf(pos, "%s has no closing }", typ)
			return n
		}
		n.Items = append(n.Items, p.item(len(n.Items) == 0))
	}
	n.End = trimBlank(p.above(len(n.Items) == 0))
	n.OneLine = p.pos.Line == pos.Line
	p.want('}', "}")
	return n
}

func (p *parser) item(first bool) *Item {
	it := &Item{Before: p.above(first), Pos: p.pos}
	name := p.text
	if !p.want(scanner.Ident, "a name") {
		return it
	}
	if name == "property" && p.tok == scanner.Ident {
		it.Property, name = true, p.text
		p.next()
	}
	switch {
	case name == "when" && !it.Property && p.tok == scanner.Ident:
		it.When = p.when(it.Pos)
	case p.tok == ':':
		it.Name = name
		line := p.pos.Line
		p.next()
		if p.pos.Line != line || p.tok == '}' || p.tok == ';' {
			p.failf(it.Pos, "%s has no value", name)
			return it
		}
		it.Value = p.value()
	case it.Property:
		it.Name = name
	case p.tok == '{':
		it.Child = p.node(name, it.Pos)
	default:
		p.failf(p.pos, "expected : or { after %s, found %s", name, p.found())
		return it
	}
	it.After = p.beside()
	if p.tok == ';' {
		p.next()
		if c := p.beside(); it.After == "" {
			it.After = c
		} else if c != "" {
			it.After += " " + c
		}
	} else if p.pos.Line == p.line && p.tok != '}' && p.tok != scanner.EOF {
		p.failf(p.pos, "expected ; or a new line, found %s", p.found())
	}
	return it
}

func (p *parser) when(pos Pos) *When {
	w := &When{}
	for {
		t := Test{Name: p.text}
		at := p.pos
		if !p.want(scanner.Ident, "width, height, portrait or landscape") {
			return w
		}
		switch t.Name {
		case "width", "height": //nolint:goconst // names of properties
			if t.Op = p.text; p.tok != '<' && p.tok != '>' {
				p.failf(p.pos, "expected < or > after %s, found %s", t.Name, p.found())
				return w
			}
			p.next()
			if p.tok == '=' {
				t.Op += "="
				p.next()
			}
			if t.Num = p.value(); p.err == nil && t.Num.Kind != Number {
				p.failf(t.Num.Pos, "%s is compared with a number, such as 600", t.Name)
			}
		case "portrait", "landscape":
		default:
			p.failf(at, "when takes width, height, portrait or landscape, not %s", t.Name)
		}
		if w.Tests = append(w.Tests, t); p.tok != scanner.Ident || p.text != "and" || p.err != nil {
			break
		}
		p.next()
	}
	w.Values = p.node("when", pos)
	w.Values.Type = ""
	for _, it := range w.Values.Items {
		switch {
		case it.Child != nil || it.When != nil:
			p.failf(it.Pos, "when has only values, such as gap: 8; for other widgets give them visible")
		case it.Property:
			p.failf(it.Pos, "a property is declared outside of when")
		case it.Name == "id":
			p.failf(it.Pos, "a widget has the same id at all sizes")
		}
	}
	return w
}

func (p *parser) value() Value {
	v := Value{Text: p.text, Pos: p.pos}
	switch p.tok {
	case scanner.Int, scanner.Float:
		v.Kind = Number
		p.number(v)
		p.next()
		if p.tok == '%' {
			v.Kind, v.Text = Percent, v.Text+"%"
			p.next()
		}
	case '-':
		v.Kind = Number
		p.next()
		v.Text += p.text
		if p.tok != scanner.Int && p.tok != scanner.Float {
			p.failf(v.Pos, "expected a number after -, found %s", p.found())
			break
		}
		p.number(v)
		p.next()
	case scanner.String:
		v.Kind = String
		s, err := strconv.Unquote(p.text)
		if err != nil {
			p.failf(p.pos, "%s is not a valid text", p.text)
		}
		v.Text = s
		p.next()
	case scanner.Ident:
		v.Kind = Name
		p.next()
		for p.tok == '.' {
			p.next()
			v.Text += "." + p.text
			p.want(scanner.Ident, "a name after .")
		}
	case '[':
		v.Kind, v.Text = List, ""
		if !p.deeper(p.pos) {
			break
		}
		p.next()
		for p.tok != ']' && p.err == nil {
			v.List = append(v.List, p.value())
			if p.tok != ',' {
				break
			}
			p.next()
		}
		p.want(']', ", or ]")
		p.depth--
	case '\'':
		p.failf(p.pos, `write text in double quotes: "like this"`)
	default:
		p.failf(p.pos, "expected a value, found %s", p.found())
	}
	return v
}

// number rejects what Go reads as a number but nobody writes in a layout,
// such as 0x1p4 and 1e999.
func (p *parser) number(v Value) {
	if strings.Trim(v.Text, "-.0123456789") != "" {
		p.failf(v.Pos, "%s is not a plain number", v.Text)
	}
}

// maxLine is how long a widget on one line may get before Format breaks it.
const maxLine = 100

// Format returns the file in the one standard layout. Reading the result
// gives the same file, comments included.
func Format(f *File) string {
	var b strings.Builder
	lines(&b, f.Before, "")
	writeNode(&b, f.Root, 0)
	comment(&b, f.After)
	b.WriteByte('\n')
	lines(&b, f.End, "")
	return b.String()
}

func lines(b *strings.Builder, all []string, indent string) {
	for _, c := range all {
		if c != "" {
			b.WriteString(indent + c)
		}
		b.WriteByte('\n')
	}
}

func comment(b *strings.Builder, c string) {
	if c != "" {
		b.WriteString(" " + c)
	}
}

func writeNode(b *strings.Builder, n *Node, depth int) {
	in := strings.Repeat("    ", depth)
	if s, ok := oneLine(n); ok && len(in)+len(s) <= maxLine {
		b.WriteString(s)
		return
	}
	b.WriteString(n.Type + " {")
	comment(b, n.Open)
	b.WriteByte('\n')
	for i, it := range n.Items {
		above := it.Before
		for i == 0 && len(above) > 0 && above[0] == "" {
			above = above[1:]
		}
		lines(b, above, in+"    ")
		b.WriteString(in + "    ")
		switch {
		case it.Child != nil:
			writeNode(b, it.Child, depth+1)
		case it.When != nil:
			writeNode(b, it.When.node(), depth+1)
		default:
			b.WriteString(it.text())
		}
		comment(b, it.After)
		b.WriteByte('\n')
	}
	lines(b, n.End, in+"    ")
	b.WriteString(in + "}")
}

// node returns the block as a node whose type is what stands before the brace.
func (w *When) node() *Node {
	n := *w.Values
	n.Type = w.head()
	return &n
}

// text returns a value or a property.
func (it *Item) text() string {
	s := it.Name
	if it.Property {
		s = "property " + s
	}
	if it.Value.Kind != NoValue {
		s += ": " + it.Value.String()
	}
	return s
}

// oneLine returns a widget on one line, if it is written so and has no
// comments. An empty widget always is.
func oneLine(n *Node) (string, bool) {
	if n.Open != "" || len(n.End) > 0 {
		return "", false
	}
	if len(n.Items) == 0 {
		return n.Type + " {}", true
	}
	if !n.OneLine {
		return "", false
	}
	parts := make([]string, len(n.Items))
	for i, it := range n.Items {
		if it.After != "" || len(it.Before) > 0 {
			return "", false
		}
		child := it.Child
		if it.When != nil {
			child = it.When.node()
		}
		if child == nil {
			parts[i] = it.text()
			continue
		}
		s, ok := oneLine(child)
		if !ok {
			return "", false
		}
		parts[i] = s
	}
	return n.Type + " { " + strings.Join(parts, "; ") + " }", true
}
