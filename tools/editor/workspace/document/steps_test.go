package document

import (
	"testing"
)

func TestStepsFollowNavigate(t *testing.T) {
	a, root, _ := fixture(t)
	b, other, _ := fixture(t)
	docs := []*Document{openRoom(t, a, root, false), openRoom(t, b, other, false)}
	for i := range 6 {
		must(t, docs[i%2].Edit(string(rune('a'+i)), move(float32(i+1))))
	}
	names := func(steps []Step) (s string) {
		for _, step := range steps {
			s += step.Label
		}
		return s
	}
	check := func(back, forward string) {
		t.Helper()
		undo, redo, err := Steps(docs, 10)
		must(t, err)
		if names(undo) != back || names(redo) != forward {
			t.Fatal(names(undo), names(redo))
		}
	}
	check("fedcba", "")
	for range 4 {
		must(t, Navigate(docs, false))
	}
	check("ba", "cdef")
	if undo, redo, err := Steps(docs, 1); err != nil || names(undo) != "b" || names(redo) != "c" {
		t.Fatal(undo, redo, err)
	}
	must(t, Navigate(docs, true))
	check("cba", "def")
	// A new edit in one document drops what the other could redo too.
	must(t, docs[0].Edit("g", move(9)))
	check("gcba", "")
}
