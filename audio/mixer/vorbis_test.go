package mixer

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"slices"
	"testing"

	"github.com/jfreymuth/oggvorbis"
	a "github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

// Original synthetic tones. The mono fixture deliberately uses short pages:
// ffmpeg -f lavfi -i 'sine=f=337:r=16000:d=0.42' -c:a libvorbis -q:a 2 -fflags +bitexact -flags:a +bitexact -page_duration 36000 testdata/mono.ogg
const (
	monoOgg   = "testdata/mono.ogg"
	stereoOgg = "testdata/tone.ogg"
)

func oggFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestVorbisLoopPoints(t *testing.T) {
	for _, tc := range []struct {
		file                         string
		channels, frames, start, end int
	}{
		{monoOgg, 1, 6720, 1147, 5419},
		{monoOgg, 1, 6720, 1408, 6720},
		{stereoOgg, 2, 12000, 0, 12000},
		{stereoOgg, 2, 12000, 1451, 3198},
		{stereoOgg, 2, 12000, 500, 501},
	} {
		data := oggFixture(t, tc.file)
		// Compare against linear decoding from frame zero, not decoder seeks.
		linear, _, err := oggvorbis.ReadAll(bytes.NewReader(data))
		if err != nil || len(linear) != tc.frames*tc.channels {
			t.Fatal(err, len(linear))
		}
		blob, err := a.EncodeVorbis(data, tc.start, tc.end)
		if err != nil {
			t.Fatal(err)
		}
		asset, err := a.DecodeVorbis(blob)
		if err != nil {
			t.Fatal(err)
		}
		f, decode, err := NewVorbisDecoder(t.Context(), bytes.NewReader(asset.Data), asset.LoopStart, asset.LoopEnd)
		if err != nil || f != asset.Format {
			t.Fatal(err, f)
		}
		buf := make([]float32, 127*tc.channels)
		for at := 0; at < tc.end+3*(tc.end-tc.start); at += 127 {
			n, err := decode(t.Context(), buf)
			if err != nil || n != len(buf) {
				t.Fatal(tc, at, n, err)
			}
			for j, x := range buf {
				i := at + j/tc.channels
				if i >= tc.end {
					i = tc.start + (i-tc.start)%(tc.end-tc.start)
				}
				if want := linear[i*tc.channels+j%tc.channels]; x != want {
					t.Fatalf("%+v frame %d expected %d: %g vs %g", tc, at+j/tc.channels, i, x, want)
				}
			}
		}
	}
}

