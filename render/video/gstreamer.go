//go:build trogon_gstreamer

package video

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

type compressedBackend struct {
	reader io.ReaderAt
	size   int64
	format string
	helper string

	movie    *exec.Cmd
	in       io.WriteCloser
	out      io.ReadCloser
	deadline *time.Timer
	header   [25]byte
	scratch  []byte
}

func gstreamerHelper() (string, error) {
	if path := os.Getenv("TROGON_GSTREAMER_HELPER"); path != "" {
		if !filepath.IsAbs(path) {
			return "", errors.New("video: TROGON_GSTREAMER_HELPER must be an absolute path")
		}
		return exec.LookPath(path)
	}
	const name = "trogon-gstreamer"
	if exe, err := os.Executable(); err == nil {
		if sibling, err := exec.LookPath(filepath.Join(filepath.Dir(exe), name)); err == nil {
			return sibling, nil
		}
	}
	return exec.LookPath(name)
}

func (a *Compressed) openFile(path string, webm bool) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	a.file = f
	info, err := f.Stat()
	if err != nil {
		return err
	}
	return a.index(f, info.Size(), webm)
}

func openContainer(r io.ReaderAt, size int64, webm bool) (Decoder, error) {
	a := &Compressed{ctx: context.Background()}
	if err := a.index(r, size, webm); err != nil {
		return nil, err
	}
	return a, nil
}

const pullTimeout = 30 * time.Second

func (a *Compressed) start() error {
	cmd := exec.CommandContext(a.ctx, a.helper, a.format, strconv.FormatInt(a.size, 10))
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		_ = in.Close()
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("video: starting GStreamer helper: %w", err)
	}
	a.movie, a.in, a.out, a.next = cmd, in, out, 0
	a.deadline = time.AfterFunc(pullTimeout, func() { _ = cmd.Process.Kill() })
	return nil
}

func (a *Compressed) stop() {
	if a.movie == nil {
		return
	}
	a.deadline.Stop()
	_ = a.in.Close()
	_ = a.out.Close()
	_ = a.movie.Process.Kill()
	_ = a.movie.Wait()
	a.movie, a.in, a.out, a.deadline = nil, nil, nil, nil
}

// readRange handles a demuxer seek against just the caller's asset. Never
// pass a bundle path to the child or copy the entire movie to a temp file.
func (a *Compressed) readRange(offset, count int64) error {
	if count <= 0 || count > 64<<20 || offset < 0 || offset > a.size-count {
		return errors.New("video: invalid GStreamer read range")
	}
	for count > 0 {
		buf := a.scratch[:min(count, int64(len(a.scratch)))]
		n, err := a.reader.ReadAt(buf, offset)
		if n != len(buf) {
			if err == nil || err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			return fmt.Errorf("video: reading asset at byte %d: %w", offset, err)
		}
		if _, err := a.in.Write(buf); err != nil {
			return err
		}
		offset += int64(n)
		count -= int64(n)
	}
	return nil
}

type frameInfo struct {
	width, height       int
	timestamp, duration time.Duration
}

// tools/gstreamer.c sends a kind and four little-endian fields (u32,
// u32, u64, u64). Only explicit E ends the stream. An interrupted child
// must never turn a partial frame index into a successful open.
func (a *Compressed) pull(dst *image.NRGBA) (info frameInfo, err error) {
	a.deadline.Reset(pullTimeout)
	defer func() {
		if !a.deadline.Stop() {
			err = errors.New("video: stalled while decoding a frame")
		}
		if a.ctx.Err() != nil {
			err = a.ctx.Err()
		}
	}()
	h := a.header[:]
	for {
		if _, err := io.ReadFull(a.out, h); err != nil {
			return info, fmt.Errorf("video: GStreamer helper interrupted: %w", err)
		}
		w := binary.LittleEndian.Uint32(h[1:])
		pts := int64(binary.LittleEndian.Uint64(h[9:]))
		switch h[0] {
		case 'R':
			if err := a.readRange(pts, int64(w)); err != nil {
				return info, err
			}
		case 'X':
			if w == 0 || w > 384 {
				return info, errors.New("video: invalid GStreamer error packet")
			}
			if _, err := io.ReadFull(a.out, a.scratch[:w]); err != nil {
				return info, fmt.Errorf("video: truncated GStreamer error packet: %w", err)
			}
			return info, fmt.Errorf("video: GStreamer: %s", a.scratch[:w])
		case 'E':
			return info, io.EOF
		case 'F':
			info.width, info.height = int(w), int(binary.LittleEndian.Uint32(h[5:]))
			info.timestamp = time.Duration(pts)
			info.duration = time.Duration(binary.LittleEndian.Uint64(h[17:]))
			if dst == nil {
				h[0] = 'M' // Only metadata is needed for indexing or skipped frames.
				_, err := a.in.Write(h[:1])
				return info, err
			}
			if info.width != a.w || info.height != a.h {
				return info, errors.New("video: stream dimensions changed after indexing")
			}
			h[0] = 'P'
			if _, err := a.in.Write(h[:1]); err != nil {
				return info, err
			}
			if dst.Stride == a.w*4 {
				_, err := io.ReadFull(a.out, dst.Pix[:dst.Stride*a.h])
				return info, err
			}
			for y := range a.h {
				if _, err := io.ReadFull(a.out, dst.Pix[y*dst.Stride:][:a.w*4]); err != nil {
					return info, err
				}
			}
			return info, nil
		default:
			return info, errors.New("video: invalid GStreamer helper response")
		}
	}
}

func (a *Compressed) index(r io.ReaderAt, size int64, webm bool) error {
	if size < 12 {
		return io.ErrUnexpectedEOF
	}
	helper, err := gstreamerHelper()
	if err != nil {
		return fmt.Errorf("video: locating GStreamer helper: %w", err)
	}
	a.reader, a.size, a.helper, a.format = r, size, helper, "mp4"
	if webm {
		a.format = "webm"
	}
	a.scratch = make([]byte, 64<<10)
	if err := a.start(); err != nil {
		return err
	}
	defer a.stop()
	var last time.Duration
	for {
		info, err := a.pull(nil)
		if err == io.EOF {
			return a.finishIndex(last)
		}
		if err != nil {
			return err
		}
		if err := a.addFrame(info.width, info.height, info.timestamp); err != nil {
			return err
		}
		last = info.duration
	}
}

func (a *Compressed) decode(i int, dst *image.NRGBA) error {
	if a.movie == nil {
		if err := a.start(); err != nil {
			return err
		}
	}
	for j := a.next; j <= i; j++ {
		var output *image.NRGBA
		if j == i {
			output = dst
		}
		info, err := a.pull(output)
		if err != nil {
			return fmt.Errorf("video: frame %d: %w", j, err)
		}
		if info.timestamp-a.first != a.at[j] || info.width != a.w || info.height != a.h {
			return errors.New("video: stream changed after indexing")
		}
	}
	return nil
}
