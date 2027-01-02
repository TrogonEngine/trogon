// Package bidi implements the Unicode Bidirectional Algorithm (UAX #9) for
// the text of the toolkit: the embedding levels of a paragraph, those of one
// of its lines, and the visual order of the characters of a line.
//
// Character classes come from golang.org/x/text/unicode/bidi, whose
// Paragraph type neither reorders lines nor resolves bracket pairs. A
// [Paragraph] keeps its buffers, so laying out text again allocates nothing
// once they are large enough.
package bidi

import (
	xbidi "golang.org/x/text/unicode/bidi"
)

// Direction is the direction of a paragraph.
type Direction uint8

const (
	// Auto takes the direction from the first strong character, and is left
	// to right if there is none (UAX #9 P2, P3).
	Auto Direction = iota
	// LeftToRight is the direction of Latin text.
	LeftToRight
	// RightToLeft is the direction of Arabic and Hebrew text.
	RightToLeft
)

// Level is an embedding level. Odd levels are right to left.
type Level uint8

// RTL reports whether text at the level is right to left.
func (l Level) RTL() bool { return l&1 == 1 }

// maxDepth is the deepest explicit embedding (BD2).
const maxDepth = 125

// class is a bidirectional character type.
type class = xbidi.Class

// Classes, with x/text's names.
const (
	cL   = xbidi.L
	cR   = xbidi.R
	cEN  = xbidi.EN
	cES  = xbidi.ES
	cET  = xbidi.ET
	cAN  = xbidi.AN
	cCS  = xbidi.CS
	cB   = xbidi.B
	cS   = xbidi.S
	cWS  = xbidi.WS
	cON  = xbidi.ON
	cBN  = xbidi.BN
	cNSM = xbidi.NSM
	cAL  = xbidi.AL
	cLRO = xbidi.LRO
	cRLO = xbidi.RLO
	cLRE = xbidi.LRE
	cRLE = xbidi.RLE
	cPDF = xbidi.PDF
	cLRI = xbidi.LRI
	cRLI = xbidi.RLI
	cFSI = xbidi.FSI
	cPDI = xbidi.PDI
)

// classOf returns the bidirectional type of r.
func classOf(r rune) class {
	p, _ := xbidi.LookupRune(r)
	return p.Class()
}

// Needed reports whether text in s can be shown in another order than the
// one it is written in when the paragraph is left to right: whether it has
// right-to-left letters, Arabic digits or explicit direction marks. Text
// without them is laid out as it always was.
func Needed(s string) bool {
	for _, r := range s {
		if r < 0x0590 {
			continue
		}
		switch classOf(r) {
		case cR, cAL, cAN, cLRO, cRLO, cLRE, cRLE, cPDF, cLRI, cRLI, cFSI, cPDI:
			return true
		}
	}
	return false
}

// FirstStrong returns the direction of the first strong character of s
// outside an isolate, or Auto if it has none (UAX #9 P2).
func FirstStrong(s string) Direction {
	isolates := 0
	for _, r := range s {
		switch classOf(r) {
		case cLRI, cRLI, cFSI:
			isolates++
		case cPDI:
			isolates = max(0, isolates-1)
		case cL:
			if isolates == 0 {
				return LeftToRight
			}
		case cR, cAL:
			if isolates == 0 {
				return RightToLeft
			}
		}
	}
	return Auto
}

// Paragraph resolves the levels of one paragraph. The zero value is ready to
// use, and a Paragraph can be used again for other text.
type Paragraph struct {
	initial []class // the classes of the characters
	types   []class // as the rules change them
	levels  []Level
	runLvl  []Level // the levels of X1 to X8, before the implicit rules
	level   Level   // of the paragraph

	matchingPDI       []int // of each isolate initiator, or len(text)
	matchingInitiator []int // of each PDI, or -1

	runs  []levelRun
	seq   []int // characters of the isolating run sequence being resolved
	pairs []bracketPair
	text  []rune
}

// levelRun is a level run (BD7) without the characters X9 removes.
type levelRun struct {
	start, end int // of the characters, end exclusive
	level      Level
	used       bool // already part of an isolating run sequence
}

type bracketPair struct{ open, close int } // indexes into the sequence

