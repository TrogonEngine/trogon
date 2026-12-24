package studio

import (
	_ "embed"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// Studio's texts are English in the source. Another language is a table from
// the English text to its translation, applied where text is painted and
// where it is read to a screen reader. What the table does not know stays
// English, so that a new text never breaks anything.
//
// One line of the table is "English<tab>translation". Three marks stand for
// what changes: %d is a number, %s a name that stays as it is, and %w a word
// that is itself in the table. They keep their order.
//
// Names that the user gave, such as "Cube", are painted with painter.own.

//go:embed lang/pt.tsv
var portuguese string

type language struct {
	exact    map[string]string
	patterns []phrase
	mu       sync.Mutex
	known    map[string]string // what was looked up before
}

type phrase struct {
	start string // the text before the first mark
	match *regexp.Regexp
	marks []byte
	to    []string // the pieces of the translation around the marks
}

const (
	langEnglish = iota
	langPortuguese
)

var languageNames = []string{"English", "Português"}

var languages = [...]func() *language{
	langEnglish:    func() *language { return nil },
	langPortuguese: sync.OnceValue(func() *language { return must(readLanguage(portuguese)) }),
}

func must(l *language, err error) *language {
	if err != nil {
		panic(err) // embedded at build time; covered by TestLanguages
	}
	return l
}

func readLanguage(table string) (*language, error) {
	l := &language{exact: map[string]string{}, known: map[string]string{}}
	for i, line := range strings.Split(table, "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		from, to, ok := strings.Cut(line, "\t")
		if !ok || from == "" || to == "" {
			return nil, fmt.Errorf("line %d has no translation: %q", i+1, line)
		}
		from, to = strings.ReplaceAll(from, `\n`, "\n"), strings.ReplaceAll(to, `\n`, "\n")
		if _, twice := l.exact[from]; twice {
			return nil, fmt.Errorf("line %d is there twice: %q", i+1, from)
		}
		pieces, marks := splitMarks(from)
		into, same := splitMarks(to)
		if string(marks) != string(same) {
			return nil, fmt.Errorf("line %d does not keep the marks of %q", i+1, from)
		}
		l.exact[from] = to
		if len(marks) == 0 {
			continue
		}
		expr := "(?s)^" + regexp.QuoteMeta(pieces[0])
		for j, m := range marks {
			if m == 'd' {
				expr += `([-+]?[0-9][0-9.,]*)`
			} else {
				expr += `(.+?)`
			}
			expr += regexp.QuoteMeta(pieces[j+1])
		}
		match, err := regexp.Compile(expr + "$")
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", i+1, err)
		}
		l.patterns = append(l.patterns, phrase{start: pieces[0], match: match, marks: marks, to: into})
	}
	return l, nil
}

func splitMarks(s string) (pieces []string, marks []byte) {
	from := 0
	for i := 0; i+1 < len(s); i++ {
		if s[i] == '%' && strings.IndexByte("dsw", s[i+1]) >= 0 {
			pieces, marks = append(pieces, s[from:i]), append(marks, s[i+1])
			from = i + 2
			i++
		}
	}
	return append(pieces, s[from:]), marks
}

const statusGap = "    /    "

func (l *language) say(s string) string {
	if l == nil || s == "" {
		return s
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.look(s)
}

func (l *language) look(s string) string {
	if to, ok := l.exact[s]; ok {
		return to
	}
	if to, ok := l.known[s]; ok {
		return to
	}
	to, ok := l.compose(s)
	if !ok {
		missing(s)
	}
	if len(l.known) > 4096 {
		clear(l.known)
	}
	l.known[s] = to
	return to
}

func (l *language) compose(s string) (string, bool) { return l.try(s, true) }

func (l *language) try(s string, again bool) (string, bool) {
	if to, ok := l.exact[s]; ok {
		return to, true
	}
	if strings.IndexFunc(s, func(r rune) bool { return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' }) < 0 {
		return s, true
	}
	for _, gap := range []string{statusGap, "\n"} {
		if parts := strings.Split(s, gap); len(parts) > 1 {
			for i := range parts {
				parts[i] = l.look(parts[i])
			}
			return strings.Join(parts, gap), true
		}
	}
	for _, p := range l.patterns {
		if !strings.HasPrefix(s, p.start) {
			continue
		}
		found := p.match.FindStringSubmatch(s)
		if found == nil {
			continue
		}
		var b strings.Builder
		b.WriteString(p.to[0])
		for i, m := range p.marks {
			word := found[i+1]
			if m == 'w' {
				word = l.look(word)
			}
			b.WriteString(word)
			b.WriteString(p.to[i+1])
		}
		return b.String(), true
	}
	// "Close." and "Close" are one text.
	if short, dot := strings.CutSuffix(s, "."); dot {
		if to, ok := l.exact[short]; ok {
			return to + ".", true
		}
	}
	// A refusal starts small in the table and large on the screen.
	// The name of a component is large in a list and small in a sentence.
	from, back := unicode.ToLower, unicode.ToUpper
	r, n := utf8.DecodeRuneInString(s)
	if unicode.IsLower(r) {
		from, back = back, from
	}
	if again && unicode.IsLetter(r) {
		if to, ok := l.exact[string(from(r))+s[n:]]; ok {
			first, n := utf8.DecodeRuneInString(to)
			return string(back(first)) + to[n:], true
		}
	}
	if again && unicode.IsUpper(r) {
		if to, ok := l.try(string(from(r))+s[n:], false); ok {
			first, n := utf8.DecodeRuneInString(to)
			return string(back(first)) + to[n:], true
		}
	}
	return s, false
}

// missing notes what no table has, for the person who writes one: set
// TROGON_STUDIO_MISSING to the path of a file.
var (
	missing    = func(string) {}
	collecting bool
)

func init() {
	path := os.Getenv("TROGON_STUDIO_MISSING")
	if path == "" {
		return
	}
	collecting = true
	seen := map[string]bool{}
	missing = func(s string) {
		if seen[s] {
			return
		}
		seen[s] = true
		if f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
			_, _ = fmt.Fprintln(f, strings.ReplaceAll(s, "\n", `\n`))
			_ = f.Close()
		}
	}
}

// say translates a text of Studio.
func (e *studio) say(s string) string {
	if collecting { // also while Studio is in English, as it is in tests
		languages[langPortuguese]().say(s)
	}
	return languages[e.options().Language]().say(s)
}

// both is a text of Studio to search in: as it is and as it is painted.
func (e *studio) both(s string) string {
	if to := e.say(s); to != s {
		return s + " " + to
	}
	return s
}

var withoutAccents = strings.NewReplacer("á", "a", "à", "a", "â", "a", "ã", "a", "é", "e", "ê", "e", "í", "i",
	"ó", "o", "ô", "o", "õ", "o", "ú", "u", "ü", "u", "ç", "c")

// plainText makes a text ready to compare with what was typed: neither the
// case nor an accent matters.
func plainText(s string) string { return withoutAccents.Replace(strings.ToLower(s)) }

func (p painter) say(s string) string {
	if p.raw {
		return s
	}
	return p.e.say(s)
}

// named is own when it is true that a text is a name.
func (p painter) named(own bool) painter {
	p.raw = p.raw || own
	return p
}

// own paints what the user wrote: names, paths and typed text.
func (p painter) own() painter {
	p.raw = true
	return p
}
