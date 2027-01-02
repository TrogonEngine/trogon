package behave

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/foundation/core"
)

// Status is how a node or a tree stands after a tick.
type Status uint8

const (
	Success Status = iota + 1
	Failure
	Running // call again next tick
)

func (s Status) String() string {
	switch s {
	case Success:
		return "success"
	case Failure:
		return "failure"
	case Running:
		return "running"
	}
	return "not started"
}

// Task is an action of one node of one tree. Run is called in each tick until
// it returns something other than Running. Stop, if set, is called instead
// when the action is stopped before that: interrupted, out of time, or by
// [Tree.Stop].
type Task[G any] struct {
	Run  func(Tick[G]) Status
	Stop func(Tick[G])
}

// Library holds the actions and conditions that trees may use, by name. G is
// what a game hands to them for the agent of the moment, usually a pointer to
// its own type.
//
// A new Library has the action "wait" (ticks, and up to spread more, drawn
// each time), the action "set" (key, value), the condition "is" (key, a bool)
// and the condition "compare" (key, op, value), where op is one of == != < <=
// > >= and the last four need an int or a float.
type Library[G any] struct {
	actions    map[string]func(*Args) Task[G]
	conditions map[string]func(*Args) func(Tick[G]) bool
}

// NewLibrary returns a library with only the actions and conditions that
// [Library] lists.
func NewLibrary[G any]() *Library[G] {
	l := &Library[G]{actions: map[string]func(*Args) Task[G]{}, conditions: map[string]func(*Args) func(Tick[G]) bool{}}
	l.ActionWith("wait", func(a *Args) Task[G] {
		ticks, spread := a.Input("ticks", 0), a.Input("spread", 0)
		return Task[G]{Run: func(t Tick[G]) Status {
			long := max(0, t.Read(ticks))
			if more := t.Read(spread); more > 0 {
				r := t.RunRand()
				long += r.IntN(more + 1)
			}
			if t.Elapsed() < uint64(long) {
				return Running
			}
			return Success
		}}
	})
	l.ActionWith("set", func(a *Args) Task[G] {
		at, kind := a.entry("key")
		value := a.constant("value", kind)
		return Task[G]{Run: func(t Tick[G]) Status {
			t.State.Board[at] = value
			return Success
		}}
	})
	l.ConditionWith("is", func(a *Args) func(Tick[G]) bool {
		key := a.Key[bool]("key")
		return func(t Tick[G]) bool { return t.State.Get(key) }
	})
	l.ConditionWith("compare", func(a *Args) func(Tick[G]) bool {
		at, kind := a.entry("key")
		value := a.constant("value", kind)
		op, _ := a.take("op").(string)
		if op != "==" && op != "!=" {
			if !slices.Contains([]string{"<", "<=", ">", ">="}, op) {
				a.fail(`argument "op" must be one of == != < <= > >=`)
			} else if kind != 0 && kind != core.KindInt && kind != core.KindFloat64 {
				a.fail(fmt.Sprintf("op %s needs an int or a float, not a value of type %s", op, typeName(kind)))
			}
		}
		return func(t Tick[G]) bool { return compare(t.State.Board[at], op, value) }
	})
	return l
}

func compare(a core.Value, op string, b core.Value) bool {
	switch {
	case a.Kind() == core.KindInt:
		return ordered(a.Int(), op, b.Int())
	case a.Kind() == core.KindFloat64:
		return ordered(a.Float64(), op, b.Float64())
	case op == "==":
		return a == b
	}
	return a != b
}

func ordered[T int64 | float64](a T, op string, b T) bool {
	switch op {
	case "==":
		return a == b
	case "!=":
		return a != b
	case "<":
		return a < b
	case "<=":
		return a <= b
	case ">":
		return a > b
	}
	return a >= b
}

// Action registers an action without arguments. It panics, as the other three
// do, if the name is empty or taken.
func (l *Library[G]) Action(name string, run func(Tick[G]) Status) {
	l.ActionWith(name, func(*Args) Task[G] { return Task[G]{Run: run} })
}

