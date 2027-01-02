package offscreen_test

import (
	"fmt"
	"testing"
	"testing/fstest"

	"github.com/trogonengine/trogon/presentation/ui/offscreen"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/state"
)

// hud is shown at 1080p: one bound text and a List of 200 rows, each with
// a text and a button.
const hud = `Stack {
    Column {
        anchor: bottom
        gap: 4
        Text { text: hud.score; size: 17 }
        List {
            items: hud.items
            columns: 4
            Row { gap: 4; Text { text: item.name }; Button { text: "Use"; action: item.use } }
        }
    }
}`

func setup(b *testing.B, direct bool) (*offscreen.Window, state.Signal[string], state.Signal[screen.Items]) {
	items := make(screen.Items, 200)
	for i := range items {
		items[i] = map[string]any{"name": fmt.Sprint("item ", i), "use": func() {}}
	}
	score := state.NewSignal("0")
	list := state.NewSignal(items)
	s := screen.Open("hud.screen", screen.Options{Files: fstest.MapFS{"hud.screen": {Data: []byte(hud)}},
		Data: screen.Data{Values: map[string]any{"hud.score": score, "hud.items": list.AsReadonly()}}})
	if s.Err() != nil {
		b.Fatal(s.Err())
	}
	w := offscreen.NewWindow(s)
	w.Direct = direct
	w.Resize(1920, 1080, 1)
	w.Draw()
	w.Draw()
	return w, score, list
}

func BenchmarkIdleFrame(b *testing.B) {
	w, _, _ := setup(b, false)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		w.Frame()
	}
}

func BenchmarkScoreChangeDraw(b *testing.B)       { scoreChange(b, false) }
func BenchmarkScoreChangeDrawDirect(b *testing.B) { scoreChange(b, true) }

func scoreChange(b *testing.B, direct bool) {
	w, score, _ := setup(b, direct)
	b.ReportAllocs()
	b.ResetTimer()
	i := 0
	for b.Loop() {
		i++
		score.Set(fmt.Sprint(i))
		w.Draw()
	}
}

func BenchmarkOneItemChangeDraw(b *testing.B)       { oneItemChange(b, false) }
func BenchmarkOneItemChangeDrawDirect(b *testing.B) { oneItemChange(b, true) }

func oneItemChange(b *testing.B, direct bool) {
	w, _, list := setup(b, direct)
	b.ReportAllocs()
	b.ResetTimer()
	i := 0
	for b.Loop() {
		i++
		items := append(screen.Items(nil), list.Get()...)
		items[0] = map[string]any{"name": fmt.Sprint("x", i), "use": func() {}}
		list.Set(items)
		w.Draw()
	}
}

// BenchmarkOneItemChangeFrame is BenchmarkOneItemChangeDraw without drawing:
// the rows that the List makes and the layout.
func BenchmarkOneItemChangeFrame(b *testing.B) {
	w, _, list := setup(b, false)
	b.ReportAllocs()
	b.ResetTimer()
	i := 0
	for b.Loop() {
		i++
		items := append(screen.Items(nil), list.Get()...)
		items[0] = map[string]any{"name": fmt.Sprint("x", i), "use": func() {}}
		list.Set(items)
		w.Frame()
	}
}
