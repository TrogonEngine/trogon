package text_test

import (
	"slices"
	"testing"
	"testing/fstest"

	"github.com/trogonengine/trogon/presentation/text"
	"github.com/trogonengine/trogon/presentation/text/shape"
)

// A localized label can mix an RTL translation with a Latin player name.
// Its editor must keep the name selectable at the original UTF-8 offsets.
func TestTranslatedLabelSelection(t *testing.T) {
	files := fstest.MapFS{
		"en.json": {Data: []byte(`{"hello":"Hello {player}"}`)},
		"ar.json": {Data: []byte(`{"hello":"مرحبًا {player}"}`)},
	}
	catalog, err := text.Load(files, "ar", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	const prefix, player = "مرحبًا ", "Jose\u0301"
	label := catalog.Format("hello", 0, map[string]string{"player": player})
	line := shape.Layout(label, 24, false)
	if line.Text() != prefix+player || !line.RTL() {
		t.Fatalf("unexpected label %q (RTL=%t)", line.Text(), line.RTL())
	}
	stops, _ := line.Stops()
	if want := shape.Graphemes(label); !slices.Equal(stops, want) {
		t.Fatalf("caret stops %v, want %v", stops, want)
	}
	selected := line.Selection(len(prefix), len(label))
	if len(selected) != 1 || selected[0][0] >= selected[0][1] || selected[0][1] > line.Width() {
		t.Fatalf("player selection %v outside line of width %g", selected, line.Width())
	}
}
