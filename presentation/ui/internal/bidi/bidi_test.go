package bidi

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"testing"
)

// The conformance cases are a part of BidiCharacterTest.txt of Unicode 17.0:
// the examples of UAX #9 and the cases for its changes since 8.0, and one in
// forty of the generated ones. Set BIDI_CHARACTER_TEST to the path of the
// whole file to run it all.
func TestBidiCharacterTest(t *testing.T) {
	path := "testdata/BidiCharacterTest.txt"
	if p := os.Getenv("BIDI_CHARACTER_TEST"); p != "" {
		path = p
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	var (
		p       Paragraph
		levels  []Level
		order   []int
		cases   int
		failed  int
		scanner = bufio.NewScanner(f)
	)
	for line := 0; scanner.Scan(); {
		line++
		text := scanner.Text()
		if text == "" || text[0] == '#' {
			continue
		}
		fields := strings.Split(text, ";")
		if len(fields) != 5 {
			t.Fatalf("line %d: %d fields", line, len(fields))
		}
		codes := strings.Fields(fields[0])
		runes := make([]rune, 0, len(codes))
		for _, h := range codes {
			v, err := strconv.ParseUint(h, 16, 32)
			if err != nil {
				t.Fatal(err)
			}
			runes = append(runes, rune(v))
		}
		dir := [...]Direction{LeftToRight, RightToLeft, Auto}[fields[1][0]-'0']
		cases++

		level := p.Resolve(runes, dir)
		levels = p.LineLevels(0, len(runes), levels)
		got := make([]string, len(runes))
		var kept []Level
		var index []int
		for i, l := range levels {
			if p.Removed(i) {
				got[i] = "x"
				continue
			}
			got[i] = strconv.Itoa(int(l))
			kept = append(kept, l)
			index = append(index, i)
		}
		order = Reorder(kept, order)
		visual := make([]string, len(order))
		for i, o := range order {
			visual[i] = strconv.Itoa(index[o])
		}

		wantLevel := fields[2]
		if strconv.Itoa(int(level)) != wantLevel ||
			strings.Join(got, " ") != fields[3] || strings.Join(visual, " ") != fields[4] {
			failed++
			if failed <= 20 {
				t.Errorf("line %d: %s\n level %d, want %s\n levels %s\n want   %s\n order %s\n want  %s",
					line, fields[0], level, wantLevel, strings.Join(got, " "), fields[3], strings.Join(visual, " "), fields[4])
			}
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if failed > 0 {
		t.Errorf("%d of %d cases failed", failed, cases)
	}
	t.Logf("%d cases", cases)
}

func TestNeeded(t *testing.T) {
	for s, want := range map[string]bool{
		"":                 false,
		"Hello, world 42":  false,
		"Grüße — ok":       false,
		"שלום":             true,
		"مرحبا":            true,
		"abc \u202Edef":    true,
		"price ٣":          true,
		"left \u200F mark": true,
	} {
		if got := Needed(s); got != want {
			t.Errorf("Needed(%q) = %v, want %v", s, got, want)
		}
	}
}

func TestFirstStrong(t *testing.T) {
	for s, want := range map[string]Direction{
		"":                  Auto,
		"123 !":             Auto,
		"abc שלום":          LeftToRight,
		"42 שלום abc":       RightToLeft,
		"\u2066abc\u2069 ש": RightToLeft,
	} {
		if got := FirstStrong(s); got != want {
			t.Errorf("FirstStrong(%q) = %v, want %v", s, got, want)
		}
	}
}

func TestMirror(t *testing.T) {
	for r, want := range map[rune]rune{
		'(': ')', ')': '(', '[': ']', ']': '[', '{': '}', '}': '{',
		'<': '>', '«': '»', 'a': 'a', '-': '-', '「': '」', '」': '「',
	} {
		if got := Mirror(r); got != want {
			t.Errorf("Mirror(%q) = %q, want %q", r, got, want)
		}
	}
}

// Laying out text again with the same Paragraph allocates nothing.
func TestResolveAllocations(t *testing.T) {
	var p Paragraph
	text := []rune("abc (שלום, עולם) 123 def")
	var levels []Level
	var order []int
	run := func() {
		p.Resolve(text, Auto)
		levels = p.LineLevels(0, len(text), levels)
		order = Reorder(levels, order)
	}
	run()
	if n := testing.AllocsPerRun(100, run); n != 0 {
		t.Errorf("%v allocations", n)
	}
}
