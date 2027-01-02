package render

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestGaussianPageWriter(t *testing.T) {
	cloud := splatBuildings()
	h, err := NewGaussianHierarchy(cloud)
	if err != nil {
		t.Fatal(err)
	}
	var data bytes.Buffer
	pages, err := h.WritePages(&data, 301)
	if err != nil {
		t.Fatal(err)
	}
	count, preview, offset := 0, 0, 0
	for _, page := range pages {
		if page.Offset != int64(offset) || len(page.Preview) == 0 {
			t.Fatal(page.Offset, offset)
		}
		block, err := DecodeGaussianPLY(data.Bytes()[offset:][:page.Size])
		if err != nil || len(block) > 301 {
			t.Fatal(err, len(block))
		}
		for _, g := range block {
			if g.Position.Sub(page.Bounds.Vec3()).Len() > page.Bounds[3] {
				t.Fatal("lost bounds")
			}
		}
		count += len(block)
		preview += len(page.Preview)
		offset += page.Size
	}
	t.Logf("%d compressed pages, %d points and %d preview points", len(pages), count, preview)
	if offset != data.Len() || count != len(cloud) || preview > count/2 {
		t.Fatal(offset, count, preview)
	}
}

type virtualSplatFile struct {
	data []byte
	gate chan struct{}
}

func splatPageCenter(i int) mgl32.Vec3 {
	return mgl32.Vec3{float32((i/2)%256) * 8, float32(i/512) * 8, float32(i%2)*6 - 3}
}

// Generate spatially distinct pages on demand by translating each
// chunk's quantization box. No giant test fixture or full-cloud allocation.
func (v *virtualSplatFile) ReadAt(dst []byte, offset int64) (int, error) {
	if offset == 0 {
		<-v.gate
	}
	if len(dst) != len(v.data) || offset%int64(len(dst)) != 0 {
		return 0, io.ErrUnexpectedEOF
	}
	copy(dst, v.data)
	h, body, err := gaussianHeader(dst)
	if err != nil {
		return 0, err
	}
	center := splatPageCenter(int(offset / int64(len(dst))))
	for j := range h.chunks {
		for k := range 6 {
			raw := body[4*(j*h.bounds+k):]
			putF32(raw, math.Float32frombits(binary.LittleEndian.Uint32(raw))+center[k%3])
		}
	}
	return len(dst), nil
}

