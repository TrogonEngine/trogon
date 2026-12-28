package document

import (
	"bytes"
	"iter"
	"slices"
)

// A span is one place where two texts differ: At is its offset in the first.
type span struct {
	At            int
	Before, After []byte
}

const (
	spanAnchor = 16      // equal bytes that can end a span
	spanReach  = 512     // how far to look for them
	spanNear   = 16      // how far in the text that is the shorter one there
	spanLong   = 4096    // equal bytes that are surely right
	spanEffort = 1 << 26 // bytes to compare before the rest becomes one span
)

// spans lists what turns a into b, in order. The rest of a text shifts when an
// edit makes it longer, so a span ends where both go on alike for the longest
// time, not at the same offset. When that takes too long to find, the rest is
// one span: longer than it has to be, but never wrong.
func spans(a, b []byte) []span {
	var out []span
	at, effort := alike(a, b), spanEffort
	a, b = a[at:], b[at:]
	for len(a) > 0 && len(b) > 0 && a[len(a)-1] == b[len(b)-1] {
		a, b = a[:len(a)-1], b[:len(b)-1]
	}
	for len(a) > 0 || len(b) > 0 {
		x, y, best := len(a), len(b), 0
		try := func(i, j int) {
			if i > len(a) || j > len(b) || i > 0 && j > 0 && a[i-1] == b[j-1] {
				return // or inside of a stretch that was tried
			}
			same := alike(a[i:min(len(a), i+spanLong)], b[j:min(len(b), j+spanLong)])
			effort -= same
			if same >= spanAnchor && same-i-j > best {
				x, y, best = i, j, same-i-j
			}
		}
		// Most edits replace a little with a lot or the reverse, or keep the
		// length.
		for n := 0; n < spanReach && effort > 0; n++ {
			try(n, n)
		}
		for n := 0; n < spanNear && best < spanLong-spanReach && effort > 0; n++ {
			effort -= 2 * spanReach
			for i := range places(a, b, n) {
				try(i, n)
			}
			for j := range places(b, a, n) {
				try(n, j)
			}
		}
		out = append(out, span{at, a[:x], b[:y]})
		same := alike(a[x:], b[y:])
		at += x + same
		a, b = a[x+same:], b[y+same:]
	}
	return out
}

// places yields where the start of text holds the anchor at n of other.
func places(text, other []byte, n int) iter.Seq[int] {
	return func(yield func(int) bool) {
		if n+spanAnchor > len(other) {
			return
		}
		text, key := text[:min(spanReach, len(text))], other[n:n+spanAnchor]
		for i := 0; i < len(text); i++ {
			k := bytes.Index(text[i:], key)
			if k < 0 {
				return
			}
			i += k
			if !yield(i) {
				return
			}
		}
	}
}

func alike(a, b []byte) int {
	n := 0
	for n+64 <= min(len(a), len(b)) && bytes.Equal(a[n:n+64], b[n:n+64]) {
		n += 64
	}
	for n < min(len(a), len(b)) && a[n] == b[n] {
		n++
	}
	return n
}

// splice makes the edits of list in data. It fails where data does not hold
// what an edit replaces.
func splice(data []byte, list []span) ([]byte, bool) {
	var out []byte
	at := 0
	for _, s := range list {
		if s.At < at || s.At > len(data) || !bytes.HasPrefix(data[s.At:], s.Before) {
			return nil, false
		}
		out = append(append(out, data[at:s.At]...), s.After...)
		at = s.At + len(s.Before)
	}
	return append(out, data[at:]...), true
}

// reversed lists the edits that take those of list back.
func reversed(list []span) []span {
	out := slices.Clone(list)
	shift := 0
	for i, s := range list {
		out[i] = span{s.At + shift, s.After, s.Before}
		shift += len(s.After) - len(s.Before)
	}
	return out
}
