package linediff

import (
	"fmt"
	"strings"
	"testing"
)

func TestDiffLines(t *testing.T) {
	show := func(a, b string) string {
		var out strings.Builder
		for _, l := range Compare([]byte(a), []byte(b)) {
			if l.Kind == 0 {
				l.Kind = '~'
			}
			fmt.Fprintf(&out, "%c%s ", l.Kind, l.Text)
		}
		return strings.TrimSpace(out.String())
	}
	for _, c := range [][3]string{
		{"a\nb\nc", "a\nb\nc", ""},
		{"", "a", "+a"},
		{"a\n", "", "-a"},
		{"a\nb\nc", "a\nx\nc", " a -b +x  c"},
		{"1\n2\n3\n4\n5\n6\n7\n8", "0\n1\n2\n3\n4\n5\n6\n7\n9", "+0  1  2 ~  6  7 -8 +9"},
	} {
		if got := show(c[0], c[1]); got != strings.TrimSpace(c[2]) {
			t.Errorf("%q to %q: %q, want %q", c[0], c[1], got, c[2])
		}
	}
	long := strings.Repeat("x\n", 3000)
	if got := Compare([]byte("a\n"+long+"b"), []byte("c\n"+strings.Repeat("y\n", 3000)+"d")); len(got) != 6004 {
		t.Error(len(got))
	}
}
