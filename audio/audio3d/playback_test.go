package audio3d_test

import (
	"io"
	"math"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/audio/audio3d"
	"github.com/trogonengine/trogon/audio/audio3d/binaural"
	"github.com/trogonengine/trogon/audio/audio3d/surround"
)

type monoPCM []float32

func (m *monoPCM) ReadFloat32s(dst []float32) (int, error) {
	n := copy(dst, *m)
	*m = (*m)[n:]
	if len(*m) == 0 {
		return n, io.EOF
	}
	return n, nil
}

// Exercise the complete pull path, including a partial last read and the
// filter tail. A host is free to change its device callback block size.
func TestSpatialPlayback(t *testing.T) {
	listener := audio3d.Listener{}
	src := audio3d.Point{Position: audio3d.Vec3{X: 3, Y: 1, Z: -4}, Gain: .8}
	cue, err := listener.Locate(src)
	if err != nil {
		t.Fatal(err)
	}
	ratio, err := listener.Doppler(src, audio3d.Vec3{}, audio3d.Vec3{Z: 60}, 0)
	if err != nil || ratio <= 1 {
		t.Fatal(ratio, err)
	}
	input := make([]float32, 4801)
	for i := range input {
		input[i] = float32(.6 * math.Sin(2*math.Pi*440*float64(i)/48000))
	}
	hp, err := binaural.New(48000)
	if err != nil {
		t.Fatal(err)
	}
	measured, err := binaural.NewMeasured([]binaural.Response{{Left: []float32{0, .75}, Right: []float32{1, 0}}})
	if err != nil {
		t.Fatal(err)
	}
	renderers := []audio3d.Renderer{&audio3d.Stereo{}, hp, measured}
	for _, layout := range []surround.Layout{surround.Quad, surround.Surround51, surround.Surround71, surround.Surround714} {
		r, e := surround.New(layout)
		if e != nil {
			t.Fatal(e)
		}
		renderers = append(renderers, r)
	}
	for _, r := range renderers {
		read := func(frames int) []float32 {
			r.Reset()
			source := monoPCM(input)
			pitched, e := audio3d.NewDopplerReader(&source, ratio)
			if e != nil {
				t.Fatal(e)
			}
			voice, e := audio3d.NewVoice(pitched, r, cue)
			if e != nil {
				t.Fatal(e)
			}
			buf := make([]float32, frames*r.Channels())
			var out []float32
			for {
				n, e := voice.ReadFloat32s(buf)
				if n%r.Channels() != 0 || n < 0 || n > len(buf) || len(out) > len(input)*r.Channels()*2 {
					t.Fatal(n, e)
				}
				out = append(out, buf[:n]...)
				if e == io.EOF {
					break
				}
				if n == 0 || e != nil {
					t.Fatal(n, e)
				}
			}
			return out
		}
		a, b := read(17), read(1024)
		tail := 0
		if x, ok := r.(interface{ TailFrames() int }); ok {
			tail = x.TailFrames()
		}
		want := int(math.Ceil(float64(len(input))/ratio)) + tail
		if len(a) != want*r.Channels() || !slices.Equal(a, b) || slices.Max(a) <= 0 || slices.Min(a) >= 0 {
			t.Fatalf("%T: expected %d frames, got %d/%d samples", r, want, len(a), len(b))
		}
	}
}
