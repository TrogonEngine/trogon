package filehistory

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

// A store is a folder with
//
//	journal       one JSON line per entry, the header first
//	objects/ab/…  the contents of files, named by their SHA-256
//
// The journal starts with the files the history begins with. An unfinished
// last line, left by a crash, is dropped.
const (
	journalName = "journal"
	format      = 1

	kindBase = "base" // a file the history starts with
	kindSame = "same" // a file written again with the same contents
)

type header struct {
	Format int       `json:"format"`
	ID     string    `json:"id"`
	Since  time.Time `json:"since"`
	Newest uint64    `json:"newest"` // before the first record
}

type entry struct {
	Kind string      `json:"kind"`
	Seq  uint64      `json:"seq,omitempty"`
	Time time.Time   `json:"time,omitzero"`
	Path string      `json:"path"`
	Size int64       `json:"size,omitempty"`
	Mod  time.Time   `json:"mod,omitzero"`
	Perm fs.FileMode `json:"perm,omitempty"`
	Hash string      `json:"hash,omitempty"`
}

type object struct {
	size int64
	refs int // current paths with these contents
}

type store struct {
	lock    *core.InstanceLock
	dir     string
	journal *os.File
	same    int // kindSame entries since the last compaction
	objects map[string]object
	sizes   map[int64]int // current objects of each size
	bytes   int64         // all objects
	current int64         // objects still needed after dropping all old versions
	fresh   bool          // no scan has finished in it
}

// open reads the store, or creates it.
func (l *Log) open() error {
	dir, err := filepath.Abs(l.cfg.Dir)
	if err != nil {
		return err
	}
	root, err := filepath.Abs(l.root)
	if err != nil {
		return err
	}
	if rel, err := filepath.Rel(root, dir); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		if rel == "." || !ignored(filepath.ToSlash(rel)) {
			return errors.New("inside the watched folder the store needs a hidden folder, such as .trogon/history")
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "objects"), 0o700); err != nil {
		return err
	}
	// Keep the copies out of the project's repository.
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("*\n"), 0o600); err != nil {
		return err
	}
	s := &store{dir: dir, objects: map[string]object{}, sizes: map[int64]int{}}
	// Two engines would write over each other's journal.
	if s.lock, err = core.LockInstance(dir); err != nil {
		return err
	}
	if err := l.load(s); err != nil {
		return errors.Join(err, s.close())
	}
	l.store = s
	return nil
}

