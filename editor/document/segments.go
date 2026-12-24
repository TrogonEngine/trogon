package document

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"slices"
	"sort"
)

// A save seals the active file in place. Its successor starts at End,
// the next logical byte offset. Offsets and revision identities therefore
// survive rotation, even when undo crosses a saved branch. Old journals
// without a segment table are a single active file starting at zero.
type segment struct {
	End          int64
	Revision     uint64
	Count        int
	Base, Digest [32]byte
}

func partSuffix(start int64) string {
	if start == 0 {
		return ""
	}
	return fmt.Sprintf(".part-%016x", start)
}

func (j *journal) tail() int64 {
	if len(j.segments) == 0 {
		return 0
	}
	return j.segments[len(j.segments)-1].End
}

func (j *journal) locate(offset int64) (string, int64) {
	i := sort.Search(len(j.segments), func(i int) bool { return j.segments[i].End > offset })
	var start int64
	if i > 0 {
		start = j.segments[i-1].End
	}
	return j.path + partSuffix(start), offset - start
}

func (m marker) validate() error {
	if m.Barrier < 0 || m.Barrier > m.Count {
		return errors.New("invalid save marker")
	}
	var prev segment
	for _, s := range m.Segments {
		if s.End <= 0 || s.Revision > uint64(s.End) || s.Count <= prev.Count || s.Count > m.Count || s.End-prev.End < int64(s.Count-prev.Count) || s.End <= prev.End {
			return errors.New("invalid journal segment")
		}
		prev = s
	}
	if len(m.Segments) > 0 && prev.Count != m.Count {
		return errors.New("incomplete segment table")
	}
	return nil
}

// journalPosition is where the journal stands, taken on the document thread
// for a save that seals it from another goroutine.
type journalPosition struct {
	path           string
	count, barrier int
	end            int64
	segments       []segment
}

func (j *journal) position() journalPosition {
	return journalPosition{j.path, j.count, j.barrier, j.end, j.segments}
}

func (p journalPosition) tail() int64 {
	if len(p.segments) == 0 {
		return 0
	}
	return p.segments[len(p.segments)-1].End
}

// Only publish the new table when both the scene and its marker have
// been committed. Until then the existing file remains the active tail.
func (j *journal) prepareMarker(base [32]byte, revision uint64) (marker, error) {
	return j.position().marker(base, revision)
}

// marker seals the active file at p.end. The records up to there must be
// on disk, and none after it.
func (p journalPosition) marker(base [32]byte, revision uint64) (marker, error) {
	m := marker{Base: base, Count: p.count, Barrier: p.barrier, Segments: p.segments}
	start := p.tail()
	if start == p.end {
		return m, nil
	}
	f, err := os.Open(p.path + partSuffix(start))
	if err != nil {
		return marker{}, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return marker{}, err
	}
	if n != p.end-start {
		return marker{}, ErrExternal
	}
	// A successor already on disk would be interpreted as unsaved edits.
	if _, err := os.Lstat(p.path + partSuffix(p.end)); !errors.Is(err, os.ErrNotExist) {
		if err != nil {
			return marker{}, err
		}
		return marker{}, ErrExternal
	}
	s := segment{End: p.end, Revision: revision, Count: p.count, Base: base, Digest: [32]byte(h.Sum(nil))}
	m.Segments = append(slices.Clip(p.segments), s)
	return m, m.validate()
}

// rotate installs the segment table of a published marker and releases
// the records a save in flight held back for the new active file.
func (j *journal) rotate(m marker) {
	j.ioMu.Lock()
	j.segments = m.Segments
	j.mu.Lock()
	j.sealed = false
	j.mu.Unlock()
	j.ioMu.Unlock()
}

// Scan one file at a time. Validate each sealed file before exposing
// any bytes from the next file, especially the uncommitted tail.
type logReader struct {
	path     string
	segments []segment
	f        *os.File
	digest   hash.Hash
	offset   int64
	count    int
}

func (j *journal) openLog() (*logReader, error) {
	f, err := os.Open(j.path)
	if err != nil {
		return nil, err
	}
	return &logReader{path: j.path, segments: j.segments, f: f, digest: sha256.New()}, nil
}

func (l *logReader) Close() error {
	if l.f == nil {
		return nil
	}
	err := l.f.Close()
	l.f = nil
	return err
}

func (l *logReader) Read(b []byte) (int, error) {
	for l.f != nil {
		n, err := l.f.Read(b)
		if len(l.segments) == 0 {
			return n, err
		}
		s := l.segments[0]
		if n > 0 {
			l.offset += int64(n)
			l.count += bytes.Count(b[:n], []byte{10})
			if l.offset > s.End {
				return 0, ErrExternal
			}
			l.digest.Write(b[:n])
			return n, nil
		}
		if err != io.EOF {
			return 0, err
		}
		if l.count != s.Count || l.offset != s.End || [32]byte(l.digest.Sum(nil)) != s.Digest {
			return 0, fmt.Errorf("journal segment ending at record %d: %w", s.Count, ErrExternal)
		}
		if err = l.Close(); err != nil {
			return 0, err
		}
		l.segments = l.segments[1:]
		l.digest.Reset()
		l.f, err = os.Open(l.path + partSuffix(s.End))
		if errors.Is(err, os.ErrNotExist) && len(l.segments) == 0 {
			return 0, io.EOF
		}
		if err != nil {
			return 0, err
		}
	}
	return 0, io.EOF
}
