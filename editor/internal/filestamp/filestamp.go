// Package filestamp tells whether a file on disk is still the one that was
// read, without reading it again.
package filestamp

import (
	"io/fs"
	"os"
	"time"
)

// Stamp is a file at the moment it was read. The zero Stamp holds for no file.
type Stamp struct {
	info fs.FileInfo
	at   time.Time
}

// New makes the stamp of a file. Take info and call New before reading it.
func New(info fs.FileInfo) Stamp { return Stamp{info, time.Now()} }

// Holds reports whether now is the same file with the same content. It says no
// when the file was written shortly before it was read: the clock of a disk is
// coarse, and two writes in quick succession can get the same time.
func (s Stamp) Holds(now fs.FileInfo) bool {
	return s.info != nil && os.SameFile(s.info, now) && s.info.Size() == now.Size() &&
		s.info.ModTime().Equal(now.ModTime()) && s.at.Sub(now.ModTime()) > 2*time.Second
}
