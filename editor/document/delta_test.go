package document

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"testing"
)

func TestSpans(t *testing.T) {
	size := func(list []span) (n int) {
		for _, s := range list {
			n += len(s.Before) + len(s.After)
		}
		return n
	}
	check := func(a, b []byte) []span {
		t.Helper()
		list := spans(a, b)
		if got, ok := splice(a, list); !ok || !bytes.Equal(got, b) {
			t.Fatalf("%q to %q: %q %v", a, b, got, list)
		}
		if got, ok := splice(b, reversed(list)); !ok || !bytes.Equal(got, a) {
			t.Fatalf("back from %q to %q: %q %v", b, a, got, list)
		}
		return list
	}
	r := rand.New(rand.NewPCG(1, 2))
	text := func(n, letters int) []byte {
		out := make([]byte, n)
		for i := range out {
			out[i] = 'a' + byte(r.IntN(letters))
		}
		return out
	}
	for range 3000 {
		letters := 1 + r.IntN(4)
		a := text(r.IntN(200), letters)
		b := bytes.Clone(a)
		for range r.IntN(5) {
			i := r.IntN(len(b) + 1)
			j := i + r.IntN(min(20, len(b)-i)+1)
			b = append(append(bytes.Clone(b[:i]), text(r.IntN(20), letters)...), b[j:]...)
		}
		check(a, b)
	}
	if list := check([]byte("same"), []byte("same")); list != nil {
		t.Fatal(list)
	}

	// Rows of runs that repeat, with an area in the middle painted over: each
	// row gets shorter, and the rest of the text is not part of the edit.
	var a, b []byte
	for y := range 200 {
		row := ""
		for x := range 170 {
			row += fmt.Sprintf("3,%d,", (x+y/5)%7)
		}
		a = append(a, row...)
		if y >= 50 && y < 150 {
			row = row[:40] + "90,8," + row[160:]
		}
		b = append(b, row...)
	}
	if list := check(a, b); len(list) > 210 || size(list) > 40_000 {
		t.Fatalf("%d spans with %d bytes of %d", len(list), size(list), len(a)+len(b))
	}
	// Texts with nothing in common, and one letter all along, stay cheap.
	check(text(1<<20, 26), text(1<<20, 26))
	check(bytes.Repeat([]byte("ab"), 1<<19), bytes.Repeat([]byte("ba"), 1<<19+7))

	if _, ok := splice([]byte("abc"), []span{{At: 1, Before: []byte("x")}}); ok {
		t.Fatal("replaced what is not there")
	}
	for _, at := range []int{-1, 9} {
		if _, ok := splice([]byte("abc"), []span{{At: at}}); ok {
			t.Fatal("edit outside of the text")
		}
	}
}
