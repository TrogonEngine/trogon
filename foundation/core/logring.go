package core

import (
	"bytes"
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
)

// The default bounds of a [LogRing].
const (
	// DefaultLogRecords is the most records a ring keeps by default.
	DefaultLogRecords = 1024
	// DefaultLogBytes is the most bytes of text a ring keeps by default.
	DefaultLogBytes = 1 << 20
	// MaxLogEntryBytes caps the message, and separately the attributes,
	// of one entry; longer text is cut, at a UTF-8 boundary.
	MaxLogEntryBytes = 8 << 10
)

// logEntryOverhead is what an entry costs a ring beyond its text.
const logEntryOverhead = 64

// LogEntry is one record kept by a [LogRing].
type LogEntry struct {
	// Seq numbers the ring's records from 1, in the order they arrived.
	Seq     uint64
	Time    time.Time
	Level   slog.Level
	Message string
	// Attrs are the record's attributes in slog's text form ("k=v
	// g.k=v"), those added with WithAttrs first; empty without any.
	Attrs string
}

func (e *LogEntry) size() int { return logEntryOverhead + len(e.Message) + len(e.Attrs) }

// LogRing is the bounded in-memory sink of log records that feeds
// logs.tail and the editor's console (blueprint §3: "log/slog into a
// ring-buffer sink feeding stdout, the Editor Console, and logs.tail"). It
// keeps the newest records within a count and a byte bound, dropping the
// oldest. Records reach it through [LogRing.Handler], usually beside the
// stdout handler in a [slog.MultiHandler].
//
// A ring keeps what it is given. Install it under [NewRedactHandler], as
// in
//
//	slog.New(core.NewRedactHandler(slog.NewMultiHandler(text, ring.Handler()), secrets...))
//
// so secrets are masked before a record is kept; readers that serve the
// ring to others (logs.tail) redact again with what they know.
//
// A LogRing is safe for concurrent use.
type LogRing struct {
	level slog.Leveler

	mu         sync.Mutex
	maxRecords int
	maxBytes   int
	ring       []LogEntry // len(ring) == maxRecords once full
	head       int        // index of the oldest entry
	n          int        // entries kept
	bytes      int        // their size
	seq        uint64     // Seq of the newest entry ever added
}

// NewLogRing returns a ring that keeps at most maxRecords records and
// maxBytes bytes of their text (zero or less takes [DefaultLogRecords]
// and [DefaultLogBytes]), and accepts records at level and above (nil
// means slog.LevelInfo).
func NewLogRing(maxRecords, maxBytes int, level slog.Leveler) *LogRing {
	if maxRecords <= 0 {
		maxRecords = DefaultLogRecords
	}
	if maxBytes <= 0 {
		maxBytes = DefaultLogBytes
	}
	if level == nil {
		level = slog.LevelInfo
	}
	return &LogRing{level: level, maxRecords: maxRecords, maxBytes: maxBytes}
}

// Handler returns a [slog.Handler] that adds every record it handles to
// the ring.
func (r *LogRing) Handler() slog.Handler { return &logRingHandler{r: r} }

// Newest returns the Seq of the newest record ever added, or 0.
func (r *LogRing) Newest() uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.seq
}

// Len returns the number of records kept.
func (r *LogRing) Len() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.n
}

// add keeps e, giving it the next Seq, and drops the oldest records
// beyond the bounds. The newest record is always kept.
func (r *LogRing) add(e LogEntry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seq++
	e.Seq = r.seq
	if r.n == len(r.ring) && len(r.ring) < r.maxRecords {
		// Grow, unrolled oldest first.
		grown := make([]LogEntry, 0, min(max(2*len(r.ring), 16), r.maxRecords))
		for i := range r.n {
			grown = append(grown, r.ring[(r.head+i)%len(r.ring)])
		}
		r.ring = grown[:cap(grown)]
		r.head = 0
	}
	if r.n == len(r.ring) {
		r.dropOldest()
	}
	r.ring[(r.head+r.n)%len(r.ring)] = e
	r.n++
	r.bytes += e.size()
	for r.n > 1 && r.bytes > r.maxBytes {
		r.dropOldest()
	}
}

