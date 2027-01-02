// Package pak reads and writes .pak files: the baked assets of a release
// build in one file, embedded in the binary with //go:embed or read from a
// sidecar file next to it (§11, §15.16).
//
// # Layout
//
// Every integer is little-endian. A pak is a header, the entries, the
// index and a footer:
//
//	offset  size  field
//	     0     8  magic "G3PAK\r\n\x1a"
//	     8     4  format version (1)
//	    12     4  entry count
//	    16     8  index offset (a multiple of 64)
//	    24     8  file size
//	    32    32  zero
//	    64        entries, each at an offset that is a multiple of 64,
//	              in index order, separated by zero padding
//	              index: one 40-byte record per entry, sorted by GUID:
//	                guid [16] | offset u64 | size u64 | crc32c u32 | zero u32
//	              footer (16 bytes):
//	                magic "G3PKEND\x00" | crc32c u32 | zero u32
//
// The footer's CRC-32C (Castagnoli) covers the header and the index, so a
// truncated, extended or damaged table of contents fails at [Open]. Each
// entry has its own CRC-32C, checked when the entry is read: a damaged
// entry fails alone, with its GUID in the error, and does not stop the
// rest of the pak from loading (§15.19: a room that fails to load).
//
// # Alignment
//
// Entries start on 64-byte boundaries so a mapped or embedded pak can be
// viewed in place by code that needs aligned data (§15.16). [Open] checks
// every entry's offset, and [Reader.Aligned] reports whether the bytes
// behind an in-memory pak start on such a boundary. Neither is a promise
// the reader relies on: [Reader.Read] copies.
//
// # Hostile files
//
// A pak can come from a modding tool or a damaged download. Open checks
// the entry count and every offset and size against the file size and a
// [Limits] table before it allocates anything sized by the file, and
// refuses overlapping, unsorted, duplicated or misaligned entries.
//
// # Determinism
//
// [Write] depends only on the entries: they are sorted by GUID and laid
// out with fixed padding, and the file holds no time, path or host name.
// The same baked bytes give the same pak, byte for byte.
package pak

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"reflect"
	"slices"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// Format constants.
const (
	Version    = 1
	Align      = 64
	headerSize = 64
	recordSize = 40
	footerSize = 16
)

var (
	magic       = [8]byte{'G', '3', 'P', 'A', 'K', '\r', '\n', 0x1a}
	footerMagic = [8]byte{'G', '3', 'P', 'K', 'E', 'N', 'D', 0}
	castagnoli  = crc32.MakeTable(crc32.Castagnoli)
)

// ErrFormat is wrapped by every error about a malformed pak. It wraps
// assets.ErrCorrupt, so loaders treat a bad pak as corrupt data.
var ErrFormat = fmt.Errorf("%w: pak", assets.ErrCorrupt)

// Limits bound what a pak may hold before the reader allocates for it
// (§15.15: check counts against a limits table before allocating).
type Limits struct {
	MaxEntries    int   // entries in one pak
	MaxEntryBytes int64 // bytes of one entry
	MaxFileBytes  int64 // bytes of the whole pak
}

// DefaultLimits is the engine's table: a million entries, entries up to
// assets.DefaultLimits().MaxFileBytes and paks up to 4 GiB.
func DefaultLimits() Limits {
	return Limits{MaxEntries: 1 << 20, MaxEntryBytes: assets.DefaultLimits().MaxFileBytes, MaxFileBytes: 4 << 30}
}

// Entry is one baked asset to write.
type Entry struct {
	GUID assets.GUID
	Data []byte
}

// pad returns n rounded up to a multiple of Align.
func pad(n int64) int64 { return (n + Align - 1) &^ (Align - 1) }