// Resolve resolves the embedding levels of text, one paragraph, with the
// given direction, and returns the paragraph's level. A paragraph separator
// ends the paragraph: the text after it keeps the paragraph level.
func (p *Paragraph) Resolve(text []rune, dir Direction) Level {
	n := len(text)
	p.text = text
	p.initial = grow(p.initial, n)
	p.types = grow(p.types, n)
	p.levels = grow(p.levels, n)
	p.matchingPDI = grow(p.matchingPDI, n)
	p.matchingInitiator = grow(p.matchingInitiator, n)
	simple := true
	for i, r := range text {
		c := classOf(r)
		p.initial[i] = c
		switch c {
		case cL, cWS, cEN, cES, cCS, cET, cON, cBN, cNSM, cS:
		default:
			simple = false
		}
	}
	copy(p.types, p.initial)

	switch dir {
	case LeftToRight:
		p.level = 0
	case RightToLeft:
		p.level = 1
	default:
		p.level = 0
	}
	if simple && dir != RightToLeft {
		// Text without anything right to left or explicit is level 0, except
		// that nothing reorders it.
		for i := range p.levels {
			p.levels[i] = 0
		}
		return 0
	}

	p.matchIsolates()
	if dir == Auto {
		p.level = p.firstStrong(0, n, 0)
	}
	p.explicit()
	p.runLvl = append(p.runLvl[:0], p.levels...)
	p.levelRuns()
	for i := range p.runs {
		if !p.runs[i].used {
			p.resolveSequence(i)
		}
	}
	// Characters X9 removes take the level of the one before them.
	prev := p.level
	for i := range n {
		if removed(p.initial[i]) {
			p.levels[i] = prev
		} else {
			prev = p.levels[i]
		}
	}
	return p.level
}

// Levels returns the levels Resolve left, before the rules for lines. The
// slice is valid until the next Resolve.
func (p *Paragraph) Levels() []Level { return p.levels }

// Level returns the level of the paragraph.
func (p *Paragraph) Level() Level { return p.level }

// LineLevels appends the levels of the characters from start to end, one
// line of the paragraph, to out[:0] and returns it. Separators and the
// whitespace at the end of the line take the paragraph level (UAX #9 L1).
func (p *Paragraph) LineLevels(start, end int, out []Level) []Level {
	out = append(out[:0], p.levels[start:end]...)
	trailing := true
	for i := end - 1; i >= start; i-- {
		switch c := p.initial[i]; {
		case c == cS || c == cB:
			out[i-start] = p.level
			trailing = true
		case trailing && (c == cWS || c == cLRI || c == cRLI || c == cFSI || c == cPDI || removed(c)):
			out[i-start] = p.level
		default:
			trailing = false
		}
	}
	return out
}

// Removed reports whether the character at i has no level of its own: an
// explicit embedding, override or boundary neutral (UAX #9 X9). It is not
// shown, and Reorder still places it.
func (p *Paragraph) Removed(i int) bool { return removed(p.initial[i]) }

// Mirrored reports whether the character at i is a mirrored character on a
// right-to-left level, which is shown as its mirror image (UAX #9 L4).
func (p *Paragraph) Mirrored(i int) bool {
	return p.levels[i].RTL() && Mirror(p.text[i]) != p.text[i]
}

// Reorder appends to out[:0] the logical indexes of the characters of a line
// in the order they are shown, from left to right, given their levels, and
// returns it (UAX #9 L2).
func Reorder(levels []Level, out []int) []int {
	out = out[:0]
	var highest, lowestOdd Level = 0, maxDepth + 2
	for i, l := range levels {
		out = append(out, i)
		highest = max(highest, l)
		if l&1 == 1 {
			lowestOdd = min(lowestOdd, l)
		}
	}
	for level := highest; level >= lowestOdd && level > 0; level-- {
		for i := 0; i < len(levels); {
			if levels[out[i]] < level {
				i++
				continue
			}
			j := i + 1
			for j < len(levels) && levels[out[j]] >= level {
				j++
			}
			for a, b := i, j-1; a < b; a, b = a+1, b-1 {
				out[a], out[b] = out[b], out[a]
			}
			i = j
		}
	}
	return out
}

func grow[T any](s []T, n int) []T {
	if cap(s) < n {
		return make([]T, n)
	}
	return s[:n]
}

// removed reports whether X9 removes characters of class c.
func removed(c class) bool {
	switch c {
	case cRLE, cLRE, cRLO, cLRO, cPDF, cBN:
		return true
	}
	return false
}

