package studio

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// The log holds what the game, the Go tool and Studio itself wrote. Any
// goroutine may add to it, as fast as it likes: the oldest lines go first,
// and the panel looks at it only a few times a second.
const (
	maxLogLines = 5000
	maxLogBytes = 1 << 20
	maxLogLine  = 2000 // bytes of one line
)

type logLevel uint8

const (
	logInfo logLevel = iota
	logWarn
	logError
)

type logLine struct {
	n     uint64 // counts all lines ever added
	at    time.Time
	level logLevel
	from  string // Studio, Build or Game
	text  string
}

type logStore struct {
	mu    sync.Mutex
	lines []logLine
	bytes int
	added uint64
	gen   uint64 // also counts a clear
}

func (s *logStore) add(level logLevel, from, text string) {
	text = strings.ToValidUTF8(strings.TrimRight(text, " \t\r\n"), "")
	if text == "" {
		return
	}
	if len(text) > maxLogLine {
		at := maxLogLine
		for at > 0 && !utf8.RuneStart(text[at]) {
			at--
		}
		text = text[:at] + "…"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.added++
	s.gen++
	s.bytes += len(text)
	s.lines = append(s.lines, logLine{s.added, time.Now(), level, from, strings.Clone(text)})
	drop := 0
	for len(s.lines)-drop > maxLogLines || s.bytes > maxLogBytes {
		s.bytes -= len(s.lines[drop].text)
		s.lines[drop] = logLine{}
		drop++
	}
	s.lines = s.lines[drop:]
}

func (s *logStore) clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lines, s.bytes = nil, 0
	s.gen++
}

func (s *logStore) revision() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gen
}

// The first filter includes every level. Warnings and errors are distinct.
type outputCounts [3]int

func (counts *outputCounts) add(level logLevel) {
	counts[logInfo]++
	if level != logInfo {
		counts[level]++
	}
}

func (s *logStore) find(level logLevel, query string) ([]logLine, uint64) {
	found, _, gen := s.filter(level, query)
	return found, gen
}

// Count and collect under the same lock so the totals match the shown lines
// even while a build is writing to the log.
func (s *logStore) filter(level logLevel, query string) (found []logLine, counts outputCounts, gen uint64) {
	query = plainText(strings.TrimSpace(query))
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.lines {
		if query != "" && !strings.Contains(plainText(l.from+" "+l.text), query) {
			continue
		}
		counts.add(l.level)
		if level == logInfo || level == l.level {
			found = append(found, l)
		}
	}
	return found, counts, s.gen
}

// handler copies Studio's own log into the store on its way to next.
func (s *logStore) handler(next slog.Handler) slog.Handler { return &logTee{next: next, to: s} }

type logTee struct {
	next  slog.Handler
	to    *logStore
	group string
	attrs string // as text, each with a space before it
}

func (h *logTee) Enabled(ctx context.Context, l slog.Level) bool { return h.next.Enabled(ctx, l) }

func (h *logTee) Handle(ctx context.Context, r slog.Record) error {
	text := r.Message + h.attrs
	r.Attrs(func(a slog.Attr) bool {
		text += attrText(h.group, a)
		return true
	})
	level := logInfo
	switch {
	case r.Level >= slog.LevelError:
		level = logError
	case r.Level >= slog.LevelWarn:
		level = logWarn
	}
	h.to.add(level, "Studio", strings.Join(strings.Fields(text), " "))
	return h.next.Handle(ctx, r)
}

func (h *logTee) WithAttrs(attrs []slog.Attr) slog.Handler {
	c := *h
	c.next = h.next.WithAttrs(attrs)
	for _, a := range attrs {
		c.attrs += attrText(h.group, a)
	}
	return &c
}

func (h *logTee) WithGroup(name string) slog.Handler {
	c := *h
	c.next = h.next.WithGroup(name)
	if name != "" {
		c.group += name + "."
	}
	return &c
}

func attrText(group string, a slog.Attr) string {
	v := a.Value.Resolve().String()
	if v == "" {
		return ""
	}
	return "  " + group + a.Key + ": " + v
}

// writer returns a stream whose lines go to the store.
func (s *logStore) writer(from string) io.Writer { return &logWriter{to: s, from: from} }

// opener returns what makes a writer for each process, as a crash marks
// the lines that follow it in the same stream.
func (s *logStore) opener(from string) func() io.Writer {
	return func() io.Writer { return s.writer(from) }
}

type logWriter struct {
	mu    sync.Mutex
	to    *logStore
	from  string
	rest  []byte // a line without its end yet
	skip  bool   // the end of a line that was too long
	crash bool   // what follows a panic is its stack
}

func (w *logWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := len(p)
	for len(p) > 0 {
		at := bytes.IndexByte(p, '\n')
		part := p
		if at >= 0 {
			part, p = p[:at], p[at+1:]
		} else {
			p = nil
		}
		if !w.skip {
			w.rest = append(w.rest, part[:min(len(part), maxLogLine+utf8.UTFMax-len(w.rest))]...)
		}
		if at >= 0 || !w.skip && len(w.rest) >= maxLogLine {
			if !w.skip {
				w.line(string(w.rest))
			}
			w.rest = w.rest[:0]
			w.skip = at < 0
		}
	}
	return n, nil
}

func (w *logWriter) line(text string) {
	level, text := readLine(text)
	switch {
	case startsCrash(text):
		w.crash = true
	case w.from == "Build" && sourceLine.MatchString(text):
		level = logError
	}
	if w.crash {
		level = logError
	}
	w.to.add(level, w.from, text)
}

func startsCrash(text string) bool {
	return strings.HasPrefix(text, "panic: ") || strings.HasPrefix(text, "fatal error: ")
}

// goLogTime starts the lines of Go's log package.
var goLogTime = regexp.MustCompile(`^\d{4}/\d\d/\d\d \d\d:\d\d:\d\d(\.\d+)? `)

// readLine finds the level of a line. A line of Go's text logger loses the
// time and the level that the panel shows in columns of its own.
func readLine(text string) (logLevel, string) {
	level := logInfo
	if m := goLogTime.FindString(text); m != "" {
		text = text[len(m):]
		for i, name := range []string{"INFO ", "WARN ", "ERROR "} {
			if rest, ok := strings.CutPrefix(text, name); ok {
				return logLevel(i), rest
			}
		}
	}
	if at := strings.Index(text, "level="); at == 0 || at > 0 && strings.HasPrefix(text, "time=") {
		name, rest, _ := strings.Cut(text[at+len("level="):], " ")
		switch {
		case strings.HasPrefix(name, "ERROR"):
			level = logError
		case strings.HasPrefix(name, "WARN"):
			level = logWarn
		}
		if msg, ok := strings.CutPrefix(rest, "msg="); ok {
			if q, err := strconv.QuotedPrefix(msg); err == nil {
				if s, err := strconv.Unquote(q); err == nil {
					return level, s + msg[len(q):]
				}
			}
			return level, msg
		}
		return level, rest
	}
	low := strings.ToLower(text)
	switch {
	case strings.HasPrefix(low, "error"), strings.Contains(low, `"level":"error"`), strings.HasPrefix(low, "[error]"):
		level = logError
	case strings.HasPrefix(low, "warn"), strings.Contains(low, `"level":"warn"`), strings.HasPrefix(low, "[warn"):
		level = logWarn
	}
	return level, text
}
