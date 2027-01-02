//go:build trogon_gstreamer

package video

import (
	"bytes"
	"context"
	"errors"
	"image"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Generate an uneven timeline with three distinct frames. The decoder must
// work from a slice of an asset bundle without a file path or FFmpeg.
func TestNativeVideoReader(t *testing.T) {
	helper, err := gstreamerHelper()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TROGON_GSTREAMER_HELPER", helper)
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg required to create fixtures")
	}
	var frames []byte
	for _, c := range [][]byte{{255, 0, 0}, {0, 255, 0}, {0, 0, 255}} {
		frames = append(frames, bytes.Repeat(c, 16*16)...)
	}
	for _, tc := range []struct{ ext, codec string }{{"mp4", "mpeg4"}, {"webm", "libvpx-vp9"}} {
		t.Run(tc.ext, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "clip."+tc.ext)
			cmd := exec.Command(ffmpeg, "-loglevel", "error", "-f", "rawvideo", "-pix_fmt", "rgb24", "-s", "16x16", "-r", "4", "-i", "pipe:0", "-vf", "setpts=N+gte(N\\,1)", "-fps_mode", "vfr", "-pix_fmt", "yuv420p", "-c:v", tc.codec, path)
			cmd.Stdin = bytes.NewReader(frames)
			if msg, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, msg)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", t.TempDir())
			bundle := bytes.NewReader(append([]byte("assets"), data...))
			n := int64(len(data))
			d, err := Open(io.NewSectionReader(bundle, 6, n), n)
			if err != nil {
				t.Fatal(err)
			}
			defer d.(io.Closer).Close()
			decoder := d.(*Compressed)
			if decoder.movie != nil {
				t.Fatal("indexing left a helper running")
			}
			if d.Frames() != 3 || d.Start(0) != 0 || d.Start(1) != 500*time.Millisecond || d.Start(2) != 750*time.Millisecond || d.Start(3) != time.Second {
				t.Fatalf("wrong timestamps: %v", decoder.at)
			}
			canvas := image.NewNRGBA(image.Rect(0, 0, 22, 21))
			dst := canvas.SubImage(image.Rect(2, 3, 18, 19)).(*image.NRGBA)
			for _, i := range []int{2, 0, 1, 1, 2} {
				previous := decoder.movie
				if err := d.Decode(i, dst); err != nil {
					t.Fatal(err)
				}
				if previous != nil && previous != decoder.movie && previous.ProcessState == nil {
					t.Fatalf("frame %d left the previous helper running", i)
				}
				c := dst.NRGBAAt(10, 10)
				if ([3]byte{c.R, c.G, c.B})[i] < 230 || c.A != 255 || canvas.NRGBAAt(18, 4).A != 0 {
					t.Fatalf("frame %d: %v", i, c)
				}
			}
			if decoder.movie != nil {
				t.Fatal("final frame left a helper running")
			}
			if err := decoder.Decode(0, dst); err != nil {
				t.Fatal(err)
			}
			playing := decoder.movie
			if err := decoder.Close(); err != nil || playing == nil || playing.ProcessState == nil {
				t.Fatalf("Close did not reap the playing helper: %v", err)
			}
			if decoder.Close() != nil || !errors.Is(decoder.Decode(1, dst), os.ErrClosed) {
				t.Fatal("decoder did not stay closed")
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			stream, err := OpenCompressed(ctx, path)
			if err != nil {
				t.Fatal(err)
			}
			defer stream.Close()
			if err := stream.Decode(0, dst); err != nil {
				t.Fatal(err)
			}
			playing = stream.movie
			cancel()
			if err := stream.Decode(1, dst); !errors.Is(err, context.Canceled) || stream.movie != nil || playing == nil || playing.ProcessState == nil {
				t.Fatalf("cancellation: %v", err)
			}
			if _, err := Open(bytes.NewReader(data[:12]), n); err == nil {
				t.Fatal("accepted truncated asset")
			}
		})
	}
}

func TestGStreamerHelperOverride(t *testing.T) {
	t.Setenv("TROGON_GSTREAMER_HELPER", "./local-helper")
	if _, err := gstreamerHelper(); err == nil || !strings.Contains(err.Error(), "absolute") {
		t.Fatalf("relative helper override: %v", err)
	}
	t.Setenv("TROGON_GSTREAMER_HELPER", filepath.Join(t.TempDir(), "missing"))
	if _, err := gstreamerHelper(); err == nil {
		t.Fatal("missing explicit helper fell back to another program")
	}
}

func TestGStreamerRejectsInvalidPacket(t *testing.T) {
	a := &Compressed{ctx: t.Context()}
	a.size = 1024
	a.scratch = make([]byte, 384)
	a.deadline = time.AfterFunc(time.Hour, func() {})
	defer a.deadline.Stop()
	for _, packet := range [][]byte{
		nil,                                      // Interrupted before a status packet.
		{'E', 0},                                 // Truncated end.
		append([]byte{'?'}, make([]byte, 24)...), // Unknown command.
		append([]byte{'X', 3}, make([]byte, 23)...),    // Truncated error.
		append([]byte{'R', 1, 4}, make([]byte, 22)...), // Read past end.
	} {
		a.out = io.NopCloser(bytes.NewReader(packet))
		if _, err := a.pull(nil); err == nil || err == io.EOF {
			t.Fatalf("invalid response %x accepted as frame or end of stream", packet)
		}
	}
}
