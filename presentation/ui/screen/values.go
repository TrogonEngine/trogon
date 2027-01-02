package screen

import (
	"context"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Data is what a program gives its screens: values to show and change,
// actions to run, and texts in the user's language. Screen files refer to
// all of them by name, such as player.hp.
type Data struct {
	// Values holds signals, or constants. Signals of string, bool, int,
	// float32, float64, []string and widget.Color are understood, and
	// numbers convert to what a property needs. A screen updates when a
	// signal changes, and sliders and text fields write to signals that can
	// be set.
	Values map[string]any

	// Actions are run by buttons.
	Actions map[string]func()

	// Text returns the text for a key. Without it, keys show as they are.
	Text func(key string) (text string, ok bool)

	// Parts is how the user has arranged the parts of a Hud, if it can be
	// arranged. The screens follow it.
	Parts state.ReadonlySignal[Parts]

	// Preview accepts names that are not in Values and Actions, and shows
	// something in their place. Tools use it to show a screen without its
	// program.
	Preview bool
}

// mapped is a signal seen as another type.
type mapped[A, B any] struct {
	state.ReadonlySignal[A]
	to func(A) B
}

func (m mapped[A, B]) Get() B { return m.to(m.ReadonlySignal.Get()) }
func (m mapped[A, B]) Subscribe(ctx context.Context, fn func(B)) state.Unsubscribe {
	return m.ReadonlySignal.Subscribe(ctx, func(v A) { fn(m.to(v)) })
}
func (m mapped[A, B]) SubscribeForever(fn func(B)) state.Unsubscribe {
	return m.ReadonlySignal.SubscribeForever(func(v A) { fn(m.to(v)) })
}

// settable is a mapped signal that can be set.
type settable[A, B any] struct {
	mapped[A, B]
	signal state.Signal[A]
	from   func(B) A
}

func (s settable[A, B]) Set(v B)                             { s.signal.Set(s.from(v)) }
func (s settable[A, B]) Update(fn func(B) B)                 { s.Set(fn(s.Get())) }
func (s settable[A, B]) AsReadonly() state.ReadonlySignal[B] { return s.mapped }

func mapSignal[A, B any](s state.ReadonlySignal[A], to func(A) B) state.ReadonlySignal[B] {
	return mapped[A, B]{s, to}
}

func number[A ~int | ~float32 | ~float64](s state.ReadonlySignal[A]) state.ReadonlySignal[float64] {
	to := func(v A) float64 { return float64(v) }
	if w, ok := s.(state.Signal[A]); ok {
		return settable[A, float64]{mapped[A, float64]{s, to}, w, func(v float64) A { return A(v) }}
	}
	return mapped[A, float64]{s, to}
}

// numberSignal returns a value as a signal of numbers. It can be set if the
// value can.
func numberSignal(v any) (state.ReadonlySignal[float64], bool) {
	switch v := v.(type) {
	case state.ReadonlySignal[float64]:
		return v, true
	case state.ReadonlySignal[float32]:
		return number(v), true
	case state.ReadonlySignal[int]:
		return number(v), true
	case float64:
		return state.NewSignal(v).AsReadonly(), true
	case float32:
		return state.NewSignal(float64(v)).AsReadonly(), true
	case int:
		return state.NewSignal(float64(v)).AsReadonly(), true
	}
	return nil, false
}

func boolSignal(v any) (state.ReadonlySignal[bool], bool) {
	switch v := v.(type) {
	case state.ReadonlySignal[bool]:
		return v, true
	case bool:
		return state.NewSignal(v).AsReadonly(), true
	}
	return nil, false
}

// textSignal returns a value as text. Numbers get the given decimals, or as
// many as they need if it is negative.
func textSignal(v any, decimals int) (state.ReadonlySignal[string], bool) {
	switch v := v.(type) {
	case state.ReadonlySignal[string]:
		return v, true
	case string:
		return state.NewSignal(v).AsReadonly(), true
	}
	if n, ok := numberSignal(v); ok {
		return mapSignal(n, func(f float64) string { return strconv.FormatFloat(f, 'f', decimals, 64) }), true
	}
	if b, ok := boolSignal(v); ok {
		return mapSignal(b, strconv.FormatBool), true
	}
	return nil, false
}

func textsSignal(v any) (state.ReadonlySignal[[]string], bool) {
	switch v := v.(type) {
	case state.ReadonlySignal[[]string]:
		return v, true
	case []string:
		return state.NewSignal(v).AsReadonly(), true
	}
	return nil, false
}

func colorSignal(v any) (state.ReadonlySignal[widget.Color], bool) {
	switch v := v.(type) {
	case state.ReadonlySignal[widget.Color]:
		return v, true
	case widget.Color:
		return state.NewSignal(v).AsReadonly(), true
	}
	return nil, false
}

// parseColor reads "#rgb", "#rgba", "#rrggbb" and "#rrggbbaa".
func parseColor(s string) (widget.Color, bool) {
	hex, ok := strings.CutPrefix(s, "#")
	if len(hex) == 3 || len(hex) == 4 {
		long := make([]byte, 0, 2*len(hex))
		for i := range len(hex) {
			long = append(long, hex[i], hex[i])
		}
		hex = string(long)
	}
	if len(hex) == 6 {
		hex += "ff"
	}
	n, err := strconv.ParseUint(hex, 16, 32)
	if !ok || len(hex) != 8 || err != nil {
		return widget.Color{}, false
	}
	part := func(shift uint) float32 { return float32(n>>shift&0xff) / 255 }
	return widget.RGBA(part(24), part(16), part(8), part(0)), true
}

// near suggests the closest of the names, for a message about a typo.
func near(s string, names []string) string {
	best, limit := "", len(s)/3+2
	for _, n := range names {
		if d := distance(strings.ToLower(s), strings.ToLower(n)); d < limit || d == limit && best != "" && n < best {
			best, limit = n, d
		}
	}
	if best == "" {
		return ""
	}
	return ", did you mean " + best + "?"
}

// distance is how many letters must change to make b of a.
func distance(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := range len(a) {
		diagonal := row[0]
		row[0] = i + 1
		for j := range len(b) {
			cost := diagonal
			if a[i] != b[j] {
				cost++
			}
			diagonal = row[j+1]
			row[j+1] = min(cost, row[j]+1, row[j+1]+1)
		}
	}
	return row[len(b)]
}
