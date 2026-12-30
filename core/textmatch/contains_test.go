package textmatch

import (
	"strings"
	"testing"
)

func FuzzContains(f *testing.F) {
	for _, s := range []string{"", "Lamp_12", "cÂMERa", "AKB", "a\xffb", strings.Repeat("A", 128), strings.Repeat("B", 129)} {
		f.Add(s, "a")
		f.Add(s, s)
	}
	f.Fuzz(func(t *testing.T, label, query string) {
		q := strings.ToLower(query)
		if Contains(label, q, strings.ToLower) != strings.Contains(strings.ToLower(label), q) {
			t.Fatalf("label %q, query %q", label, query)
		}
	})
}
