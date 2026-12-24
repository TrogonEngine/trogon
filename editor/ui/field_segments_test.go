package ui

import "testing"

func TestFieldSegments(t *testing.T) {
	for _, tc := range []struct {
		caret, anchor          int
		left, selection, right string
	}{
		{0, 0, "", "", "a𐐀給b"},
		{1, 8, "a", "𐐀給", "b"},
		{8, 1, "", "𐐀給", "bc"},
		{10, 10, "𐐀給bc", "", ""},
	} {
		l, m, r := fieldSegments("a𐐀給bc", tc.caret, tc.anchor, 4)
		if l != tc.left || m != tc.selection || r != tc.right {
			t.Error(tc, l, m, r)
		}
	}
}
