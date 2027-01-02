package video

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

var (
	red    = color.RGBA{255, 0, 0, 255}
	green  = color.RGBA{0, 255, 0, 255}
	blue   = color.RGBA{0, 0, 255, 255}
	yellow = color.RGBA{255, 255, 0, 255}
	clear0 = color.RGBA{}
)

func jpg(t testing.TB, c color.Color, w, h int) []byte {
	t.Helper()
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(im, im.Rect, image.NewUniform(c), image.Point{}, draw.Src)
	var b bytes.Buffer
	if err := jpeg.Encode(&b, im, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// bare removes the Huffman tables, as many cameras do.
func bare(data []byte) []byte {
	for {
		at, n := segment(data, 0xc4)
		if at < 0 {
			return data
		}
		data = append(append([]byte(nil), data[:at]...), data[at+n:]...)
	}
}

func riff(id string, data ...[]byte) []byte {
	all := bytes.Join(data, nil)
	out := binary.LittleEndian.AppendUint32([]byte(id), uint32(len(all)))
	if out = append(out, all...); len(all)%2 == 1 {
		out = append(out, 0)
	}
	return out
}

// aviFile is a film with a sound stream before the pictures.
func aviFile(w, h, fps uint32, codec string, frames ...[]byte) []byte {
	le := binary.LittleEndian.AppendUint32
	strh := func(kind string) []byte {
		b := append([]byte(kind), make([]byte, 16)...)
		b = le(le(b, 1000), fps*1000) // scale and rate
		return append(b, make([]byte, 28)...)
	}
	format := append(le(le(le(nil, 40), w), h), 1, 0, 24, 0)
	format = append(append(format, codec...), make([]byte, 20)...)
	list := func(kind string, data ...[]byte) []byte {
		return riff("LIST", append([][]byte{[]byte(kind)}, data...)...)
	}
	half := func(frames [][]byte) (out [][]byte) {
		for _, f := range frames {
			out = append(out, riff("00wb", []byte("abc")), list("rec ", riff("01dc", f)))
		}
		return out
	}
	n := (len(frames) + 1) / 2
	first := riff("RIFF", []byte("AVI "),
		list("hdrl", riff("avih", make([]byte, 56)), list("strl", riff("strh", strh("auds")), riff("strf", make([]byte, 18))),
			list("strl", riff("strh", strh("vids")), riff("strf", format))),
		riff("JUNK", make([]byte, 7)), list("movi", half(frames[:n])...), riff("idx1", make([]byte, 16)))
	// OpenDML puts what is over a gigabyte in more RIFF chunks.
	return append(first, riff("RIFF", []byte("AVIX"), list("movi", half(frames[n:])...))...)
}

// shows checks that frame i of a film is c in the middle.
func shows(t *testing.T, d Decoder, i int, at image.Point, c color.RGBA) {
	t.Helper()
	w, h := d.Size()
	im := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range im.Pix {
		im.Pix[i] = 0x77 // what a buffer had before must not matter
	}
	if err := d.Decode(i, im); err != nil {
		t.Fatalf("frame %d: %v", i, err)
	}
	r, g, b, a := im.At(at.X, at.Y).RGBA()
	near := func(got uint32, want uint8) bool { x := int(got>>8) - int(want); return x > -8 && x < 8 }
	if !near(r, c.R) || !near(g, c.G) || !near(b, c.B) || !near(a, c.A) {
		t.Errorf("frame %d is %v at %v, want %v", i, im.At(at.X, at.Y), at, c)
	}
}

func TestAVI(t *testing.T) {
	data := aviFile(32, 16, 25, "MJPG", jpg(t, red, 32, 16), bare(jpg(t, green, 32, 16)), nil, jpg(t, blue, 32, 16), jpg(t, yellow, 32, 16))
	d, err := Open(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if w, h := d.Size(); w != 32 || h != 16 || d.Frames() != 5 || d.Start(5) != 200*time.Millisecond {
		t.Fatalf("%dx%d, %d frames, %v long", w, h, d.Frames(), d.Start(5))
	}
	at := image.Pt(16, 8)
	for _, f := range []struct {
		i int
		c color.RGBA
	}{{3, blue}, {0, red}, {1, green}, {2, green}, {4, yellow}} {
		shows(t, d, f.i, at, f.c)
	}

	// A recording that stopped half way keeps its whole frames.
	cut := data[:len(data)-60]
	if d, err := OpenAVI(bytes.NewReader(cut), int64(len(cut))); err != nil || d.Frames() != 4 {
		t.Errorf("a cut file: %v", err)
	}
	for name, bad := range map[string][]byte{
		"other codec": aviFile(32, 16, 25, "H264", jpg(t, red, 32, 16)),
		"no frames":   aviFile(32, 16, 25, "MJPG"),
		"huge":        aviFile(1<<20, 16, 25, "MJPG", jpg(t, red, 32, 16)),
		"no rate":     aviFile(32, 16, 0, "MJPG", jpg(t, red, 32, 16)),
		"text":        []byte("RIFF is not enough to be a film"),
		"empty":       nil,
	} {
		if _, err := OpenAVI(bytes.NewReader(bad), int64(len(bad))); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	other := aviFile(32, 16, 25, "MJPG", jpg(t, red, 32, 8))
	if d, err = OpenAVI(bytes.NewReader(other), int64(len(other))); err != nil {
		t.Fatal(err)
	}
	if err := d.Decode(0, image.NewNRGBA(image.Rect(0, 0, 32, 16))); err == nil {
		t.Error("a frame of another size gives no error")
	}
}

// Each frame of a GIF draws over the one before, which its disposal keeps,
// clears or restores.
// A program that stops in the middle of a recording leaves lengths of 0, which
// it would have filled in at the end.
func TestAVICutOff(t *testing.T) {
	data := aviFile(32, 16, 25, "MJPG", jpg(t, red, 32, 16), jpg(t, green, 32, 16), jpg(t, blue, 32, 16), jpg(t, yellow, 32, 16))
	data = data[:bytes.Index(data, []byte("idx1"))]
	movi := bytes.Index(data, []byte("movi"))
	last := bytes.LastIndex(data, []byte("rec "))
	for _, at := range []int{4, movi - 4, last - 4} {
		clear(data[at : at+4])
	}
	d, err := Open(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if d.Frames() != 2 {
		t.Fatalf("%d frames, want 2", d.Frames())
	}
	shows(t, d, 0, image.Pt(16, 8), red)
	shows(t, d, 1, image.Pt(16, 8), green)
	// The last frame is not complete.
	if d, err = Open(bytes.NewReader(data), int64(len(data)-9)); err != nil || d.Frames() != 1 {
		t.Fatalf("with half a frame: %v, %v", d, err)
	}
}

func TestGIF(t *testing.T) {
	pal := color.Palette{color.Transparent, red, green, blue}
	part := func(r image.Rectangle, i uint8) *image.Paletted {
		im := image.NewPaletted(r, pal)
		for k := range im.Pix {
			im.Pix[k] = i
		}
		return im
	}
	all, left := image.Rect(0, 0, 20, 10), image.Rect(0, 0, 10, 10)
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, &gif.GIF{Image: []*image.Paletted{part(all, 1), part(left, 2), part(left, 3), part(image.Rect(0, 0, 1, 1), 1)},
		Delay: []int{5, 20, 0, 10}, Disposal: []byte{gif.DisposalNone, gif.DisposalPrevious, gif.DisposalBackground, 0},
		Config: image.Config{Width: 20, Height: 10, ColorModel: pal}}); err != nil {
		t.Fatal(err)
	}
	d, err := Open(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if d.Frames() != 4 || d.Start(1) != 50*time.Millisecond || d.Start(2) != 250*time.Millisecond || d.Start(3) != 350*time.Millisecond {
		t.Fatalf("%d frames, starting at %v %v %v", d.Frames(), d.Start(1), d.Start(2), d.Start(3))
	}
	l, r := image.Pt(5, 5), image.Pt(15, 5)
	for _, i := range []int{0, 1, 2, 3, 1, 3, 0} {
		shows(t, d, i, l, []color.RGBA{red, green, blue, clear0}[i])
		shows(t, d, i, r, red)
	}
	// The third frame drew on what was there before the second.
	whole := b.Bytes()
	b.Truncate(b.Len() / 2)
	if d, err := OpenGIF(bytes.NewReader(b.Bytes()), int64(b.Len())); err != nil || d.Frames() != 1 {
		t.Errorf("a cut GIF: %v", err)
	}
	// One that lacks only the byte that ends it has all its frames.
	if d, err := OpenGIF(bytes.NewReader(whole), int64(len(whole)-1)); err != nil || d.Frames() != 4 {
		t.Errorf("a GIF without its end: %v", err)
	}
}

func TestImages(t *testing.T) {
	var p bytes.Buffer
	im := image.NewRGBA(image.Rect(0, 0, 8, 4))
	draw.Draw(im, im.Rect, image.NewUniform(blue), image.Point{}, draw.Src)
	if err := png.Encode(&p, im); err != nil {
		t.Fatal(err)
	}
	files := fstest.MapFS{"in/f2.jpg": {Data: jpg(t, green, 8, 4)}, "in/f10.png": {Data: p.Bytes()}, "in/f1.jpg": {Data: jpg(t, red, 8, 4)}, "in/notes.txt": {}}
	d, err := OpenImages(files, "in/f*", 10)
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range []color.RGBA{red, green, blue} {
		shows(t, d, i, image.Pt(4, 2), c)
	}
	if _, err := OpenImages(files, "out/*", 10); err == nil {
		t.Error("no images give no error")
	}
	if _, err := OpenImages(files, "in/*", 0); err == nil {
		t.Error("no speed gives no error")
	}
}

// count is a film whose frames are their own number, ten a second.
type count struct {
	n       int
	decodes atomic.Int32
	bad     int
	gate    chan struct{} // a frame waits for it if not nil
	closed  atomic.Bool
}

func (c *count) Size() (int, int)          { return 2, 2 }
func (c *count) Frames() int               { return c.n }
func (c *count) Start(i int) time.Duration { return time.Duration(i) * 100 * time.Millisecond }
func (c *count) Close() error              { c.closed.Store(true); return nil }
func (c *count) Decode(i int, dst *image.NRGBA) error {
	if c.gate != nil {
		<-c.gate
	}
	c.decodes.Add(1)
	if i == c.bad {
		return errors.New("scratched")
	}
	for k := range dst.Pix {
		dst.Pix[k] = byte(i)
	}
	return nil
}

func play(t *testing.T, c *count, o Options) *Player {
	t.Helper()
	p, err := NewPlayer(c, o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Close() })
	return p
}

// at waits for the frame of now and checks its number.
func at(t *testing.T, p *Player, want int) {
	t.Helper()
	p.Wait()
	if got := p.Picture(); got == nil || got.Index != want || got.Image.Pix[0] != byte(want) {
		t.Fatalf("at %v the player shows %+v, want frame %d", p.Time(), got, want)
	}
}

func TestPlayer(t *testing.T) {
	const ms = time.Millisecond
	c := &count{n: 10, bad: -1}
	p := play(t, c, Options{})
	at(t, p, 0)
	p.Advance(250 * ms)
	at(t, p, 2)
	p.Pause()
	p.Advance(time.Hour)
	at(t, p, 2)
	p.Play()
	p.SetSpeed(.5)
	p.Advance(300 * ms)
	at(t, p, 4)
	p.SetSpeed(1)
	p.Seek(120 * ms)
	at(t, p, 1)
	p.Seek(990 * ms)
	at(t, p, 9)
	if p.Advance(50 * ms); !p.Ended() || p.Playing() {
		t.Error("the film went past its end")
	}
	at(t, p, 9)
	p.Play()
	at(t, p, 0)
	p.SetLoop(true)
	p.Advance(3350 * ms)
	at(t, p, 3)
	if p.Ended() || !p.Playing() {
		t.Error("a loop ended")
	}
	if p.Close(); !c.closed.Load() {
		t.Error("the film stays open")
	}
	p.Wait() // returns
}

// several is a film that decodes in parallel.
type several struct{ *count }

func (several) Parallel() {}

func TestPlayerParallel(t *testing.T) {
	c := &count{n: 7, bad: -1, gate: make(chan struct{})}
	p, err := NewPlayer(several{c}, Options{Loop: true})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	want := min(3, max(runtime.GOMAXPROCS(0)/2, 1))
	for range want { // all wait at once, or this blocks
		c.gate <- struct{}{}
	}
	close(c.gate)
	for i := range 40 {
		at(t, p, i%7)
		if i%5 == 0 {
			p.Seek(p.Time() + 1) // jumps nowhere
		}
		p.Advance(100 * time.Millisecond)
	}
}

// It decodes a few frames ahead and then rests.
func TestPlayerAhead(t *testing.T) {
	c := &count{n: 100, bad: -1}
	p := play(t, c, Options{Ahead: 4})
	rest := func(want int32) {
		t.Helper()
		for start := time.Now(); c.decodes.Load() < want && time.Since(start) < 5*time.Second; {
			time.Sleep(time.Millisecond)
		}
		time.Sleep(20 * time.Millisecond)
		if n := c.decodes.Load(); n != want {
			t.Fatalf("%d frames decoded, want %d", n, want)
		}
	}
	rest(5)
	p.Picture()
	p.Advance(200 * time.Millisecond)
	rest(7)
	if got := p.Picture(); got.Index != 2 {
		t.Errorf("frame %d was not ready", got.Index)
	}
}

// A decoder that is too slow, or a jump, leaves the last picture on the
// screen. A frame that cannot be read does too.
func TestPlayerLate(t *testing.T) {
	c := &count{n: 100, bad: 51, gate: make(chan struct{})}
	p := play(t, c, Options{Ahead: 1})
	if p.Picture() != nil {
		t.Fatal("a picture before the first was decoded")
	}
	c.gate <- struct{}{}
	at(t, p, 0)
	p.Seek(5 * time.Second)
	if got := p.Picture(); got.Index != 0 {
		t.Fatalf("frame %d after a jump", got.Index)
	}
	close(c.gate)
	at(t, p, 50)
	p.Advance(100 * time.Millisecond)
	p.Wait()
	if got := p.Picture(); got.Index != 50 || p.Err() == nil || !strings.Contains(p.Err().Error(), "scratched") {
		t.Fatalf("frame %d in place of a broken one, error %v", got.Index, p.Err())
	}
	p.Advance(100 * time.Millisecond)
	at(t, p, 52)
	p.Seek(0) // earlier, so frame 52 must not count as late
	p.Wait()
	at(t, p, 0)
}

// gated decodes each frame only once the test lets it.
type gated struct {
	*count
	gates []chan struct{}
}

func (g gated) Parallel() {}
func (g gated) Decode(i int, dst *image.NRGBA) error {
	<-g.gates[i]
	return g.count.Decode(i, dst)
}

// After a jump in a loop, a frame that lies ahead can be decoded before the one
// to show. The picture from before the jump stays until that one is there.
func TestPlayerLoopJump(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(6)) // for three frames at once
	const n = 40
	g := gated{&count{n: n, bad: -1}, make([]chan struct{}, n)}
	for i := range g.gates {
		g.gates[i] = make(chan struct{})
	}
	p, err := NewPlayer(g, Options{Loop: true, Ahead: 3})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	decoded := func(i int) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
			done := false
			p.mu.Lock()
			for k := range p.slots { // not by value: a busy one is written to
				s := &p.slots[k]
				done = done || s.Index == i && s.jump == p.jump && !s.busy
			}
			p.mu.Unlock()
			if done {
				return
			}
			if time.Now().After(end) {
				t.Fatalf("frame %d is not decoded", i)
			}
		}
	}
	open := func(i int) {
		t.Helper()
		close(g.gates[i])
		decoded(i)
	}
	for i := range 4 {
		open(i)
	}
	at(t, p, 0)
	// The last jump has frame 0 ahead of it, which its number does not show.
	for _, to := range []int{10, 20, 30, n - 1} {
		was := p.Picture().Index
		p.Seek(time.Duration(to) * 100 * time.Millisecond)
		if to == n-1 {
			decoded(0) // its gate is open since the start
		} else {
			open(to + 1)
		}
		for range 2 {
			if got := p.Picture().Index; got != was {
				t.Errorf("before frame %d is decoded, frame %d shows, not %d", to, got, was)
			}
		}
		open(to)
		at(t, p, to)
		for i := to + 2; i < min(to+4, n); i++ {
			open(i)
		}
	}
}

func TestShrink(t *testing.T) {
	im := image.NewNRGBA(image.Rect(0, 0, 64, 32))
	draw.Draw(im, image.Rect(0, 0, 32, 32), image.NewUniform(color.RGBA{255, 0, 0, 255}), image.Point{}, draw.Src)
	draw.Draw(im, image.Rect(32, 0, 64, 32), image.NewUniform(color.RGBA{188, 188, 188, 255}), image.Point{}, draw.Src)
	px := shrink(nil, im, 16)
	if len(px) != 16*16*3 || px[0] != 1 || px[1] != 0 {
		t.Fatalf("%d values, first %v", len(px), px[:3])
	}
	if g := px[len(px)-1]; g < .49 || g > .52 {
		t.Errorf("sRGB 188 is %v in linear light, want a half", g)
	}
}

func BenchmarkAVI1080p(b *testing.B) {
	im := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	for i := range im.Pix {
		im.Pix[i] = byte(i/4%1920/8 + i/7680/8*3 + i*i>>9&15)
	}
	var j bytes.Buffer
	_ = jpeg.Encode(&j, im, &jpeg.Options{Quality: 80})
	data := aviFile(1920, 1080, 30, "MJPG", j.Bytes())
	d, err := OpenAVI(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		b.Fatal(err)
	}
	dst := image.NewNRGBA(image.Rect(0, 0, 1920, 1080))
	for b.Loop() {
		if err := d.Decode(0, dst); err != nil {
			b.Fatal(err)
		}
	}
}

// A damaged frame does not keep back those after it.
func TestGIFDamaged(t *testing.T) {
	pal := color.Palette{color.Transparent, red, green, blue}
	g := &gif.GIF{Config: image.Config{Width: 20, Height: 10, ColorModel: pal}}
	for i := range 4 {
		im := image.NewPaletted(image.Rect(0, 0, 20-5*i, 10), pal)
		for k := range im.Pix {
			im.Pix[k] = []uint8{1, 2, 3, 2}[i]
		}
		g.Image, g.Delay, g.Disposal = append(g.Image, im), append(g.Delay, 10), append(g.Disposal, gif.DisposalPrevious)
	}
	g.Disposal[0] = gif.DisposalNone
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, g); err != nil {
		t.Fatal(err)
	}
	d, err := OpenGIF(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil {
		t.Fatal(err)
	}
	// Codes that nothing has defined yet.
	f := d.(*gifFilm).frames[1]
	for k := f.end - 6; k < f.end-1; k++ {
		b.Bytes()[k] = 0xff
	}
	still := image.NewNRGBA(image.Rect(0, 0, 20, 10))
	for range 2 {
		for range 2 {
			if d.Decode(1, still) == nil {
				t.Error("the damaged frame gives no error")
			}
		}
		shows(t, d, 2, image.Pt(5, 5), blue)
		shows(t, d, 2, image.Pt(15, 5), red)
		shows(t, d, 3, image.Pt(4, 5), green)
		shows(t, d, 3, image.Pt(8, 5), red)
	}
}

// lamp is a renderer that keeps the last picture and the last light.
type lamp struct {
	gfx.Renderer
	picture byte
	light   float32
}

func (*lamp) CreateDynamicTexture(string, uint32, uint32) (gfx.TextureID, error) { return 1, nil }
func (l *lamp) WriteDynamicTexture(_ gfx.TextureID, pix []byte) error {
	l.picture = pix[0]
	return nil
}
func (l *lamp) UpdateLightImage(_, _ int, rgb []float32) error { l.light = rgb[0]; return nil }
func (*lamp) LightImageSize(int) int                           { return 2 }

// A light that was off shows the picture of now, not one from before.
func TestScreenLightAgain(t *testing.T) {
	c := &count{n: 200, bad: -1}
	p := play(t, c, Options{})
	l := &lamp{}
	s, err := NewScreen(l, "tv", p)
	if err != nil {
		t.Fatal(err)
	}
	step := func(n int) {
		t.Helper()
		for range n {
			p.Advance(100 * time.Millisecond)
			p.Wait()
			if err := s.Update(0); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, part := range []struct{ image, frames int }{{1, 20}, {0, 40}, {1, 0}} {
		if err := s.Light(part.image); err != nil {
			t.Fatal(err)
		}
		step(part.frames)
	}
	if err := s.Update(0); err != nil {
		t.Fatal(err)
	}
	im := &image.NRGBA{Pix: []byte{60, 60, 60, 60}, Stride: 4, Rect: image.Rect(0, 0, 1, 1)}
	if want := shrink(nil, im, 1)[0]; l.picture != 60 || l.light != want {
		t.Errorf("picture %d gives a light of %v, want %v", l.picture, l.light, want)
	}
}