func TestGaussianPagePool(t *testing.T) {
	if testing.Short() || !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("desktop GPU")
	}
	s := newStage(t, 96, 96, Config{AntiAliasing: AAOff, DisableRayTracing: true, NoBackgroundPrewarm: true})
	cloud := make([]Gaussian, 8192)
	for i := range cloud {
		x, y := float32(i%128)-63.5, float32(i/128)-31.5
		cloud[i] = Gaussian{Position: mgl32.Vec3{x * .01, y * .02, 0}, Scale: mgl32.Vec3{.008, .016, .01}, Color: mgl32.Vec4{.1, .8, .3, .8}}
	}
	file := virtualSplatFile{gate: make(chan struct{})}
	var err error
	file.data, err = EncodeCompressedPLY(cloud)
	if err != nil {
		t.Fatal(err)
	}
	n := 8
	if os.Getenv("TROGON_TEST_STREAM") == "1" {
		n = 131072
	}
	pages := make([]GaussianPage, n)
	for i := range pages {
		center := splatPageCenter(i)
		g := Gaussian{Position: center, Scale: mgl32.Vec3{.32, .32, .04}, Color: mgl32.Vec4{.1, .8, .3, .95}}
		pages[i] = GaussianPage{int64(i) * int64(len(file.data)), len(file.data), center.Vec4(1), []Gaussian{g}}
	}
	if _, err = s.r.NewGaussianStream(&file, pages, 128); !errors.Is(err, gfx.ErrUnsupported) {
		t.Fatal("too small", err)
	}
	const budget = 150000
	stream, err := s.r.NewGaussianStream(&file, pages, budget)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	release := sync.OnceFunc(func() { close(file.gate) })
	defer release()
	var texture gfx.TextureID
	var peak uint64
	var fallback, late int
	var longest time.Duration
	draw := func(i int) GaussianStreamStats {
		t.Helper()
		p := s.p
		p.Billboards = p.Billboards[:0]
		center := splatPageCenter(i)
		eye := center
		eye[2] = 0
		p.Views[0].View = mgl32.LookAtV(eye, center, mgl32.Vec3{0, 1, 0})
		p.Frame++
		start := time.Now()
		stats, err := stream.Append(p)
		longest = max(time.Since(start), longest)
		if err != nil || stats.VisiblePages != 1 || stats.ResidentBytes > budget || stats.ResidentPages > 1 {
			t.Fatal(i, stats, err)
		}
		if stats.Discarded {
			late++
		}
		fallback += stats.PreviewPages
		if len(p.Billboards) == 0 || p.Billboards[0].Position.Sub(center).Len() > 1 {
			t.Fatal("wrong visible page", i)
		}
		img := s.draw()
		for y := 44; y <= 52; y++ {
			for x := 44; x <= 52; x++ {
				if c := img.NRGBAAt(x, y); c.G < 110 || c.G < c.R {
					t.Fatal("missing pixel", i, x, y, c, stats)
				}
			}
		}
		if len(stream.slots) > 0 {
			id := stream.slots[0].texture
			if texture != 0 && texture != id {
				t.Fatal("texture reallocated")
			}
			texture = id
			bytes := s.r.dev.Bytes(id.Resource())
			if bytes != stats.ResidentBytes || bytes > budget {
				t.Fatal(bytes, stats)
			}
			peak = max(peak, bytes)
		}
		return stats
	}
	// A blocked storage read must not hold the render thread or leave
	// holes. The safety timer makes a blocking implementation fail.
	timer := time.AfterFunc(10*time.Second, release)
	defer timer.Stop()
	for _, i := range []int{0, 1} {
		if got := draw(i); got.PreviewPages != 1 || !got.Reading || got.Uploaded {
			t.Fatal(got)
		}
	}
	release()
	for _, i := range []int{1, n - 1, n / 2, 0} {
		for j := 0; ; j++ {
			got := draw(i)
			if got.PreviewPages == 0 {
				break
			}
			if j >= 50 {
				t.Fatal("page not available", i)
			}
			time.Sleep(time.Millisecond)
		}
	}
	t.Logf("%d virtual bytes, peak %d texture bytes, %d preview frames, %d stale reads, longest Append %v", int64(len(file.data))*int64(n), peak, fallback, late, longest)
	if late != 1 || peak == 0 || longest > 5*time.Second {
		t.Fatal(late, peak, longest)
	}
	if err = stream.Close(); err != nil || s.r.HasTexture(texture) {
		t.Fatal("pool leak", err)
	}
}

func gridSplats(n int, at mgl32.Vec3, opacity float32) []Gaussian {
	c := make([]Gaussian, n)
	for i := range c {
		c[i] = Gaussian{Position: at.Add(mgl32.Vec3{(float32(i%64) - 31.5) * .02, (float32(i/64) - float32(n/128)) * .02, 0}), Scale: mgl32.Vec3{.012, .012, .01}, Color: mgl32.Vec4{.1, .8, .3, opacity}}
	}
	return c
}

func streamStage(t *testing.T) *stage {
	t.Helper()
	if testing.Short() || !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("desktop GPU")
	}
	return newStage(t, 96, 96, Config{AntiAliasing: AAOff, DisableRayTracing: true, NoBackgroundPrewarm: true})
}

// appendAt appends the pages seen from three metres in front of a point.
func appendAt(t *testing.T, s *stage, stream *GaussianStream, at mgl32.Vec3) GaussianStreamStats {
	t.Helper()
	p := s.p
	p.Billboards, p.GaussianSH = p.Billboards[:0], p.GaussianSH[:0]
	p.Views[0].View = mgl32.LookAtV(at.Add(mgl32.Vec3{0, 0, 3}), at, mgl32.Vec3{0, 1, 0})
	p.Frame++
	stats, err := stream.Append(p)
	if err != nil {
		t.Fatal(err, stats)
	}
	return stats
}

