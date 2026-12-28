package film

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Keep independent strips until both the EXR and its receipt are durable.
// Restoring the readbacks avoids serialising private denoiser state and
// preserves exact floating-point accumulation order on restart.
type frameStrips struct {
	dir  string
	used []string
}

type stripSample struct {
	*frameStrips
	band   scanBand
	sample int
}

func stripDir(frame string, signature [32]byte) string {
	return fmt.Sprintf("%s.%x.parts", frame, signature)
}

func newFrameStrips(frame string, signature [32]byte) (*frameStrips, error) {
	dir := stripDir(frame, signature)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	return &frameStrips{dir: dir}, nil
}

func (s stripSample) path(pass, first, rows int, seed uint32, size int) string {
	// Overlapping rolling bands may have identical padded bounds but
	// different exposure times. Include their unpadded bounds as well.
	b := s.band
	key := fmt.Sprintf("%d-%d-%d-%d-%d-%d-%d-%d-%08x-%d.strip", b.first, b.rows, b.top, b.bottom, s.sample, pass, first, rows, seed, size)
	return filepath.Join(s.dir, key)
}

func stripDigest(path string, data []byte) [32]byte {
	h := sha256.New()
	io.WriteString(h, filepath.Base(filepath.Dir(path))+"/"+filepath.Base(path))
	h.Write(data)
	return [32]byte(h.Sum(nil))
}

func (s stripSample) RestoreStrip(pass, first, rows int, seed uint32, dst []byte) (bool, error) {
	path := s.path(pass, first, rows, seed, len(dst))
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return false, err
	}
	var digest [32]byte
	if info.Size() != int64(len(dst)+len(digest)) {
		return false, nil
	}
	if _, err := io.ReadFull(file, digest[:]); err != nil {
		return false, err
	}
	if _, err := io.ReadFull(file, dst); err != nil {
		return false, err
	}
	if digest != stripDigest(path, dst) {
		return false, nil
	}
	s.used = append(s.used, path)
	return true, nil
}

func (s stripSample) SaveStrip(pass, first, rows int, seed uint32, data []byte) error {
	path := s.path(pass, first, rows, seed, len(data))
	digest := stripDigest(path, data)
	file, err := os.CreateTemp(s.dir, ".saving-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err = file.Write(digest[:]); err == nil {
		_, err = file.Write(data)
	}
	if err = errors.Join(err, file.Sync(), file.Close()); err != nil {
		return err
	}
	if err = os.Rename(file.Name(), path); err != nil {
		return err
	}
	s.used = append(s.used, path)
	return nil
}

func (s *frameStrips) cleanup() error {
	for _, name := range s.used {
		if err := os.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return err
	}
	// A worker with different device limits may have left other strip
	// sizes. Remove only files actually consumed by this invocation, and
	// what a program that was killed while it saved a strip left of it.
	left := 0
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), ".saving-") {
			left++
		} else if err := os.Remove(filepath.Join(s.dir, e.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if left > 0 {
		return nil
	}
	return os.Remove(s.dir)
}