func (r *LogRing) dropOldest() {
	r.bytes -= r.ring[r.head].size()
	r.ring[r.head] = LogEntry{}
	r.head = (r.head + 1) % len(r.ring)
	r.n--
}

// at returns the i-th kept entry, oldest first. r.mu is held.
func (r *LogRing) at(i int) *LogEntry { return &r.ring[(r.head+i)%len(r.ring)] }

// After returns up to limit records at minLevel or above that came after
// the record numbered after, oldest first. next is the Seq to continue
// after: the last record examined, which is the newest when nothing
// remains. missed counts the records after after that the ring dropped
// before they were read; more reports that records remain to examine.
func (r *LogRing) After(after uint64, minLevel slog.Level, limit int) (out []LogEntry, next, missed uint64, more bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if after >= r.seq {
		return nil, after, 0, false
	}
	next = after
	if oldest := r.at(0).Seq; after+1 < oldest { // r.n > 0: the newest is always kept
		missed = oldest - after - 1
	}
	for i := range r.n {
		e := r.at(i)
		if e.Seq <= after {
			continue
		}
		if len(out) >= limit {
			return out, next, missed, true
		}
		next = e.Seq
		if e.Level >= minLevel {
			out = append(out, *e)
		}
	}
	return out, next, missed, false
}

// Tail returns the newest limit records at minLevel or above, oldest
// first. older reports that the ring keeps older records at that level.
func (r *LogRing) Tail(minLevel slog.Level, limit int) (out []LogEntry, older bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := r.n - 1; i >= 0; i-- {
		e := r.at(i)
		if e.Level < minLevel {
			continue
		}
		if len(out) >= limit {
			older = true
			break
		}
		out = append(out, *e)
	}
	slices.Reverse(out)
	return out, older
}

// logRingHandler is the ring's slog.Handler. ops replays WithAttrs and
// WithGroup on the text handler each record is formatted with.
type logRingHandler struct {
	r   *LogRing
	ops []func(slog.Handler) slog.Handler
}

func (h *logRingHandler) Enabled(_ context.Context, l slog.Level) bool {
	return l >= h.r.level.Level()
}

func (h *logRingHandler) Handle(ctx context.Context, rec slog.Record) error {
	var buf bytes.Buffer
	var th slog.Handler = slog.NewTextHandler(&buf, nil)
	for _, op := range h.ops {
		th = op(th)
	}
	// A zero time is left out, and the level and the empty message lead
	// the line; what follows is the attributes.
	bare := slog.NewRecord(time.Time{}, rec.Level, "", 0)
	rec.Attrs(func(a slog.Attr) bool {
		bare.AddAttrs(a)
		return true
	})
	if err := th.Handle(ctx, bare); err != nil {
		return err
	}
	attrs := strings.TrimSuffix(buf.String(), "\n")
	attrs = strings.TrimPrefix(attrs, "level="+rec.Level.String()+` msg=""`)
	attrs = strings.TrimPrefix(attrs, " ")
	t := rec.Time
	if t.IsZero() {
		t = time.Now()
	}
	h.r.add(LogEntry{Time: t, Level: rec.Level, Message: cutText(rec.Message, MaxLogEntryBytes),
		Attrs: cutText(attrs, MaxLogEntryBytes)})
	return nil
}

func (h *logRingHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if len(attrs) == 0 {
		return h
	}
	attrs = slices.Clone(attrs)
	return h.with(func(t slog.Handler) slog.Handler { return t.WithAttrs(attrs) })
}

func (h *logRingHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	return h.with(func(t slog.Handler) slog.Handler { return t.WithGroup(name) })
}

func (h *logRingHandler) with(op func(slog.Handler) slog.Handler) slog.Handler {
	return &logRingHandler{r: h.r, ops: append(slices.Clip(h.ops), op)}
}

// cutText returns s cut to at most n bytes, at a UTF-8 boundary.
func cutText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n]
}
