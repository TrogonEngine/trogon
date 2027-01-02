package screen

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Path is the place of a widget in a file: which child to take at each
// level, starting below the outermost widget. Unlike a *Node, it still means
// something after the file was read again.
type Path []int

// WrapRoot puts the current root inside a container. Property declarations
// describe the whole file and stay on the new root.
func (f *File) WrapRoot(container string) *Node {
	outer := &Node{Type: container}
	var keep []*Item
	for _, it := range f.Root.Items {
		if it.Property {
			outer.Items = append(outer.Items, it)
		} else {
			keep = append(keep, it)
		}
	}
	f.Root.Items = keep
	outer.Insert(0, f.Root)
	f.Root = outer
	return outer
}

// Kids returns the widgets inside a node.
func (n *Node) Kids() []*Node {
	var kids []*Node
	for _, it := range n.Items {
		if it.Child != nil {
			kids = append(kids, it.Child)
		}
	}
	return kids
}

func (n *Node) item(name string) *Item {
	for _, it := range n.Items {
		if it.Child == nil && it.When == nil && !it.Property && it.Name == name {
			return it
		}
	}
	return nil
}

// Get returns the value of a property, whose Kind is [NoValue] if the node
// does not set it.
func (n *Node) Get(name string) Value {
	if it := n.item(name); it != nil {
		return it.Value
	}
	return Value{}
}

// Set changes a property, or adds it after the others. An id comes first.
// A NoValue removes the property and preserves preceding comments.
func (n *Node) Set(name string, v Value) {
	if v.Kind == NoValue {
		n.Unset(name)
		return
	}
	if it := n.item(name); it != nil {
		it.Value = v
		return
	}
	at := 0
	if name != "id" {
		for i, it := range n.Items {
			if it.Child == nil && it.When == nil {
				at = i + 1
			}
		}
	}
	n.Items = slices.Insert(n.Items, at, &Item{Name: name, Value: v})
}

// SetWhen edits a property in one of the node's conditional blocks.
// Removing the last value also removes the block unless it carries comments.
func (n *Node) SetWhen(w *When, name string, v Value) {
	w.Values.Set(name, v)
	if len(w.Values.Items) == 0 && len(w.Values.End) == 0 {
		n.Items = slices.DeleteFunc(n.Items, func(it *Item) bool { return it.When == w && len(it.Before) == 0 })
	}
}

// Unset removes a property. Comments above it stay.
func (n *Node) Unset(name string) {
	if i := slices.Index(n.Items, n.item(name)); i >= 0 {
		n.take(i)
	}
}

// take removes an item and leaves the comments above it to the next one.
func (n *Node) take(i int) {
	it := n.Items[i]
	n.Items = slices.Delete(n.Items, i, i+1)
	if len(trimBlank(slices.Clone(it.Before))) == 0 {
		return
	}
	if i < len(n.Items) {
		n.Items[i].Before = append(it.Before, n.Items[i].Before...)
	} else {
		n.End = append(it.Before, n.End...)
	}
	it.Before = nil
}

// at returns where in Items the child with an index stands, or should.
func (n *Node) at(index int) int {
	last := len(n.Items)
	for i, it := range n.Items {
		if it.Child == nil {
			continue
		}
		if index == 0 {
			return i
		}
		index--
		last = i + 1
	}
	return last
}

// Insert puts a widget before the child with the given index, or after the
// last one.
func (n *Node) Insert(index int, child *Node) {
	n.insert(index, &Item{Child: child})
}

func (n *Node) insert(index int, it *Item) {
	n.Items = slices.Insert(n.Items, n.at(max(0, index)), it)
	if len(n.Kids()) > 1 || !it.Child.OneLine {
		n.OneLine = false
	}
}

// Walk calls fn for a node and everything in it, until fn returns false.
func (n *Node) Walk(fn func(*Node) bool) bool {
	if !fn(n) {
		return false
	}
	for _, kid := range n.Kids() {
		if !kid.Walk(fn) {
			return false
		}
	}
	return true
}

// Clone returns a copy that shares nothing with the node.
func (n *Node) Clone() *Node {
	c := *n
	c.End = slices.Clone(n.End)
	c.Items = make([]*Item, len(n.Items))
	for i, it := range n.Items {
		x := *it
		x.Before, x.Value.List = slices.Clone(it.Before), slices.Clone(it.Value.List)
		if it.Child != nil {
			x.Child = it.Child.Clone()
		}
		if it.When != nil {
			x.When = &When{Tests: slices.Clone(it.When.Tests), Values: it.When.Values.Clone()}
		}
		c.Items[i] = &x
	}
	return &c
}

// String returns the node as a screen file has it, for example for the
// clipboard. [Parse] reads it back.
func (n *Node) String() string {
	var b strings.Builder
	writeNode(&b, n, 0)
	return b.String()
}

// At returns the node at a path, or nil.
func (f *File) At(p Path) *Node {
	n := f.Root
	for _, i := range p {
		kids := n.Kids()
		if i < 0 || i >= len(kids) {
			return nil
		}
		n = kids[i]
	}
	return n
}

// PathOf returns the path of a node. ok is false if it is not in the file.
func (f *File) PathOf(n *Node) (p Path, ok bool) {
	var find func(at *Node, p Path) bool
	var found Path
	find = func(at *Node, p Path) bool {
		if at == n {
			found = slices.Clone(p)
			return true
		}
		for i, kid := range at.Kids() {
			if find(kid, append(p, i)) {
				return true
			}
		}
		return false
	}
	ok = find(f.Root, Path{})
	return found, ok
}

// Parent returns the node around n and the index of n in it, or nil for the
// outermost one.
func (f *File) Parent(n *Node) (parent *Node, index int) {
	p, ok := f.PathOf(n)
	if !ok || len(p) == 0 {
		return nil, 0
	}
	return f.At(p[:len(p)-1]), p[len(p)-1]
}

// Remove takes a widget out of the file. The outermost one cannot go.
func (f *File) Remove(n *Node) bool {
	parent, index := f.Parent(n)
	if parent == nil {
		return false
	}
	parent.take(parent.at(index))
	return true
}

// Move puts a widget before the child of to with the given index, as they
// are numbered before the move. It stays where it is, and Move returns
// false, if to is inside it. Comments above and beside it move along.
func (f *File) Move(n, to *Node, index int) bool {
	from, i := f.Parent(n)
	if from == nil || !n.Walk(func(x *Node) bool { return x != to }) {
		return false
	}
	if from == to && i < index {
		index--
	}
	at := from.at(i)
	it := from.Items[at]
	from.Items = slices.Delete(from.Items, at, at+1)
	to.insert(index, it)
	return true
}

// ParseValue reads one value, such as a number, a "text", a name or a list.
func ParseValue(src string) (Value, error) {
	f, err := Parse("", "X { v: "+src+"\n}")
	if err != nil || len(f.Root.Items) != 1 || f.Root.Items[0].Value.Kind == NoValue || f.End != nil {
		return Value{}, fmt.Errorf("%s is not a value", strconv.Quote(src))
	}
	return f.Root.Items[0].Value, nil
}
