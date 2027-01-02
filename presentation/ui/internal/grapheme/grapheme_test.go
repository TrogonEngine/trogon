package grapheme

import "testing"

func TestPrevNext(t *testing.T) {
	runes := []rune("ae\u0301🇧🇷🇺🇸x")
	// clusters: a | e+acute | BR flag | US flag | x
	want := []int{0, 1, 3, 5, 7, 8}
	for i, b := range want[1:] {
		if got := Next(runes, want[i]); got != b {
			t.Errorf("Next(%d) = %d, want %d", want[i], got, b)
		}
		if got := Prev(runes, b); got != want[i] {
			t.Errorf("Prev(%d) = %d, want %d", b, got, want[i])
		}
	}
	if Prev(runes, 0) != 0 || Next(runes, len(runes)) != len(runes) || Prev(runes, 99) != 7 || Next(runes, -3) != 1 {
		t.Error("ends not clamped")
	}
	if Prev(nil, 0) != 0 || Next(nil, 0) != 0 {
		t.Error("empty slice")
	}
}