// ActionWith registers an action that takes arguments. Compile calls bind once
// for each node that runs the action; bind reads the arguments and returns the
// task. All agents share the task, so what must last from tick to tick belongs
// on the blackboard or in G.
func (l *Library[G]) ActionWith(name string, bind func(*Args) Task[G]) {
	if name == "" || l.actions[name] != nil {
		panic(fmt.Sprintf("behave: action %q has no name or is registered twice", name))
	}
	l.actions[name] = bind
}

// Condition registers a condition without arguments. A condition answers at
// once and changes nothing: a guard may ask it several times in a tick.
func (l *Library[G]) Condition(name string, test func(Tick[G]) bool) {
	l.ConditionWith(name, func(*Args) func(Tick[G]) bool { return test })
}

// ConditionWith is to Condition what ActionWith is to Action.
func (l *Library[G]) ConditionWith(name string, bind func(*Args) func(Tick[G]) bool) {
	if name == "" || l.conditions[name] != nil {
		panic(fmt.Sprintf("behave: condition %q has no name or is registered twice", name))
	}
	l.conditions[name] = bind
}

// Args reads the arguments of one node while its tree is compiled. A missing,
// mistyped or unknown argument makes Compile fail.
type Args struct {
	with  With
	board *layout
	fail  func(reason string)
	taken []string
}

func (a *Args) take(name string) any {
	a.taken = append(a.taken, name)
	return a.with[name]
}

// Input reads an argument that may be a constant or an entry of the
// blackboard. Without a default the argument is required.
func (a *Args) Input[T Data](name string, def ...T) Input[T] {
	raw := a.take(name)
	if raw == nil {
		if len(def) > 0 {
			return Input[T]{value: def[0]}
		}
		a.fail(fmt.Sprintf("argument %q is missing", name))
		return Input[T]{}
	}
	if s, ok := raw.(string); ok && strings.HasPrefix(s, "$") {
		at, err := a.board.find(s[1:], kindOf[T]())
		if err != nil {
			a.fail(fmt.Sprintf("argument %q: %v", name, err))
			return Input[T]{}
		}
		return Input[T]{key: Key[T]{at + 1}}
	}
	v, err := convert(raw, kindOf[T]())
	if err != nil {
		a.fail(fmt.Sprintf("argument %q: %v", name, err))
		return Input[T]{}
	}
	return Input[T]{value: fromValue[T](v)}
}

// Key reads an argument that names an entry of the blackboard to write to.
func (a *Args) Key[T Data](name string) Key[T] {
	return Key[T]{a.find(name, kindOf[T]())}
}

func (a *Args) find(name string, kind core.ValueKind) int {
	s, ok := a.take(name).(string)
	if !ok || !strings.HasPrefix(s, "$") {
		a.fail(fmt.Sprintf(`argument %q must name an entry of the board, as in "$target"`, name))
		return 0
	}
	at, err := a.board.find(s[1:], kind)
	if err != nil {
		a.fail(fmt.Sprintf("argument %q: %v", name, err))
	}
	return at
}

// entry is Key for an entry of any type. The kind is 0 after an error.
func (a *Args) entry(name string) (int, core.ValueKind) {
	at := a.find(name, 0)
	if s, _ := a.with[name].(string); at < len(a.board.names) && s == "$"+a.board.names[at] {
		return at, a.board.start[at].Kind()
	}
	return 0, 0
}

func (a *Args) constant(name string, kind core.ValueKind) core.Value {
	raw := a.take(name)
	if kind == 0 {
		return core.Value{}
	}
	if raw == nil {
		a.fail(fmt.Sprintf("argument %q is missing", name))
		return core.Value{}
	}
	v, err := convert(raw, kind)
	if err != nil {
		a.fail(fmt.Sprintf("argument %q: %v", name, err))
	}
	return v
}

// finish reports the arguments that nothing read.
func (a *Args) finish() {
	for _, name := range slices.Sorted(maps.Keys(a.with)) {
		if !slices.Contains(a.taken, name) {
			slices.Sort(a.taken)
			a.fail(fmt.Sprintf("unknown argument %q; it takes %s", name, list(slices.Compact(a.taken))))
		}
	}
}

func list(names []string) string {
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}