func TestVorbisForwardStream(t *testing.T) {
	for _, name := range []string{monoOgg, stereoOgg} {
		data := oggFixture(t, name)
		pcm, _, err := oggvorbis.ReadAll(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		src := bytes.NewBuffer(data)
		f, decode, err := NewVorbisDecoder(t.Context(), src, 0, 0)
		if err != nil || src.Len() == 0 {
			t.Fatal("headers must not consume audio pages", err)
		}
		s, err := NewStream(f)
		if err != nil {
			t.Fatal(err)
		}
		if err = s.Run(t.Context(), decode); err != nil {
			t.Fatal(err)
		}
		<-s.Ready()
		if s.write.Load() != uint64(len(pcm)/f.Channels) || !slices.Equal(s.data[:len(pcm)], pcm) {
			t.Fatal("linear decode mismatch")
		}
		var peak float64
		for i := range len(pcm) / f.Channels {
			l, r, end := s.Next(f.Rate)
			if end || f.Channels == 1 && l != r {
				t.Fatal("premature EOF or mono skew", i)
			}
			peak = max(peak, math.Abs(float64(l)))
			if i == 0 || i >= f.Rate/200 && i < len(pcm)/f.Channels-f.Rate/200 {
				gain := float32(1)
				if i == 0 {
					gain = 200 / float32(f.Rate)
				}
				if l != pcm[i*f.Channels]*gain {
					t.Fatal("unexpected attack or content", i, l)
				}
			}
		}
		l, r, end := s.Next(f.Rate)
		if !end || l != 0 || r != 0 || s.Starvations() != 0 || peak < .01 {
			t.Fatal("bad drain", end, l, r, peak)
		}
	}
}

// shift moves the position of every audio page of a file.
func shift(t *testing.T, data []byte, by func(page int, granule int64) int64) []byte {
	t.Helper()
	out := bytes.Clone(data)
	r := bytes.NewReader(data)
	buf := make([]byte, a.OggPageSize)
	for page, at := 0, 0; r.Len() > 0; page++ {
		p, err := a.ReadOggPage(r, buf)
		if err != nil {
			t.Fatal(err)
		}
		end := len(data) - r.Len()
		if p.Granule > 0 {
			b := out[at:end]
			binary.LittleEndian.PutUint64(b[6:], uint64(by(page, p.Granule)))
			clear(b[22:26])
			var crc uint32
			for _, c := range b {
				crc ^= uint32(c) << 24
				for range 8 {
					crc = crc<<1 ^ crc>>31*0x04c11db7
				}
			}
			binary.LittleEndian.PutUint32(b[22:], crc)
		}
		at = end
	}
	return out
}

// A song cut at its start without encoding it again begins inside its first
// page. It plays from there to its end, and loops at the right frames.
func TestVorbisTrimmedStart(t *testing.T) {
	data := oggFixture(t, monoOgg)
	whole, _, err := oggvorbis.ReadAll(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	for _, cut := range []int64{1, 60, 300} {
		blob, err := a.EncodeVorbis(shift(t, data, func(_ int, g int64) int64 { return g - cut }), 0, 0)
		if err != nil {
			t.Fatal(cut, err)
		}
		want := whole[cut:]
		v, err := a.DecodeVorbis(blob)
		if err != nil || v.Frames != len(want) {
			t.Fatal(cut, err, v)
		}
		_, decode, err := NewVorbisDecoder(t.Context(), bytes.NewReader(v.Data), 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		got := make([]float32, len(want)+100)
		if n, err := decode(t.Context(), got); err != io.EOF || !slices.Equal(got[:n], want) {
			t.Fatal("cut", cut, "frames", n, "of", len(want), err)
		}
		for _, start := range []int{0, 2000} {
			_, decode, err := NewVorbisDecoder(t.Context(), bytes.NewReader(v.Data), start, 5000)
			if err != nil {
				t.Fatal(err)
			}
			got := make([]float32, 9000)
			if _, err := decode(t.Context(), got); err != nil {
				t.Fatal(err)
			}
			for i, x := range got {
				at := i
				if at >= 5000 {
					at = start + (i-start)%(5000-start)
				}
				if x != want[at] {
					t.Fatal("cut", cut, "loop from", start, "frame", i)
				}
			}
		}
	}
}

// The import refuses every file that the game could not play to its end.
func TestVorbisImportMatchesPlayback(t *testing.T) {
	data := oggFixture(t, monoOgg)
	refused := 0
	for page := 2; page < 9; page++ {
		for _, by := range []int64{-2000, -200, -1, 0, 1, 200, 2000} {
			file := shift(t, data, func(p int, g int64) int64 {
				if p == page {
					g = max(1, g+by)
				}
				return g
			})
			_, bake := a.EncodeVorbis(file, 0, 0)
			_, decode, err := NewVorbisDecoder(t.Context(), bytes.NewReader(file), 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			_, play := decode(t.Context(), make([]float32, 9000))
			if (bake == nil) != (play == io.EOF) {
				t.Errorf("page %d by %d: import %v, playback %v", page, by, bake, play)
			}
			if bake != nil {
				refused++
			}
		}
	}
	if refused == 0 {
		t.Error("no file was refused")
	}
}

func TestVorbisStreamRun(t *testing.T) {
	data := oggFixture(t, monoOgg)
	f, decode, err := NewVorbisDecoder(t.Context(), bytes.NewReader(data), 1147, 5419)
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewStream(f)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx, decode) }()
	<-s.Ready()
	if s.write.Load() < uint64(2*f.Rate) {
		t.Fatal("not primed")
	}
	m := New(a.Format{Rate: f.Rate, Channels: 2}, 1)
	m.Submit(play(1, a.Music, &a.Clip{Stream: s}))
	block := make([]float32, 127*2)
	pcm, _, err := oggvorbis.ReadAll(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	for i := range 200 {
		m.Render(block)
		for j := range 127 {
			pos := i*127 + j
			if pos < 200 {
				continue
			}
			if pos >= 5419 {
				pos = 1147 + (pos-1147)%(5419-1147)
			}
			if block[j*2] != pcm[pos] || block[j*2+1] != pcm[pos] {
				t.Fatal("mixer seam", i, j, block[j*2], pcm[pos])
			}
		}
	}
	cancel()
	if err = <-done; err != nil || s.Starvations() != 0 {
		t.Fatal(err, s.Starvations())
	}
}

type failRewind struct{ *bytes.Reader }

func (s failRewind) Seek(off int64, whence int) (int64, error) {
	if whence == io.SeekStart {
		return 0, io.ErrClosedPipe
	}
	return s.Reader.Seek(off, whence)
}

type stalledOgg struct{}

func (stalledOgg) Read([]byte) (int, error) { return 0, nil }

func TestVorbisErrors(t *testing.T) {
	data := oggFixture(t, monoOgg)
	ctx := t.Context()
	for _, bounds := range [][2]int{{-1, 1}, {1, 0}, {20, 10}, {200, 200}, {0, -1}} {
		if _, _, err := NewVorbisDecoder(ctx, bytes.NewReader(data), bounds[0], bounds[1]); err == nil {
			t.Fatal("accepted loop", bounds)
		}
	}
	for _, src := range []io.Reader{nil, bytes.NewReader(data[:55]), bytes.NewReader([]byte("broken header")), stalledOgg{}} {
		if _, _, err := NewVorbisDecoder(ctx, src, 0, 0); err == nil {
			t.Fatal("accepted invalid header")
		}
	}
	if _, _, err := NewVorbisDecoder(ctx, bytes.NewBuffer(data), 0, 200); err == nil {
		t.Fatal("loop without seek")
	}
	badCRC := bytes.Clone(data)
	badCRC[len(data)-1] ^= 1
	for _, tc := range []struct {
		src  io.Reader
		end  int
		want error
	}{
		{bytes.NewReader(data[:len(data)-1]), 0, io.ErrUnexpectedEOF},
		{bytes.NewReader(badCRC), 0, nil},
		{bytes.NewReader(data), 6721, nil},
		{failRewind{bytes.NewReader(data)}, 3000, io.ErrClosedPipe},
		{bytes.NewReader(data), 0, io.EOF},
	} {
		_, decode, err := NewVorbisDecoder(ctx, tc.src, 0, tc.end)
		if err != nil {
			t.Fatal(err)
		}
		b := make([]float32, 8000)
		n, err := decode(ctx, b)
		if err == nil || tc.want != nil && !errors.Is(err, tc.want) || tc.want == nil && errors.Is(err, io.EOF) {
			t.Fatal("unexpected decode result", tc.end, n, err)
		}
		if tc.want == io.EOF && n != 6720 {
			t.Fatal(n)
		}
		if next, again := decode(ctx, b); next != 0 || !errors.Is(again, err) {
			t.Fatal("replayed data after termination", next, again)
		}
	}
}

func TestVorbisCancel(t *testing.T) {
	data := oggFixture(t, stereoOgg)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := NewVorbisDecoder(ctx, bytes.NewReader(data), 0, 0); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	src := bytes.NewReader(data)
	_, decode, err := NewVorbisDecoder(t.Context(), src, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	remain := src.Len()
	if _, err := decode(t.Context(), make([]float32, 3)); !errors.Is(err, io.ErrShortBuffer) {
		t.Fatal(err)
	}
	if _, err := decode(ctx, make([]float32, 1024)); !errors.Is(err, context.Canceled) || src.Len() != remain {
		t.Fatal("read after cancellation", err)
	}
}