// appendUntil waits for the reader until n pages are resident.
func appendUntil(t *testing.T, s *stage, stream *GaussianStream, at mgl32.Vec3, n int) GaussianStreamStats {
	t.Helper()
	for range 400 {
		if stats := appendAt(t, s, stream, at); stats.VisiblePages-stats.PreviewPages == n {
			return stats
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("pages not available")
	return GaussianStreamStats{}
}

// The sort buffers of a slot grow with the page in it.
func TestGaussianSlotGrows(t *testing.T) {
	var file bytes.Buffer
	var pages []GaussianPage
	for i, n := range []int{1088, 4096} {
		at := mgl32.Vec3{100 * float32(i), 0, 0}
		cloud := gridSplats(n, at, .8)
		data, err := EncodeCompressedPLY(cloud)
		if err != nil {
			t.Fatal(err)
		}
		pages = append(pages, GaussianPage{int64(file.Len()), len(data), at.Vec4(1.5), cloud[:1]})
		file.Write(data)
	}
	show := func(order ...int) (lit int) {
		s := streamStage(t)
		stream, err := s.r.NewGaussianStream(bytes.NewReader(file.Bytes()), pages, uint64(pages[1].Size)*3/2)
		if err != nil {
			t.Fatal(err)
		}
		defer stream.Close()
		for _, i := range order {
			appendUntil(t, s, stream, pages[i].Bounds.Vec3(), 1)
			img := s.draw()
			lit = 0
			for j := 1; j < len(img.Pix); j += 4 {
				if img.Pix[j] > 100 {
					lit++
				}
			}
		}
		return lit
	}
	if want, got := show(1), show(0, 1); want < 1000 || got != want {
		t.Errorf("the large page lights %d pixels after a small one and %d alone", got, want)
	}
}

// Pages read when other assets have taken the memory of the budget show their
// previews, and the pool grows once there is room again.
func TestGaussianStreamHeadroom(t *testing.T) {
	s := streamStage(t)
	h, err := NewGaussianHierarchy(append(gridSplats(2048, mgl32.Vec3{-.75, 0, 0}, .8), gridSplats(2048, mgl32.Vec3{.75, 0, 0}, .8)...))
	if err != nil {
		t.Fatal(err)
	}
	var file bytes.Buffer
	pages, err := h.WritePages(&file, 1024)
	if err != nil {
		t.Fatal(err)
	}
	s.draw()
	stream, err := s.r.NewGaussianStream(bytes.NewReader(file.Bytes()), pages, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if len(pages) < 3 || stream.capacity != len(pages) {
		t.Fatal(len(pages), stream.capacity)
	}
	full := s.r.dev.Stats().Memory.Total()
	s.r.cfg.VRAMBudget = full
	for range 5 {
		if stats := appendAt(t, s, stream, mgl32.Vec3{}); stats.PreviewPages != len(pages) || stats.Reading || len(s.p.Billboards) == 0 {
			t.Fatalf("without room: %+v", stats)
		}
	}
	s.r.cfg.VRAMBudget = full + uint64(len(stream.buffer))*3/2
	appendUntil(t, s, stream, mgl32.Vec3{}, 1)
	for range 20 {
		if stats := appendAt(t, s, stream, mgl32.Vec3{}); stats.ResidentPages != 1 || stats.PreviewPages != len(pages)-1 {
			t.Fatalf("with room for one page: %+v", stats)
		}
		time.Sleep(time.Millisecond)
	}
	s.r.cfg.VRAMBudget = 0
	appendUntil(t, s, stream, mgl32.Vec3{}, len(pages))
}

// A page whose splats are too faint for eight bits of opacity draws nothing
// and leaves the others alone.
func TestGaussianFaintPage(t *testing.T) {
	s := streamStage(t)
	h, err := NewGaussianHierarchy(append(gridSplats(256, mgl32.Vec3{-1, 0, 0}, .8), gridSplats(256, mgl32.Vec3{1, 0, 0}, .0015)...))
	if err != nil {
		t.Fatal(err)
	}
	var file bytes.Buffer
	pages, err := h.WritePages(&file, 256)
	if err != nil {
		t.Fatal(err)
	}
	stream, err := s.r.NewGaussianStream(bytes.NewReader(file.Bytes()), pages, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if appendUntil(t, s, stream, mgl32.Vec3{}, 2); len(pages) != 2 || len(s.p.Billboards) != 256 {
		t.Errorf("%d pages and %d splats", len(pages), len(s.p.Billboards))
	}
	s.draw()
}
