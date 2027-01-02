package motion

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/foundation/core"
)

// Export creates a new directory. Failed exports leave no partial sequence.
// WebM retains alpha. MP4 composites onto black. Neither format adds audio.
func (c *Canvas) Export(ctx context.Context, dir, kind string, frame int, step func(int, int)) (err error) {
	if err = os.Mkdir(dir, 0755); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			os.RemoveAll(dir)
		}
	}()
	d := c.doc
	total := d.Frames
	var cmd *exec.Cmd
	var log bytes.Buffer
	var write func([]byte) (int, error)
	switch kind {
	case "still":
		if frame < 0 || frame >= d.Frames {
			return errors.New("frame out of range")
		}
		total = 1
	case "sequence":
	case "mp4", "webm":
		if d.Width%2 != 0 || d.Height%2 != 0 {
			return errors.New("video dimensions must be even")
		}
		args := []string{"-v", "error", "-f", "image2pipe", "-framerate", strconv.Itoa(d.FPS), "-c:v", "png", "-i", "pipe:0", "-an"}
		if kind == "webm" {
			args = append(args, "-c:v", "libvpx-vp9", "-auto-alt-ref", "0", "-pix_fmt", "yuva420p")
		} else {
			args = append(args, "-c:v", "libx264", "-pix_fmt", "yuv420p")
		}
		cmd = exec.CommandContext(ctx, "ffmpeg", append(args, filepath.Join(dir, "motion."+kind))...)
		cmd.Stderr = &log
		in, e := cmd.StdinPipe()
		if e != nil {
			return e
		}
		if e = cmd.Start(); e != nil {
			in.Close()
			return e
		}
		defer func() {
			in.Close()
			if e := cmd.Wait(); e != nil {
				if ctx.Err() != nil {
					err = ctx.Err()
				} else {
					err = fmt.Errorf("FFmpeg: %w %.300s", e, strings.TrimSpace(log.String()))
				}
			}
		}()
		write = in.Write
	default:
		return errors.New("choose still, sequence, webm or mp4")
	}
	var buf bytes.Buffer
	for i := range total {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		f := i
		if kind == "still" {
			f = frame
		}
		img := c.Frame(f)
		if kind == "mp4" {
			for j := 3; j < len(img.Pix); j += 4 {
				img.Pix[j] = 255
			}
		}
		buf.Reset()
		if err = png.Encode(&buf, img); err != nil {
			return err
		}
		if write != nil {
			_, err = write(buf.Bytes())
		} else {
			err = core.WriteFileAtomic(filepath.Join(dir, fmt.Sprintf("frame-%05d.png", f)), buf.Bytes())
		}
		if err != nil {
			return err
		}
		if step != nil {
			step(i+1, total)
		}
	}
	return nil
}