// Write writes entries as a pak to w. Entries are sorted by GUID; a
// duplicate GUID or a zero GUID is an error. Write is deterministic.
func Write(w io.Writer, entries []Entry) error {
	es := slices.Clone(entries)
	slices.SortFunc(es, func(a, b Entry) int { return a.GUID.Compare(b.GUID) })
	for i, e := range es {
		if e.GUID.IsZero() {
			return errors.New("pak: zero GUID")
		}
		if i > 0 && es[i-1].GUID == e.GUID {
			return fmt.Errorf("pak: duplicate entry %s", e.GUID)
		}
	}
	index := make([]byte, 0, len(es)*recordSize)
	off := int64(headerSize)
	for _, e := range es {
		index = append(index, e.GUID[:]...)
		index = binary.LittleEndian.AppendUint64(index, uint64(off))
		index = binary.LittleEndian.AppendUint64(index, uint64(len(e.Data)))
		index = binary.LittleEndian.AppendUint32(index, crc32.Checksum(e.Data, castagnoli))
		index = binary.LittleEndian.AppendUint32(index, 0)
		off = pad(off + int64(len(e.Data)))
	}
	indexOff := off
	size := indexOff + int64(len(index)) + footerSize
	header := make([]byte, headerSize)
	copy(header, magic[:])
	binary.LittleEndian.PutUint32(header[8:], Version)
	binary.LittleEndian.PutUint32(header[12:], uint32(len(es)))
	binary.LittleEndian.PutUint64(header[16:], uint64(indexOff))
	binary.LittleEndian.PutUint64(header[24:], uint64(size))
	sum := crc32.Update(crc32.Checksum(header, castagnoli), castagnoli, index)
	footer := make([]byte, 0, footerSize)
	footer = append(footer, footerMagic[:]...)
	footer = binary.LittleEndian.AppendUint32(footer, sum)
	footer = binary.LittleEndian.AppendUint32(footer, 0)

	var zeros [Align]byte
	if _, err := w.Write(header); err != nil {
		return err
	}
	at := int64(headerSize)
	for _, e := range es {
		if _, err := w.Write(e.Data); err != nil {
			return err
		}
		at += int64(len(e.Data))
		if gap := pad(at) - at; gap > 0 {
			if _, err := w.Write(zeros[:gap]); err != nil {
				return err
			}
			at += gap
		}
	}
	if _, err := w.Write(index); err != nil {
		return err
	}
	_, err := w.Write(footer)
	return err
}

type record struct {
	guid   assets.GUID
	offset int64
	size   int64
	crc    uint32
}

// Reader reads entries from a pak on demand. It is safe for concurrent
// use: it holds only the index, and reads through an io.ReaderAt.
type Reader struct {
	r       io.ReaderAt
	size    int64
	lim     Limits
	index   []record
	aligned bool
}

// OpenBytes opens a pak held in memory, such as one embedded with
// //go:embed. The bytes are read, never written.
func OpenBytes(b []byte, lim Limits) (*Reader, error) {
	p, err := Open(bytes.NewReader(b), int64(len(b)), lim)
	if err != nil {
		return nil, err
	}
	p.aligned = len(b) == 0 || reflect.ValueOf(b).Pointer()%Align == 0
	return p, nil
}

