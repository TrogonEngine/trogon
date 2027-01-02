package core_test

import (
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
)

// TestLogRingKeepsTheNewest: the ring keeps the newest records within its
// count bound, numbers them in order, and formats attributes as slog's
// text handler does, groups and WithAttrs included.
func TestLogRingKeepsTheNewest(t *testing.T) {
	r := core.NewLogRing(4, 0, slog.LevelDebug)
	log := slog.New(r.Handler()).With("plugin", "test").WithGroup("g")
	for i := range 10 {
		log.Info("record", "i", i, "note", "two words")
	}
	if r.Len() != 4 || r.Newest() != 10 {
		t.Fatalf("len %d, newest %d; want 4, 10", r.Len(), r.Newest())
	}
	got, older := r.Tail(slog.LevelDebug, 10)
	if len(got) != 4 || older {
		t.Fatalf("tail: %d records, older %v", len(got), older)
	}
	for i, e := range got {
		if e.Seq != uint64(7+i) || e.Message != "record" || e.Level != slog.LevelInfo || e.Time.IsZero() {
			t.Errorf("record %d: %+v", i, e)
		}
		if want := fmt.Sprintf(`plugin=test g.i=%d g.note="two words"`, 6+i); e.Attrs != want {
			t.Errorf("record %d: attrs %q, want %q", i, e.Attrs, want)
		}
	}
	got, older = r.Tail(slog.LevelDebug, 2)
	if len(got) != 2 || !older || got[0].Seq != 9 || got[1].Seq != 10 {
		t.Errorf("tail of 2: %+v, older %v", got, older)
	}
}

// TestLogRingByteBound: the byte bound drops the oldest records, keeps
// the newest one whatever its size, and long text is cut.
func TestLogRingByteBound(t *testing.T) {
	r := core.NewLogRing(100, 1000, slog.LevelInfo)
	log := slog.New(r.Handler())
	for range 20 {
		log.Info(strings.Repeat("x", 200))
	}
	if n := r.Len(); n < 1 || n > 4 {
		t.Errorf("%d records of 200 bytes kept under 1000 bytes", n)
	}
	log.Info(strings.Repeat("é", core.MaxLogEntryBytes))
	got, _ := r.Tail(slog.LevelInfo, 1)
	if r.Len() != 1 || len(got) != 1 || len(got[0].Message) > core.MaxLogEntryBytes || !strings.HasPrefix(got[0].Message, "éé") ||
		strings.ContainsRune(got[0].Message, '�') {
		t.Errorf("a huge record: len %d, message %d bytes", r.Len(), len(got[0].Message))
	}
	log.Debug("below the ring's level")
	if r.Newest() != 21 {
		t.Errorf("a debug record reached an info ring: newest %d", r.Newest())
	}
}

// TestLogRingAfter: paging after a cursor returns newer records oldest
// first, filters by level, reports records dropped before they were read,
// and moves the cursor past filtered records.
func TestLogRingAfter(t *testing.T) {
	r := core.NewLogRing(5, 0, slog.LevelDebug)
	log := slog.New(r.Handler())
	for i := range 8 { // 1..8; 4..8 kept
		lvl := slog.LevelInfo
		if i%2 == 1 {
			lvl = slog.LevelWarn
		}
		log.Log(t.Context(), lvl, "m", "i", i)
	}
	out, next, missed, more := r.After(1, slog.LevelDebug, 2)
	if len(out) != 2 || out[0].Seq != 4 || out[1].Seq != 5 || next != 5 || missed != 2 || !more {
		t.Fatalf("after 1: %d records, next %d, missed %d, more %v", len(out), next, missed, more)
	}
	out, next, missed, more = r.After(next, slog.LevelWarn, 10)
	// Seqs 6..8 are i 5..7: warn at i 5 and 7.
	if len(out) != 2 || out[0].Seq != 6 || out[1].Seq != 8 || next != 8 || missed != 0 || more {
		t.Fatalf("after 5 at warn: %+v, next %d, missed %d, more %v", out, next, missed, more)
	}
	out, next, _, more = r.After(8, slog.LevelDebug, 10)
	if len(out) != 0 || next != 8 || more {
		t.Errorf("after the newest: %+v, next %d, more %v", out, next, more)
	}
	// Only filtered records remain: the cursor still moves past them.
	log.Info("info only")
	out, next, _, _ = r.After(8, slog.LevelError, 10)
	if len(out) != 0 || next != 9 {
		t.Errorf("filtered: %+v, next %d; want none, 9", out, next)
	}
}

// TestLogRingUnderRedaction: installed under the redact handler, as the
// hosts do, the ring keeps no secret.
func TestLogRingUnderRedaction(t *testing.T) {
	const secret = "open-sesame-builder-01"
	r := core.NewLogRing(0, 0, slog.LevelDebug)
	log := slog.New(core.NewRedactHandler(r.Handler(), secret))
	log.Info("auth with "+secret, "header", "Authorization: Bearer abcdefghijklmnop", "echo", secret)
	got, _ := r.Tail(slog.LevelDebug, 1)
	if len(got) != 1 {
		t.Fatal("no record")
	}
	text := got[0].Message + " " + got[0].Attrs
	if strings.Contains(text, secret) || strings.Contains(text, "abcdefghijklmnop") || !strings.Contains(text, core.Redacted) {
		t.Errorf("the ring kept a secret: %q", text)
	}
}
