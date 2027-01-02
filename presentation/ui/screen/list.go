package screen

import (
	"hash/maphash"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Items are the rows of a List: for each, its values and actions by name.
// The widget in the List uses them as item.name. Give the program's value
// either these or a signal of them, and set the signal to show others.
type Items = []map[string]any

// itemPrefix starts the names that belong to a row of a List.
const itemPrefix = "item."

func itemsSignal(v any) (state.ReadonlySignal[Items], bool) {
	switch v := v.(type) {
	case state.ReadonlySignal[Items]:
		return v, true
	case Items:
		return state.NewSignal(v).AsReadonly(), true
	}
	return nil, false
}

// value returns what the program has for a name, in the row of a List that
// the name is used in. loose is whether one that is missing is no mistake.
func (b *builder) value(v bound) (data any, ok, loose bool) {
	name, item := strings.CutPrefix(v.Text, itemPrefix)
	if item && v.in != nil && v.in.item != nil {
		data, ok = v.in.item[name]
		return data, ok, b.Data.Preview || v.in.loose
	}
	data, ok = b.Data.Values[v.Text]
	return data, ok, b.Data.Preview
}

// action is like value. The action of a row is looked up when it is done,
// as a row that is kept for an equal item takes that item's actions.
func (b *builder) action(v bound) (do func(), ok, loose bool) {
	if item, found := strings.CutPrefix(v.Text, itemPrefix); found && v.in != nil && v.in.item != nil {
		in := v.in
		if _, ok = in.item[item].(func()); ok {
			do = func() {
				if do, ok := in.item[item].(func()); ok {
					do()
				}
			}
		}
		return do, ok, b.Data.Preview || v.in.loose
	}
	do, ok = b.Data.Actions[v.Text]
	return do, ok, b.Data.Preview
}

// names returns the names of values or of actions, to suggest one.
func (b *builder) names(v bound, actions bool) []string {
	var all []string
	if v.in != nil {
		for name, x := range v.in.item {
			if _, ok := x.(func()); ok == actions {
				all = append(all, itemPrefix+name)
			}
		}
	}
	if actions {
		return append(all, slices.Collect(maps.Keys(b.Data.Actions))...)
	}
	return append(all, slices.Collect(maps.Keys(b.Data.Values))...)
}

// listRows makes the widgets of a List. When the items change, it keeps the
// rows of items with the same values, so that changing one item of many
// makes one row anew, and keeps what the others hold, such as the focus.
type listRows struct {
	a    *Args
	last []listRow // by item
}

// listRow is the row of an item, or nil if it has mistakes.
type listRow struct {
	w  widget.Widget
	in *scope // holds the item
}

func indexUnusedRows(rows []listRow, used []bool, seed maphash.Seed) map[uint64][]int {
	moved := make(map[uint64][]int)
	for j, row := range rows {
		if !used[j] && row.w != nil {
			h := itemHash(seed, row.in.item)
			moved[h] = append(moved[h], j)
		}
	}
	return moved
}

func (r *listRows) fill(items Items) []widget.Widget {
	old, next := r.last, make([]listRow, len(items))
	used := make([]bool, len(old))
	var moved map[uint64][]int // unused rows by itemHash, made at the first miss
	seed := maphash.MakeSeed()
	for i, item := range items {
		if item == nil {
			item = map[string]any{}
		}
		keep := -1
		if i < len(old) && !used[i] && old[i].w != nil && sameItem(old[i].in.item, item) {
			keep = i
		} else if len(old) > 0 {
			if moved == nil {
				moved = indexUnusedRows(old, used, seed)
			}
			h := itemHash(seed, item)
			for k, j := range moved[h] {
				if !used[j] && sameItem(old[j].in.item, item) {
					keep, moved[h] = j, slices.Delete(moved[h], k, k+1)
					break
				}
			}
		}
		if keep >= 0 {
			used[keep] = true
			next[i] = old[keep]
			next[i].in.item = item // for its actions
			continue
		}
		next[i].w, next[i].in = r.a.row(item, false)
	}
	r.last = next
	all := make([]widget.Widget, 0, len(next))
	for _, row := range next {
		if row.w != nil {
			all = append(all, row.w)
		}
	}
	return all
}

func (a *Args) row(item map[string]any, loose bool) (widget.Widget, *scope) {
	if item == nil {
		item = map[string]any{}
	}
	s := *a.in
	s.item, s.loose, s.row = item, loose, true
	return a.b.node(a.kids[0], &s, false), &s
}

// sameItem reports whether a row made for one item shows the other. Actions
// are the same if both have them: the row looks them up in its item.
func sameItem(a, b map[string]any) bool {
	if len(a) != len(b) {
		return false
	}
	for name, x := range a {
		y, ok := b[name]
		if !ok || !sameValue(x, y) {
			return false
		}
	}
	return true
}

func sameValue(x, y any) bool {
	switch x := x.(type) {
	case func():
		_, ok := y.(func())
		return ok
	case string:
		y, ok := y.(string)
		return ok && x == y
	}
	vx, vy := reflect.ValueOf(x), reflect.ValueOf(y)
	if !vx.IsValid() || !vy.IsValid() {
		return vx.IsValid() == vy.IsValid()
	}
	// Signals are the same signal. Lists and maps may have changed inside.
	return vx.Type() == vy.Type() && vx.Comparable() && vy.Comparable() && vx.Equal(vy)
}

// itemHash is the same for items that are the same, from their names and
// texts.
func itemHash(seed maphash.Seed, item map[string]any) uint64 {
	var sum uint64
	for name, v := range item { // in any order
		h := maphash.String(seed, name)
		if s, ok := v.(string); ok {
			h ^= maphash.String(seed, s) * 31
		}
		sum += h
	}
	return sum
}

func newList(a *Args) widget.Widget {
	items, known := state.ReadonlySignal[Items](state.NewSignal(Items{nil, nil, nil})), false
	if v, ok := a.data("items"); ok {
		items, known = itemsSignal(v)
	}
	if known && len(items.Get()) == 0 {
		a.row(nil, true) // so that mistakes show although there is no row
	}
	columns := a.Number("columns", 1)
	if columns < 1 || columns != float32(int(columns)) {
		a.Failf("columns", "columns must be a whole number from 1")
	}
	var content *primitives.BoxWidget
	vertical := a.Choice("direction", 0) == 0
	switch {
	case vertical && a.Has("minCellWidth"):
		content = primitives.AutoGrid(cellWidth(a))
		if a.Has("columns") {
			content.Columns(int(columns))
		}
	case vertical && columns > 1:
		content = primitives.Grid(int(columns))
	default:
		content = circle(a, primitives.Box().DirectionSignal(shape[primitives.Direction](a, "direction")))
	}
	rows := &listRows{a: a}
	return follow(align(a, box(a, content)), items, rows.fill)
}

// follower is a container that makes its children anew when a value changes.
type follower[T any] struct {
	*primitives.BoxWidget
	value   state.ReadonlySignal[T]
	fill    func(T) []widget.Widget
	changed atomic.Bool
}

func follow[T any](box *primitives.BoxWidget, value state.ReadonlySignal[T], fill func(T) []widget.Widget) *follower[T] {
	f := &follower[T]{BoxWidget: box, value: value, fill: fill}
	f.SetSelf(f)
	for _, w := range fill(value.Get()) {
		f.AddChild(w)
	}
	return f
}

// Mount starts to follow the value, which may have changed already.
func (f *follower[T]) Mount(ctx widget.Context) {
	f.BoxWidget.Mount(ctx)
	if sched := ctx.Scheduler(); sched != nil {
		f.AddBinding(state.BindToSchedulerLayoutFunc(f.value, func(T) bool { f.changed.Store(true); return true }, f, sched))
		f.changed.Store(true)
		sched.MarkDirty(f)
	}
}

// TickAnimation makes the children before the frame is laid out. The focus
// stays at its place, such as on the third slot.
func (f *follower[T]) TickAnimation(ctx widget.Context) {
	if f.changed.Swap(false) {
		f.refill(ctx)
	}
}

func (f *follower[T]) refill(ctx widget.Context) {
	place := slices.IndexFunc(focusable(f), func(w widget.Focusable) bool {
		x, ok := w.(widget.Widget)
		return ok && ctx.IsFocused(x)
	})
	setChildren(f.BoxWidget, f.fill(f.value.Get()))
	if all := focusable(f); place >= 0 && len(all) > 0 {
		if w, ok := all[min(place, len(all)-1)].(widget.Widget); ok {
			ctx.RequestFocus(w)
		}
	}
}

// setChildren makes next the children of box. Those that stay are moved, not
// taken out and put back, so they keep their state and bindings.
func setChildren(box *primitives.BoxWidget, next []widget.Widget) {
	stay := make(map[widget.Widget]bool, len(next))
	for _, w := range next {
		stay[w] = true
	}
	old := box.Children()
	if !slices.ContainsFunc(old, func(w widget.Widget) bool { return stay[w] }) {
		box.ClearChildren()
		for _, w := range next {
			box.AddChild(w)
		}
		return
	}
	for i := len(old) - 1; i >= 0; i-- {
		if !stay[old[i]] {
			box.RemoveChildAt(i)
		}
	}
	for i, w := range next {
		if box.ChildAt(i) == w {
			continue
		}
		if at := slices.Index(box.Children(), w); at > i {
			box.MoveChild(at, i)
		} else {
			box.InsertChild(i, w)
		}
	}
}

// refill makes the children of lists and pictures again, as those that were not
// shown have missed the changes.
func refill(ctx widget.Context, w widget.Widget) {
	if f, ok := w.(interface{ refill(widget.Context) }); ok {
		f.refill(ctx)
	}
	for _, c := range w.Children() {
		refill(ctx, c)
	}
}

func focusable(w widget.Widget) (all []widget.Focusable) {
	for _, c := range w.Children() {
		if f, ok := c.(widget.Focusable); ok && f.IsFocusable() {
			all = append(all, f)
		}
		all = append(all, focusable(c)...)
	}
	return all
}