func isIsolateInitiator(c class) bool { return c == cLRI || c == cRLI || c == cFSI }

// matchIsolates pairs isolate initiators with their PDIs (BD9).
func (p *Paragraph) matchIsolates() {
	n := len(p.initial)
	for i := range n {
		p.matchingInitiator[i] = -1
	}
	for i := range n {
		p.matchingPDI[i] = -1
		if !isIsolateInitiator(p.initial[i]) {
			continue
		}
		p.matchingPDI[i] = n
		depth := 1
		for j := i + 1; j < n; j++ {
			switch c := p.initial[j]; {
			case isIsolateInitiator(c):
				depth++
			case c == cPDI:
				depth--
				if depth == 0 {
					p.matchingPDI[i] = j
					p.matchingInitiator[j] = i
				}
			case c == cB:
				j = n
			}
			if depth == 0 {
				break
			}
		}
	}
}

// firstStrong returns the level of the first strong character from start to
// end, skipping isolates, or def (P2, P3).
func (p *Paragraph) firstStrong(start, end int, def Level) Level {
	for i := start; i < end; i++ {
		switch c := p.initial[i]; {
		case c == cL:
			return 0
		case c == cR || c == cAL:
			return 1
		case isIsolateInitiator(c):
			i = p.matchingPDI[i]
		case c == cB:
			return def
		}
	}
	return def
}

type directionalStatus struct {
	level    Level
	override class // L, R or ON for none
	isolate  bool
}

type directionalStack struct {
	stack              [maxDepth + 2]directionalStatus
	depth              int
	overflowIsolates   int
	overflowEmbeddings int
	validIsolates      int
}

// push handles explicit embedding, override and isolate initiators (X2–X5c).
func (s *directionalStack) push(p *Paragraph, i int, c class) {
	top := s.stack[s.depth-1]
	isolate := isIsolateInitiator(c)
	rtl := c == cRLE || c == cRLO || c == cRLI
	if c == cFSI {
		rtl = p.firstStrong(i+1, p.matchingPDI[i], 0) == 1
	}
	p.levels[i] = top.level
	if isolate && top.override != cON {
		p.types[i] = top.override
	}
	next := (top.level + 2) &^ 1
	if rtl {
		next = (top.level + 1) | 1
	}
	switch {
	case next <= maxDepth && s.overflowIsolates == 0 && s.overflowEmbeddings == 0:
		if isolate {
			s.validIsolates++
		}
		override := cON
		switch c {
		case cLRO:
			override = cL
		case cRLO:
			override = cR
		}
		s.stack[s.depth] = directionalStatus{next, override, isolate}
		s.depth++
		if !isolate {
			p.levels[i] = next
		}
	case isolate:
		s.overflowIsolates++
	case s.overflowIsolates == 0:
		s.overflowEmbeddings++
	}
}

// explicit applies the rules for explicit levels and directions, X1 to X8.
func (p *Paragraph) explicit() {
	s := directionalStack{depth: 1}
	s.stack[0] = directionalStatus{level: p.level, override: cON}
	for i, c := range p.initial {
		top := s.stack[s.depth-1]
		switch c {
		case cRLE, cLRE, cRLO, cLRO, cRLI, cLRI, cFSI:
			s.push(p, i, c)
		case cPDI:
			switch {
			case s.overflowIsolates > 0:
				s.overflowIsolates--
			case s.validIsolates == 0:
			default:
				s.overflowEmbeddings = 0
				for !s.stack[s.depth-1].isolate {
					s.depth--
				}
				s.depth--
				s.validIsolates--
			}
			top = s.stack[s.depth-1]
			p.levels[i] = top.level
			if top.override != cON {
				p.types[i] = top.override
			}
		case cPDF:
			p.levels[i] = top.level
			switch {
			case s.overflowIsolates > 0:
			case s.overflowEmbeddings > 0:
				s.overflowEmbeddings--
			case !top.isolate && s.depth >= 2:
				s.depth--
			}
		case cB:
			p.levels[i] = p.level
		default:
			p.levels[i] = top.level
			if top.override != cON && c != cBN {
				p.types[i] = top.override
			}
		}
	}
}

