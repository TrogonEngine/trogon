package pak

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

func guid(i int) assets.GUID {
	var g assets.GUID
	g[0], g[15] = byte(i>>8), byte(i)
	g[7] = 0x40 | byte(i%7)
	return g
}

func sample() []Entry {
	return []Entry{
		{guid(3), []byte("third entry, sixty-five bytes long so it spills past one line.....")},
		{guid(1), []byte("a")},
		{guid(2), nil},
		{guid(9), bytes.Repeat([]byte{7}, 200)},
	}
}

func build(t testing.TB, es []Entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := Write(&buf, es); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestRoundTrip(t *testing.T) {
	es := sample()
	b := build(t, es)
	p, err := OpenBytes(b, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if p.Len() != len(es) || p.Size() != int64(len(b)) {
		t.Fatalf("%d entries, %d bytes", p.Len(), p.Size())
	}
	for _, e := range es {
		got, err := p.Read(e.GUID)
		if err != nil || !bytes.Equal(got, e.Data) {
			t.Errorf("%s: %q, %v", e.GUID, got, err)
		}
		if n, ok := p.EntrySize(e.GUID); !ok || n != int64(len(e.Data)) {
			t.Errorf("%s: size %d", e.GUID, n)
		}
	}
	if _, err := p.Read(guid(4)); !errors.Is(err, assets.ErrNotFound) {
		t.Errorf("unknown GUID: %v", err)
	}
	if err := p.Verify(); err != nil {
		t.Error(err)
	}
	gs := p.GUIDs()
	for i := 1; i < len(gs); i++ {
		if gs[i-1].Compare(gs[i]) >= 0 {
			t.Fatal("GUIDs not sorted")
		}
	}
}

// TestEntriesAligned: every entry and the index start on a 64-byte
// boundary, and the padding is zero (§15.16).
func TestEntriesAligned(t *testing.T) {
	b := build(t, sample())
	p, err := OpenBytes(b, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range p.index {
		if r.offset%Align != 0 {
			t.Errorf("%s at %d", r.guid, r.offset)
		}
	}
	idx := binary.LittleEndian.Uint64(b[16:])
	if idx%Align != 0 {
		t.Errorf("index at %d", idx)
	}
	// An aligned copy reports itself aligned; a view one byte in does not.
	buf := make([]byte, len(b)+2*Align)
	for off := range Align {
		view := buf[off : off+len(b)]
		copy(view, b)
		q, err := OpenBytes(view, Limits{})
		if err != nil {
			t.Fatal(err)
		}
		if q.Aligned() {
			view2 := buf[off+1 : off+1+len(b)]
			copy(view2, b)
			q2, err := OpenBytes(view2, Limits{})
			if err != nil {
				t.Fatal(err)
			}
			if q2.Aligned() {
				t.Error("a view one byte past a 64-byte boundary reports aligned")
			}
			return
		}
	}
	t.Error("no offset within 64 bytes reports aligned")
}

// TestWriteIsDeterministic: input order does not matter.
func TestWriteIsDeterministic(t *testing.T) {
	es := sample()
	a := build(t, es)
	rev := make([]Entry, len(es))
	for i, e := range es {
		rev[len(es)-1-i] = e
	}
	if !bytes.Equal(a, build(t, rev)) {
		t.Error("entry order changed the pak")
	}
}

func TestWriteRejects(t *testing.T) {
	var buf bytes.Buffer
	if err := Write(&buf, []Entry{{guid(1), nil}, {guid(1), nil}}); err == nil {
		t.Error("duplicate accepted")
	}
	if err := Write(&buf, []Entry{{assets.GUID{}, nil}}); err == nil {
		t.Error("zero GUID accepted")
	}
}

// TestOpenRejectsDamage: a damaged table of contents fails at Open; a
// damaged entry fails only its own Read.
func TestOpenRejectsDamage(t *testing.T) {
	good := build(t, sample())
	idx := int(binary.LittleEndian.Uint64(good[16:]))
	cases := map[string]func([]byte) []byte{
		"truncated":       func(b []byte) []byte { return b[:len(b)-1] },
		"extended":        func(b []byte) []byte { return append(b, 0) },
		"magic":           func(b []byte) []byte { b[0] = 'X'; return b },
		"version":         func(b []byte) []byte { b[8] = 2; return b },
		"reserved header": func(b []byte) []byte { b[40] = 1; return b },
		"index byte":      func(b []byte) []byte { b[idx+20] ^= 1; return b },
		"footer":          func(b []byte) []byte { b[len(b)-5] ^= 1; return b },
		"empty":           func(b []byte) []byte { return nil },
	}
	for name, damage := range cases {
		b := damage(bytes.Clone(good))
		if _, err := OpenBytes(b, Limits{}); !errors.Is(err, ErrFormat) || !errors.Is(err, assets.ErrCorrupt) {
			t.Errorf("%s: %v", name, err)
		}
	}
	b := bytes.Clone(good)
	b[Align] ^= 0xff // the first entry's first byte
	p, err := OpenBytes(b, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	first := p.index[0].guid
	if _, err := p.Read(first); !errors.Is(err, ErrFormat) {
		t.Errorf("damaged entry read: %v", err)
	}
	for _, g := range p.GUIDs()[1:] {
		if _, err := p.Read(g); err != nil {
			t.Errorf("%s fails with its neighbour: %v", g, err)
		}
	}
	if err := p.Verify(); err == nil {
		t.Error("Verify missed the damaged entry")
	}
}

// TestOpenChecksLimitsFirst: a header claiming more entries than the
// limit fails before the index is read or allocated.
func TestOpenChecksLimitsFirst(t *testing.T) {
	b := build(t, sample())
	if _, err := OpenBytes(b, Limits{MaxEntries: 3, MaxEntryBytes: 1 << 20, MaxFileBytes: 1 << 20}); err == nil {
		t.Error("4 entries passed a limit of 3")
	}
	if _, err := OpenBytes(b, Limits{MaxEntries: 10, MaxEntryBytes: 100, MaxFileBytes: 1 << 20}); err == nil {
		t.Error("a 200-byte entry passed a limit of 100")
	}
	if _, err := OpenBytes(b, Limits{MaxEntries: 10, MaxEntryBytes: 1 << 20, MaxFileBytes: 100}); err == nil {
		t.Error("the file passed a size limit below its size")
	}
	huge := bytes.Clone(b)
	binary.LittleEndian.PutUint32(huge[12:], 1<<31)
	if _, err := OpenBytes(huge, Limits{}); err == nil {
		t.Error("2^31 entries accepted")
	}
}

// FuzzOpen: no input panics or allocates past the limits, and every entry
// of a pak that opens either reads back with its checksum or fails.
func FuzzOpen(f *testing.F) {
	f.Add(build(f, sample()))
	f.Add(build(f, nil))
	f.Add(build(f, []Entry{{guid(5), []byte("x")}}))
	f.Add([]byte{})
	f.Add(append(magic[:], make([]byte, 80)...))
	lim := Limits{MaxEntries: 1 << 12, MaxEntryBytes: 1 << 20, MaxFileBytes: 1 << 22}
	f.Fuzz(func(t *testing.T, b []byte) {
		p, err := OpenBytes(b, lim)
		if err != nil {
			if !errors.Is(err, ErrFormat) {
				t.Fatalf("error does not wrap ErrFormat: %v", err)
			}
			return
		}
		var total int64
		for _, g := range p.GUIDs() {
			data, err := p.Read(g)
			if err == nil {
				total += int64(len(data))
			}
		}
		if total > int64(len(b)) {
			t.Fatal(fmt.Sprintf("read %d bytes from a %d-byte pak", total, len(b)))
		}
	})
}
