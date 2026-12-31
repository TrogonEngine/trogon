package video

import (
	"context"
	"errors"
	"image"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Compressed streams video in presentation order. Only timestamps are
// indexed. A Player takes ownership of the decoder and closes it.
type Compressed struct {
	compressedBackend
	ctx        context.Context
	file       io.Closer
	w, h, next int
	first      time.Duration
	at         []time.Duration
	closed     bool
}

// OpenCompressed plays local MP4 and WebM video. The default build uses
// ffprobe and ffmpeg on PATH. The trogon_gstreamer build uses the
// trogon-gstreamer helper. Keep the file in place until Close.
func OpenCompressed(ctx context.Context, path string) (*Compressed, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("video: expected a local file")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ext := strings.ToLower(filepath.Ext(path))
	if ext != ".mp4" && ext != ".m4v" && ext != ".webm" {
		return nil, errors.New("video: expected MP4 or WebM")
	}
	a := &Compressed{ctx: ctx}
	if err := a.openFile(path, ext == ".webm"); err != nil {
		_ = a.Close()
		return nil, err
	}
	return a, nil
}

func (a *Compressed) addFrame(w, h int, pts time.Duration) error {
	if err := checkSize(w, h); err != nil {
		return err
	}
	if pts < -1e18 || pts > 1e18 || len(a.at) >= 10000000 {
		return errors.New("video: invalid frame timeline")
	}
	if len(a.at) == 0 {
		a.w, a.h, a.first = w, h, pts
	} else if w != a.w || h != a.h || pts-a.first <= a.at[len(a.at)-1] {
		return errors.New("video: changing dimensions or non-increasing timestamps")
	}
	a.at = append(a.at, pts-a.first)
	return nil
}

func (a *Compressed) finishIndex(last time.Duration) error {
	n := len(a.at)
	if n == 0 {
		return errors.New("no video frames")
	}
	if last <= 0 && n > 1 {
		last = a.at[n-1] - a.at[n-2]
	}
	if last <= 0 || last > 24*time.Hour {
		return errors.New("invalid final frame duration")
	}
	a.at = append(a.at, a.at[n-1]+last)
	return nil
}

func (a *Compressed) Size() (int, int)          { return a.w, a.h }
func (a *Compressed) Frames() int               { return len(a.at) - 1 }
func (a *Compressed) Start(i int) time.Duration { return a.at[i] }

func (a *Compressed) Close() error {
	if a.closed {
		return nil
	}
	a.closed = true
	a.stop()
	a.compressedBackend = compressedBackend{}
	if a.file != nil {
		return a.file.Close()
	}
	return nil
}

func (a *Compressed) Decode(i int, dst *image.NRGBA) error {
	if err := a.ctx.Err(); err != nil {
		a.stop()
		return err
	}
	if a.closed {
		return os.ErrClosed
	}
	if i < 0 || i >= a.Frames() || dst == nil || dst.Rect.Dx() != a.w || dst.Rect.Dy() != a.h ||
		dst.Stride < a.w*4 || len(dst.Pix) < a.w*4 || (len(dst.Pix)-a.w*4)/dst.Stride < a.h-1 {
		return errors.New("video: bad frame or destination")
	}
	if i < a.next {
		a.stop()
	}
	if err := a.decode(i, dst); err != nil {
		a.stop()
		if a.ctx.Err() != nil {
			return a.ctx.Err()
		}
		return err
	}
	a.next = i + 1
	if a.next == a.Frames() {
		a.stop()
	}
	return nil
}