// levelRuns splits the characters that X9 keeps into level runs (X10, BD7).
func (p *Paragraph) levelRuns() {
	p.runs = p.runs[:0]
	start, end := -1, -1
	var level Level
	for i, c := range p.initial {
		if removed(c) {
			continue
		}
		if start >= 0 && p.levels[i] != level {
			p.runs = append(p.runs, levelRun{start: start, end: end, level: level})
			start = -1
		}
		if start < 0 {
			start, level = i, p.levels[i]
		}
		end = i + 1
	}
	if start >= 0 {
		p.runs = append(p.runs, levelRun{start: start, end: end, level: level})
	}
}

// resolveSequence resolves the isolating run sequence (BD13) that begins
// with the level run at index first: rules W1 to I2.
func (p *Paragraph) resolveSequence(first int) {
	p.seq = p.seq[:0]
	level := p.runs[first].level
	for r := first; ; {
		run := &p.runs[r]
		run.used = true
		for i := run.start; i < run.end; i++ {
			if !removed(p.initial[i]) {
				p.seq = append(p.seq, i)
			}
		}
		last := p.seq[len(p.seq)-1]
		pdi := -1
		if isIsolateInitiator(p.initial[last]) && p.matchingPDI[last] < len(p.initial) {
			pdi = p.matchingPDI[last]
		}
		if pdi < 0 {
			break
		}
		r = p.runAt(pdi, r+1)
		if r < 0 {
			break
		}
	}
	seq := p.seq

	// The levels next to the sequence give its start and end types (X10).
	before := p.level
	for i := seq[0] - 1; i >= 0; i-- {
		if !removed(p.initial[i]) {
			before = p.runLvl[i]
			break
		}
	}
	after := p.level
	last := seq[len(seq)-1]
	if !isIsolateInitiator(p.initial[last]) {
		for i := last + 1; i < len(p.initial); i++ {
			if !removed(p.initial[i]) {
				after = p.runLvl[i]
				break
			}
		}
	}
	sos := typeOf(max(before, level))
	eos := typeOf(max(after, level))
	embedding := typeOf(level)

	p.weak(seq, sos)
	p.brackets(seq, sos, embedding)
	p.neutrals(seq, sos, eos, embedding)

	// I1, I2.
	for _, i := range seq {
		t := p.types[i]
		l := p.levels[i]
		if l&1 == 0 {
			switch t {
			case cR:
				l++
			case cAN, cEN:
				l += 2
			}
		} else if t == cL || t == cEN || t == cAN {
			l++
		}
		p.levels[i] = l
	}
}

// runAt returns the index of the level run that starts at character i,
// looking from run from, or -1.
func (p *Paragraph) runAt(i, from int) int {
	for r := from; r < len(p.runs); r++ {
		if p.runs[r].start == i {
			return r
		}
	}
	return -1
}

func typeOf(l Level) class {
	if l&1 == 1 {
		return cR
	}
	return cL
}

// weak applies the rules for weak types, W1 to W7.
func (p *Paragraph) weak(seq []int, sos class) {
	p.resolveMarksAndDigits(seq, sos)
	p.resolveSeparators(seq)
	// W7.
	t := p.types
	strong := sos
	for _, i := range seq {
		switch t[i] {
		case cL, cR:
			strong = t[i]
		case cEN:
			if strong == cL {
				t[i] = cL
			}
		}
	}
}

func (p *Paragraph) resolveMarksAndDigits(seq []int, sos class) {
	t := p.types
	// W1.
	prev := sos
	for _, i := range seq {
		if t[i] == cNSM {
			if prev == cLRI || prev == cRLI || prev == cFSI || prev == cPDI {
				t[i] = cON
			} else {
				t[i] = prev
			}
		}
		prev = t[i]
	}
	// W2, W3.
	strong := sos
	for _, i := range seq {
		switch t[i] {
		case cL, cR, cAL:
			strong = t[i]
		case cEN:
			if strong == cAL {
				t[i] = cAN
			}
		}
	}
	for _, i := range seq {
		if t[i] == cAL {
			t[i] = cR
		}
	}
}

func (p *Paragraph) resolveSeparators(seq []int) {
	t := p.types
	// W4.
	for k := 1; k+1 < len(seq); k++ {
		a, b, c := t[seq[k-1]], t[seq[k]], t[seq[k+1]]
		if a != c {
			continue
		}
		if b == cES && a == cEN || b == cCS && (a == cEN || a == cAN) {
			t[seq[k]] = a
		}
	}
	p.resolveTerminators(seq)
	// W6.
	for _, i := range seq {
		if t[i] == cES || t[i] == cET || t[i] == cCS {
			t[i] = cON
		}
	}
}

