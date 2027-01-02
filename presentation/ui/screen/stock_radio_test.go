package screen

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/state"
)

// The items of a Radio follow a value, in columns of the same length.
func TestRadioFollows(t *testing.T) {
	items := state.NewSignal([]string{"a", "b", "c"})
	s := load(t, Options{Data: Data{Values: map[string]any{"all": items}}}, "a.screen", `Radio { id: r; items: all; selected: "b"; columns: 2 }`)
	if n := len(focusable(s.Root)); n != 3 {
		t.Errorf("there are %d items", n)
	}
}
