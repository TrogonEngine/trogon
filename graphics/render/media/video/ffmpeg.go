//go:build !trogon_gstreamer

package video

import (
	"bufio"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

type compressedBackend struct {
	path, format, ffmpeg string
	cmd                  *exec.Cmd
	out                  io.ReadCloser
}

func openContainer(_ io.ReaderAt, _ int64, _ bool) (Decoder, error) {
	return nil, errors.New("video: use OpenCompressed for a local file or build with trogon_gstreamer and ship the helper for packaged video")
}

func (a *Compressed) openFile(path string, webm bool) error {
	a.path, a.format = path, "mov"
	if webm {
		a.format = "matroska"
	}
	var err error
	a.ffmpeg, err = exec.LookPath("ffmpeg")
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(a.ctx, "ffprobe", "-v", "error", "-protocol_whitelist", "file", "-f", a.format, "-select_streams", "v:0", "-show_entries", "frame=width,height,best_effort_timestamp_time,duration_time,pkt_duration_time", "-of", "compact=p=0", path)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	err = a.index(out)
	if err != nil {
		_ = cmd.Process.Kill()
	}
	wait := cmd.Wait()
	if a.ctx.Err() != nil {
		return a.ctx.Err()
	}
	if err != nil || wait != nil {
		return fmt.Errorf("video: indexing %s: %w", path, errors.Join(err, wait))
	}
	return nil
}

func (a *Compressed) index(r io.Reader) error {
	scan := bufio.NewScanner(r)
	var last time.Duration
	for scan.Scan() {
		var stamp, span string
		var w, h int
		for item := range strings.SplitSeq(scan.Text(), "|") {
			k, v, _ := strings.Cut(item, "=")
			switch k {
			case "best_effort_timestamp_time":
				stamp = v
			case "duration_time", "pkt_duration_time":
				span = v
			case "width":
				w, _ = strconv.Atoi(v)
			case "height":
				h, _ = strconv.Atoi(v)
			}
		}
		if w == 0 && h == 0 {
			continue
		}
		timecode, err := strconv.ParseFloat(stamp, 64)
		if err != nil || !(math.Abs(timecode) < 1e9) {
			return errors.New("invalid frame timeline")
		}
		pts := time.Duration(math.Round(timecode * 1e9))
		if err := a.addFrame(w, h, pts); err != nil {
			return err
		}
		seconds, _ := strconv.ParseFloat(span, 64)
		last = time.Duration(math.Round(seconds * 1e9))
	}
	if err := scan.Err(); err != nil {
		return err
	}
	return a.finishIndex(last)
}

func (a *Compressed) stop() {
	if a.cmd != nil {
		_ = a.out.Close()
		_ = a.cmd.Process.Kill()
		_ = a.cmd.Wait()
		a.cmd = nil
	}
}

func (a *Compressed) decode(i int, dst *image.NRGBA) error {
	if a.cmd == nil {
		cmd := exec.CommandContext(a.ctx, a.ffmpeg, "-nostdin", "-v", "error", "-protocol_whitelist", "file", "-f", a.format, "-noautorotate", "-i", a.path, "-map", "0:v:0", "-fps_mode", "passthrough", "-pix_fmt", "rgba", "-f", "rawvideo", "pipe:1")
		out, err := cmd.StdoutPipe()
		if err != nil {
			return err
		}
		if err = cmd.Start(); err != nil {
			return err
		}
		a.cmd, a.out, a.next = cmd, out, 0
	}
	if skip := i - a.next; skip > 0 {
		if _, err := io.CopyN(io.Discard, a.out, int64(skip)*int64(a.w*a.h*4)); err != nil {
			return err
		}
	}
	for y := range a.h {
		row := dst.Pix[y*dst.Stride:][:a.w*4]
		if _, err := io.ReadFull(a.out, row); err != nil {
			return fmt.Errorf("video: frame %d: %w", i, err)
		}
	}
	return nil
}