// resolveTerminators converts each run of terminators next to a number (W5).
func (p *Paragraph) resolveTerminators(seq []int) {
	t := p.types
	for k := 0; k < len(seq); {
		if t[seq[k]] != cET {
			k++
			continue
		}
		end := k
		for end < len(seq) && t[seq[end]] == cET {
			end++
		}
		if k > 0 && t[seq[k-1]] == cEN || end < len(seq) && t[seq[end]] == cEN {
			for j := k; j < end; j++ {
				t[seq[j]] = cEN
			}
		}
		k = end
	}
}

// maxPairs is how many open brackets BD16 keeps track of.
const maxPairs = 63

// findPairs collects the bracket pairs of an isolating run sequence (BD16).
func (p *Paragraph) findPairs(seq []int) {
	t := p.types
	p.pairs = p.pairs[:0]
	type open struct {
		bracket rune
		at      int
	}
	var stack [maxPairs]open
	depth := 0
	for k, i := range seq {
		if t[i] != cON {
			continue
		}
		r := p.text[i]
		props, _ := xbidi.LookupRune(r)
		if !props.IsBracket() {
			continue
		}
		if props.IsOpeningBracket() {
			if depth == maxPairs {
				break
			}
			stack[depth] = open{canonical(closing(r)), k}
			depth++
			continue
		}
		for d := depth - 1; d >= 0; d-- {
			if stack[d].bracket == canonical(r) {
				p.pairs = append(p.pairs, bracketPair{stack[d].at, k})
				depth = d
				break
			}
		}
	}
	sortPairs(p.pairs)
}

// brackets resolves paired brackets, rule N0.
func (p *Paragraph) brackets(seq []int, sos, embedding class) {
	p.findPairs(seq)
	t := p.types

	strongOf := func(c class) class {
		switch c {
		case cEN, cAN, cAL, cR:
			return cR
		case cL:
			return cL
		}
		return cON
	}
	for _, pair := range p.pairs {
		found := cON
		for k := pair.open + 1; k < pair.close; k++ {
			s := strongOf(t[seq[k]])
			if s == cON {
				continue
			}
			found = s
			if s == embedding {
				break
			}
		}
		if found == cON {
			continue
		}
		if found != embedding {
			context := sos
			for k := pair.open - 1; k >= 0; k-- {
				if s := strongOf(t[seq[k]]); s != cON {
					context = s
					break
				}
			}
			if context != found {
				found = embedding
			}
		}
		p.setBracket(seq, pair.open, found)
		p.setBracket(seq, pair.close, found)
	}
}

// setBracket gives the bracket at k of seq a type, and the marks on it.
func (p *Paragraph) setBracket(seq []int, k int, c class) {
	p.types[seq[k]] = c
	for k++; k < len(seq) && p.initial[seq[k]] == cNSM; k++ {
		p.types[seq[k]] = c
	}
}

// sortPairs sorts pairs by their opening bracket.
func sortPairs(pairs []bracketPair) {
	for i := 1; i < len(pairs); i++ {
		for j := i; j > 0 && pairs[j].open < pairs[j-1].open; j-- {
			pairs[j], pairs[j-1] = pairs[j-1], pairs[j]
		}
	}
}

// neutrals resolves neutral and isolate characters, rules N1 and N2.
func (p *Paragraph) neutrals(seq []int, sos, eos, embedding class) {
	t := p.types
	isNeutral := func(c class) bool {
		switch c {
		case cB, cS, cWS, cON, cLRI, cRLI, cFSI, cPDI:
			return true
		}
		return false
	}
	strongOf := func(c class) class {
		if c == cEN || c == cAN {
			return cR
		}
		return c
	}
	for k := 0; k < len(seq); {
		if !isNeutral(t[seq[k]]) {
			k++
			continue
		}
		end := k
		for end < len(seq) && isNeutral(t[seq[end]]) {
			end++
		}
		before, after := sos, eos
		if k > 0 {
			before = strongOf(t[seq[k-1]])
		}
		if end < len(seq) {
			after = strongOf(t[seq[end]])
		}
		c := embedding
		if before == after {
			c = before
		}
		for j := k; j < end; j++ {
			t[seq[j]] = c
		}
		k = end
	}
}