// Open reads and checks the header, index and footer of the pak of size
// bytes behind r: the startup check. It reads no entry.
func Open(r io.ReaderAt, size int64, lim Limits) (*Reader, error) {
	if lim == (Limits{}) {
		lim = DefaultLimits()
	}
	bad := func(format string, args ...any) error {
		return fmt.Errorf("%w: %s", ErrFormat, fmt.Sprintf(format, args...))
	}
	if size < headerSize+footerSize {
		return nil, bad("%d bytes is too short", size)
	}
	if size > lim.MaxFileBytes {
		return nil, bad("%d bytes is over the %d-byte limit", size, lim.MaxFileBytes)
	}
	header := make([]byte, headerSize)
	if _, err := r.ReadAt(header, 0); err != nil {
		return nil, bad("header: %v", err)
	}
	if !bytes.Equal(header[:8], magic[:]) {
		return nil, bad("not a pak")
	}
	if v := binary.LittleEndian.Uint32(header[8:]); v != Version {
		return nil, bad("format version %d, want %d", v, Version)
	}
	count := int64(binary.LittleEndian.Uint32(header[12:]))
	indexOff := binary.LittleEndian.Uint64(header[16:])
	if declared := binary.LittleEndian.Uint64(header[24:]); declared != uint64(size) {
		return nil, bad("header says %d bytes, file has %d (truncated or extended)", declared, size)
	}
	for _, b := range header[32:] {
		if b != 0 {
			return nil, bad("reserved header bytes are set")
		}
	}
	if count > int64(lim.MaxEntries) {
		return nil, bad("%d entries is over the limit of %d", count, lim.MaxEntries)
	}
	if indexOff%Align != 0 || indexOff < headerSize || indexOff > uint64(size) ||
		uint64(size)-indexOff != uint64(count*recordSize+footerSize) {
		return nil, bad("index at %d does not hold %d entries before the footer", indexOff, count)
	}
	tail := make([]byte, count*recordSize+footerSize)
	if _, err := r.ReadAt(tail, int64(indexOff)); err != nil {
		return nil, bad("index: %v", err)
	}
	index, footer := tail[:count*recordSize], tail[count*recordSize:]
	if !bytes.Equal(footer[:8], footerMagic[:]) || binary.LittleEndian.Uint32(footer[12:]) != 0 {
		return nil, bad("bad footer")
	}
	if sum := crc32.Update(crc32.Checksum(header, castagnoli), castagnoli, index); sum != binary.LittleEndian.Uint32(footer[8:]) {
		return nil, bad("header or index checksum mismatch")
	}
	p := &Reader{r: r, size: size, lim: lim, index: make([]record, count)}
	end := int64(headerSize)
	for i := range p.index {
		b := index[i*recordSize:]
		rec := record{
			offset: int64(binary.LittleEndian.Uint64(b[16:])),
			size:   int64(binary.LittleEndian.Uint64(b[24:])),
			crc:    binary.LittleEndian.Uint32(b[32:]),
		}
		copy(rec.guid[:], b[:16])
		switch {
		case binary.LittleEndian.Uint32(b[36:]) != 0:
			return nil, bad("entry %d: reserved bytes are set", i)
		case rec.guid.IsZero():
			return nil, bad("entry %d: zero GUID", i)
		case i > 0 && p.index[i-1].guid.Compare(rec.guid) >= 0:
			return nil, bad("entry %d (%s): index is not sorted or has a duplicate", i, rec.guid)
		case rec.offset < 0 || rec.offset%Align != 0:
			return nil, bad("entry %s: offset %d is not %d-byte aligned", rec.guid, rec.offset, Align)
		case rec.offset < end:
			return nil, bad("entry %s: offset %d overlaps the previous entry", rec.guid, rec.offset)
		case rec.size < 0 || rec.size > lim.MaxEntryBytes:
			return nil, bad("entry %s: %d bytes is over the limit of %d", rec.guid, rec.size, lim.MaxEntryBytes)
		case rec.size > int64(indexOff)-rec.offset:
			return nil, bad("entry %s: runs past the index", rec.guid)
		}
		end = rec.offset + rec.size
		p.index[i] = rec
	}
	return p, nil
}

// Len returns the number of entries.
func (p *Reader) Len() int { return len(p.index) }

// Size returns the pak's size in bytes.
func (p *Reader) Size() int64 { return p.size }

// Aligned reports whether the pak's bytes start on a 64-byte boundary in
// memory, so entries can be viewed in place. It is false for a pak not
// opened with [OpenBytes].
func (p *Reader) Aligned() bool { return p.aligned }

// GUIDs returns the entries' GUIDs in index order.
func (p *Reader) GUIDs() []assets.GUID {
	out := make([]assets.GUID, len(p.index))
	for i, r := range p.index {
		out[i] = r.guid
	}
	return out
}

func (p *Reader) find(g assets.GUID) (record, bool) {
	i, ok := slices.BinarySearchFunc(p.index, g, func(r record, g assets.GUID) int { return r.guid.Compare(g) })
	if !ok {
		return record{}, false
	}
	return p.index[i], true
}

// EntrySize returns the size of entry g.
func (p *Reader) EntrySize(g assets.GUID) (int64, bool) {
	r, ok := p.find(g)
	return r.size, ok
}

// Read returns a copy of entry g after checking its CRC. An unknown GUID
// is an error wrapping assets.ErrNotFound; a damaged entry, one wrapping
// [ErrFormat].
func (p *Reader) Read(g assets.GUID) ([]byte, error) {
	r, ok := p.find(g)
	if !ok {
		return nil, assets.NotFound(g)
	}
	b := make([]byte, r.size)
	if _, err := p.r.ReadAt(b, r.offset); err != nil {
		return nil, fmt.Errorf("pak entry %s: %w", g, err)
	}
	if crc32.Checksum(b, castagnoli) != r.crc {
		return nil, fmt.Errorf("%w: entry %s does not match its checksum", ErrFormat, g)
	}
	return b, nil
}

// Verify reads every entry and checks its checksum, returning the joined
// errors of the damaged ones.
func (p *Reader) Verify() error {
	var errs []error
	for _, r := range p.index {
		if _, err := p.Read(r.guid); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
