package video

import (
	"image"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestCompressed(t *testing.T) {
	for _, exe := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(exe); err != nil {
			t.Skip(err)
		}
	}
	for _, format := range []struct{ ext, codec string }{{"mp4", "mpeg4"}, {"webm", "libvpx-vp9"}} {
		t.Run(format.ext, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "frame test."+format.ext)
			cmd := exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "color=red:s=16x16:r=4:d=1", "-c:v", format.codec, path)
			if log, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%s %s", err, log)
			}
			a, err := OpenCompressed(t.Context(), path)
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			if a.Frames() != 4 || a.Start(4) != time.Second {
				t.Fatal(a.at)
			}
			dst := image.NewNRGBA(image.Rect(0, 0, 16, 16))
			for _, i := range []int{0, 2, 3, 1} {
				if err := a.Decode(i, dst); err != nil {
					t.Fatal(err)
				}
				if c := dst.NRGBAAt(8, 8); c.R < 240 || c.A != 255 || c.G > 10 {
					t.Fatal(c)
				}
			}
		})
	}
}
