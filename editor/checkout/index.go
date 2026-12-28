package checkout

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
)

// Settled reports whether Git holds file as one agreed version while no
// merge, rebase or the like is under way: a conflict of it was resolved,
// committed or abandoned. It is false wherever that is not certain, such as
// outside a repository, for an untracked file and for an index it cannot
// read. While Git owns the index the error is ErrBusy.
func Settled(file string) (bool, error) {
	file, err := filepath.Abs(file)
	if err != nil {
		return false, err
	}
	work, control, err := find(filepath.Dir(file))
	if err != nil || control == "" {
		return false, err
	}
	if err := Check(filepath.Dir(file), false); err != nil {
		return false, err
	}
	if Check(filepath.Dir(file), true) != nil {
		return false, nil
	}
	name, err := filepath.Rel(work, file)
	if err != nil {
		return false, err
	}
	data, err := os.ReadFile(filepath.Join(control, "index"))
	if err != nil {
		return false, nil
	}
	// The index does not say which hash its repository uses.
	for _, hash := range []int{20, 32} {
		if merged, ok := mergedEntry(data, filepath.ToSlash(name), hash); ok {
			return merged, nil
		}
	}
	return false, nil
}

// mergedEntry looks name up in a Git index, versions 2 to 4, with object
// names of hash bytes. merged is true for an entry at stage 0; the versions
// of an unmerged path are at stages 1 to 3. ok is false for bytes that are
// no such index.
func mergedEntry(data []byte, name string, hash int) (merged, ok bool) {
	if len(data) < 12 || string(data[:4]) != "DIRC" {
		return false, false
	}
	version, count := binary.BigEndian.Uint32(data[4:]), binary.BigEndian.Uint32(data[8:])
	if version < 2 || version > 4 {
		return false, false
	}
	rest := data[12:]
	var path []byte
	for range count {
		size := 40 + hash + 2 // stat data, object name, flags
		if len(rest) < size {
			return false, false
		}
		flags := binary.BigEndian.Uint16(rest[size-2:])
		if flags&0x4000 != 0 { // extended
			size += 2
		}
		if len(rest) < size {
			return false, false
		}
		tail := rest[size:]
		if version == 4 { // the path continues the one before it
			drop, n := pathVarint(tail)
			if n == 0 || drop > uint64(len(path)) {
				return false, false
			}
			tail, path = tail[n:], path[:len(path)-int(drop)]
			size += n
		} else {
			path = path[:0]
		}
		end := bytes.IndexByte(tail, 0)
		if end < 0 {
			return false, false
		}
		path = append(path, tail[:end]...)
		if n := int(flags & 0xfff); n != min(len(path), 0xfff) {
			return false, false
		}
		if size += end + 1; version != 4 {
			size = (size-1)/8*8 + 8 // entries are padded with 1 to 8 NULs
		}
		if len(rest) < size {
			return false, false
		}
		rest = rest[size:]
		if string(path) == name {
			return flags&0x3000 == 0, true
		}
	}
	return false, true
}

// pathVarint reads the number of bytes that a version 4 path drops from
// the one before it, and its length, 0 if it does not end.
func pathVarint(data []byte) (value uint64, n int) {
	for i, b := range data[:min(len(data), 9)] {
		if i > 0 {
			value++
		}
		value = value<<7 | uint64(b&0x7f)
		if b&0x80 == 0 {
			return value, i + 1
		}
	}
	return 0, 0
}
