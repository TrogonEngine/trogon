package shape

import (
	"slices"
	"strings"
	"testing"
)

func TestLineBreaks(t *testing.T) {
	for _, tc := range []struct{ name, marked string }{
		{"latin", "Watch |your |step."},
		{"no-break space", "room 5 |north"},
		{"japanese", "ポ|ン|プ|に|気|を|つ|け|て、|待っ|て|く|だ|さ|い。"},
		{"japanese brackets", "「水」|の|印"},
		{"prolonged mark", "タ|ワー|の|下"},
		{"arabic", "ابدأ |عند |المضخة."},
		{"mandatory", "one\n|two"},
		{"empty", ""},
	} {
		var want []int
		s := ""
		for i, part := range strings.Split(tc.marked, "|") {
			if i > 0 {
				want = append(want, len(s))
			}
			s += part
		}
		if got := LineBreaks(s); !slices.Equal(got, want) {
			t.Errorf("%s: breaks %v, want %v", tc.name, got, want)
		}
	}
	if got := LineBreaks("a\xff b"); !slices.Equal(got, []int{3}) {
		t.Errorf("invalid UTF-8: %v", got)
	}
}
