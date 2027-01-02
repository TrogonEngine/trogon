package shape

import (
	"slices"
	"sort"
	"unicode/utf8"

	"github.com/go-text/typesetting/bidi"
	"github.com/go-text/typesetting/di"
	"github.com/go-text/typesetting/shaping"
	"golang.org/x/image/math/fixed"
	xbidi "golang.org/x/text/unicode/bidi"
)

// run is a piece of a line with one direction, script and face.
type run struct {
	shaping.Input
	level bidi.Level
}

// part is a line of a wrapped paragraph: text[start:end] followed by tail,
// the ellipsis.
type part struct {
	text       string
	start, end int
	tail       string
}

// resolved holds the runs of a whole paragraph, so that its lines need not
// split it again.
type resolved struct {
	runs []run
	fam  *family // that the runs were split for
	// The start of the latest line in bytes and in runes. The lines of a
	// paragraph follow each other, so the next one counts on from there.
	at, first int
}

func baseOf(rtl bool) (di.Direction, bidi.Direction, bidi.Level) {
	if rtl {
		return di.DirectionRTL, bidi.RightToLeft, 1
	}
	return di.DirectionLTR, bidi.LeftToRight, 0
}

// split cuts a paragraph into runs in logical order. It replaces the
// paragraph separators in it by spaces, because the bidi algorithm would stop
// at the first.
func (sh *Shaper) split(runes []rune, rtl bool, fam *family) []run {
	for i, r := range runes {
		if separator(r) {
			runes[i] = ' '
		}
	}
	dir, def, _ := baseOf(rtl)
	levels := make([]bidi.Level, len(runes))
	directions := sh.para.Segment(runes, def)
	for i := range directions.NumRuns() {
		r := directions.Run(i)
		for k := r.Start; k < r.End; k++ {
			levels[k] = r.Level
		}
	}
	fam.last = nil
	inputs := sh.seg.Split(shaping.Input{Text: runes, RunEnd: len(runes), Direction: dir, Size: fixed.I(shapeSize)}, fam)
	out := make([]run, len(inputs))
	for i, in := range inputs {
		out[i] = run{in, levels[in.RunStart]}
	}
	return out
}

// splitPart returns the runs of p, whose runes are line. UAX #9 resolves the
// directions on the whole paragraph before the lines are reordered: the
// neighbours of the line and an isolate opened before it count too. whole
// keeps the runs of that paragraph for its other lines.
func (sh *Shaper) splitPart(p *part, whole *resolved, line []rune, rtl bool, fam *family) []run {
	if whole.fam != fam {
		*whole = resolved{runs: sh.split([]rune(p.text), rtl, fam), fam: fam}
	}
	if p.start < whole.at {
		whole.at, whole.first = 0, 0
	}
	whole.first += utf8.RuneCountInString(p.text[whole.at:p.start])
	whole.at = p.start
	first := whole.first
	n := utf8.RuneCountInString(p.text[p.start:p.end])
	// UAX #9 L1: spaces and isolate marks that end the line take the base
	// direction.
	hang := n
	for hang > 0 && hangs(line[hang-1]) {
		hang--
	}
	dir, _, base := baseOf(rtl)
	var out []run
	add := func(r run, from, to int) {
		if r.RunStart, r.RunEnd = max(r.RunStart, from), min(r.RunEnd, to); r.RunStart < r.RunEnd {
			r.Text = line // no letter joins one of the next line
			out = append(out, r)
		}
	}
	at := sort.Search(len(whole.runs), func(i int) bool { return whole.runs[i].RunEnd > first })
	for _, r := range whole.runs[at:] {
		if r.RunStart >= first+n {
			break
		}
		r.RunStart, r.RunEnd = r.RunStart-first, r.RunEnd-first
		add(r, 0, hang)
		r.Direction, r.level = dir, base
		add(r, hang, n)
	}
	if p.tail != "" {
		for _, r := range sh.split([]rune(p.tail), rtl, fam) {
			r.RunStart, r.RunEnd = r.RunStart+n, r.RunEnd+n
			add(r, n, len(line))
		}
	}
	return out
}

// separator reports whether r ends a paragraph for the bidi algorithm (class
// B).
func separator(r rune) bool {
	switch r {
	case '\n', '\r', 0x1c, 0x1d, 0x1e, 0x85, 0x2029:
		return true
	}
	return false
}

// blankControls replaces the tabs and line breaks of a line by spaces: fonts
// have no glyph for them, and the shaper would draw a missing-glyph box. The
// bidi algorithm needs the tabs, so it goes first.
func blankControls(line []rune) {
	for i, r := range line {
		switch r {
		case '\t', '\v', '\f', 0x1f, 0x2028:
			line[i] = ' '
		}
	}
}

func bidiClass(r rune) xbidi.Class {
	p, _ := xbidi.LookupRune(r)
	return p.Class()
}

// hangs reports whether r takes the base direction at the end of a line.
func hangs(r rune) bool {
	switch bidiClass(r) {
	case xbidi.WS, xbidi.LRI, xbidi.RLI, xbidi.FSI, xbidi.PDI:
		return true
	}
	return false
}

// mixed reports whether a character of s can take another direction than the
// base one. Without any, a line of s reads the same on its own.
func mixed(s string, rtl bool) bool {
	against := []xbidi.Class{xbidi.R, xbidi.AL, xbidi.AN}
	if rtl {
		against = []xbidi.Class{xbidi.L, xbidi.EN, xbidi.AN}
	}
	for _, r := range s {
		switch c := bidiClass(r); c {
		case xbidi.LRE, xbidi.RLE, xbidi.LRO, xbidi.RLO, xbidi.LRI, xbidi.RLI, xbidi.FSI:
			return true
		default:
			if slices.Contains(against, c) {
				return true
			}
		}
	}
	return false
}