// load reads what s holds, or starts it.
func (l *Log) load(s *store) error {
	err := filepath.WalkDir(filepath.Join(s.dir, "objects"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if len(d.Name()) != 2*sha256.Size {
			return os.Remove(p) // left by a crash
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		s.objects[d.Name()] = object{size: info.Size()}
		s.bytes += info.Size()
		return nil
	})
	if err != nil {
		return err
	}
	name := filepath.Join(s.dir, journalName)
	data, err := os.ReadFile(name)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	valid, err := l.replay(data, s)
	if err != nil {
		return err
	}
	if valid == 0 {
		s.fresh = true
		return l.compact(s)
	}
	if s.journal, err = os.OpenFile(name, os.O_RDWR, 0o600); err != nil {
		return err
	}
	if err := s.journal.Truncate(int64(valid)); err != nil {
		return err
	}
	_, err = s.journal.Seek(int64(valid), io.SeekStart)
	return err
}

// kindReady marks the end of the first scan: a store without it starts over.
const kindReady = "ready"

// replay reads the journal and returns the length of its whole lines, or 0
// for a journal that has to start over.
func (l *Log) replay(data []byte, s *store) (int, error) {
	end := bytes.LastIndexByte(data, '\n') + 1
	lines := bytes.SplitAfter(data[:end], []byte("\n"))
	if end == 0 {
		return 0, nil
	}
	var h header
	if err := json.Unmarshal(lines[0], &h); err != nil || h.ID == "" {
		return 0, errors.New("the journal has no header")
	}
	if h.Format != format {
		return 0, fmt.Errorf("the journal has format %d, this version reads %d", h.Format, format)
	}
	known, base := map[string]file{}, map[string]file{}
	var records []Record
	newest, ready := h.Newest, false
	for i, line := range lines[1:] {
		if len(line) == 0 {
			continue
		}
		var e entry
		if err := json.Unmarshal(line, &e); err != nil {
			return 0, fmt.Errorf("line %d of the journal: %w", i+2, err)
		}
		f := file{exists: e.Kind != Deleted, size: e.Size, mod: e.Mod, perm: e.Perm, hash: e.Hash}
		if _, ok := s.objects[f.hash]; !ok {
			f.hash = "" // someone removed it
		}
		switch e.Kind {
		case kindReady:
			ready = true
			continue
		case kindBase:
			base[e.Path] = f
		case kindSame:
			s.same++
			restamp(records, base, e.Path, f)
		case Added, Edited, Deleted:
			if newest++; e.Seq != newest {
				return 0, fmt.Errorf("line %d of the journal: change %d out of order", i+2, e.Seq)
			}
			records = append(records, Record{Seq: e.Seq, Path: e.Path, Change: e.Kind, Time: e.Time, Size: e.Size, Kept: f.hash != "", file: f})
		default:
			return 0, fmt.Errorf("line %d of the journal: unknown kind %q", i+2, e.Kind)
		}
		if f.exists {
			known[e.Path] = f
		} else {
			delete(known, e.Path)
		}
	}
	if !ready {
		return 0, nil // the first scan did not finish
	}
	l.id, l.since, l.newest = h.ID, h.Since, newest
	l.known, l.base, l.records = known, base, records
	for _, f := range known {
		s.ref(f.hash, 1)
	}
	return end, nil
}

func (s *store) close() error {
	var err error
	if s.journal != nil {
		err = s.journal.Close()
		s.journal = nil
	}
	return errors.Join(err, s.lock.Unlock())
}

func (s *store) append(e entry, f file) error {
	e.Size, e.Mod, e.Perm, e.Hash = f.size, f.mod, f.perm, f.hash
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	_, err = s.journal.Write(append(b, '\n'))
	if err == nil && e.Kind == kindSame {
		s.same++
	}
	return err
}

// compact writes the journal anew from what l knows and removes contents no
// version needs.
func (l *Log) compact(s *store) error {
	tmp := filepath.Join(s.dir, journalName+".tmp")
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(f)
	enc := json.NewEncoder(w)
	needed := map[string]bool{}
	put := func(e entry, v file) error {
		needed[v.hash] = true
		e.Size, e.Mod, e.Perm, e.Hash = v.size, v.mod, v.perm, v.hash
		return enc.Encode(e)
	}
	err = enc.Encode(header{Format: format, ID: l.id, Since: l.since, Newest: l.oldest()})
	for p, v := range l.base {
		err = errors.Join(err, put(entry{Kind: kindBase, Path: p}, v))
	}
	for _, r := range l.records {
		err = errors.Join(err, put(entry{Kind: r.Change, Seq: r.Seq, Time: r.Time, Path: r.Path}, r.file))
	}
	if !s.fresh {
		err = errors.Join(err, enc.Encode(entry{Kind: kindReady}))
	}
	if err = errors.Join(err, w.Flush(), f.Sync(), f.Close()); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	// Windows renames over no open file.
	if s.journal != nil {
		if err := s.journal.Close(); err != nil {
			return err
		}
		s.journal = nil
	}
	name := filepath.Join(s.dir, journalName)
	if err := os.Rename(tmp, name); err != nil {
		return err
	}
	if s.journal, err = os.OpenFile(name, os.O_WRONLY|os.O_APPEND, 0o600); err != nil {
		return err
	}
	s.same = 0
	for hash, obj := range s.objects {
		if needed[hash] {
			continue
		}
		if err := os.Remove(s.object(hash)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		delete(s.objects, hash)
		s.bytes -= obj.size
	}
	return nil
}

func (s *store) object(hash string) string { return filepath.Join(s.dir, "objects", hash[:2], hash) }

// ref counts shared contents once against the byte limit.
func (s *store) ref(hash string, delta int) {
	if hash == "" {
		return
	}
	obj := s.objects[hash]
	if obj.refs == 0 {
		s.current += obj.size
		s.sizes[obj.size]++
	}
	obj.refs += delta
	if obj.refs == 0 {
		s.current -= obj.size
		s.sizes[obj.size]--
		if s.sizes[obj.size] == 0 {
			delete(s.sizes, obj.size)
		}
	}
	s.objects[hash] = obj
}

var errFileChanging = errors.New("file changed during capture")

// put keeps the contents of a file and returns their hash. With sync they
// survive a power failure.
func (l *Log) put(root *os.Root, p string, observed file, sync bool) (string, error) {
	size := observed.size
	if size > l.cfg.MaxFile {
		return "", fmt.Errorf("%d bytes, over the limit of %d for one file", size, l.cfg.MaxFile)
	}
	s := l.store
	room := l.cfg.MaxBytes - s.current
	if old := s.objects[l.known[p].hash]; old.refs == 1 {
		room += old.size
	}
	src, err := root.Open(p)
	if err != nil {
		return "", err
	}
	defer src.Close()
	// A stale watcher event can arrive between truncate and write. Check the
	// path again after the copy, including the case of a same-size replacement.
	stable := func(n int64) bool {
		if n != size {
			return false
		}
		info, err := root.Lstat(p)
		return err == nil && info.Mode().IsRegular() && info.Size() == size && info.ModTime().Equal(observed.mod) && info.Mode().Perm() == observed.perm
	}
	sum := sha256.New()
	if size > room {
		// No new object fits. Check for a duplicate without writing a copy.
		if size <= l.cfg.MaxBytes && s.sizes[size] > 0 {
			n, err := io.Copy(sum, io.LimitReader(src, size+1))
			if err != nil {
				return "", err
			}
			hash := hex.EncodeToString(sum.Sum(nil))
			if !stable(n) {
				return "", errFileChanging
			}
			if s.objects[hash].refs > 0 {
				return hash, nil
			}
		}
		return "", fmt.Errorf("the files need over %d bytes, the limit of the store", l.cfg.MaxBytes)
	}
	tmp, err := os.CreateTemp(filepath.Join(s.dir, "objects"), "tmp-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name()) // fails once it is renamed
	n, err := io.Copy(io.MultiWriter(tmp, sum), io.LimitReader(src, size+1))
	if sync {
		err = errors.Join(err, tmp.Sync())
	}
	if err = errors.Join(err, tmp.Close()); err != nil {
		return "", err
	}
	if !stable(n) {
		return "", errFileChanging
	}
	hash := hex.EncodeToString(sum.Sum(nil))
	if _, ok := s.objects[hash]; ok {
		return hash, nil
	}
	name := s.object(hash)
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		return "", err
	}
	if err := os.Rename(tmp.Name(), name); err != nil {
		return "", err
	}
	s.objects[hash] = object{size: n}
	s.bytes += n
	return hash, nil
}

func (s *store) read(hash string, limit int64) ([]byte, error) {
	f, err := os.Open(s.object(hash))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, limit))
}

// verify checks that the contents are still what was kept.
func (s *store) verify(hash string) error {
	f, err := os.Open(s.object(hash))
	if err != nil {
		return err
	}
	defer f.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, f); err != nil {
		return err
	}
	if hex.EncodeToString(sum.Sum(nil)) != hash {
		return errors.New("the checksum differs")
	}
	return nil
}

// copyTo writes old contents over the file at p in one step.
func (s *store) copyTo(root *os.Root, p string, v, now file) error {
	src, err := os.Open(s.object(v.hash))
	if err != nil {
		return err
	}
	defer src.Close()
	if err := root.MkdirAll(path.Dir(p), 0o755); err != nil {
		return err
	}
	perm := v.perm
	if now.exists {
		perm = now.perm // a restore is about contents
	}
	tmp := path.Join(path.Dir(p), "."+path.Base(p)+".trogon-restore")
	dst, err := root.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	err = errors.Join(err, dst.Sync(), dst.Close())
	if err == nil {
		err = root.Chmod(tmp, perm)
	}
	if err == nil {
		err = root.Rename(tmp, p)
	}
	if err != nil {
		_ = root.Remove(tmp)
	}
	return err
}
