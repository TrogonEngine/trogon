package render

import (
	"encoding/binary"
	"fmt"
	"image"
	"io"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/resources/neuraltexture"
)

const neuralPageSide = neuraltexture.PageSide
const neuralPageBytes = neuraltexture.PageBytes

type neuralPageLevel struct{ start, cols, rows int }
type neuralSlot struct {
	page, level int
	last        uint64
}

// NeuralStream keeps the small mip tail and a bounded number of compressed
// pages in the shared atlas. Use on the render thread between frames.
type NeuralStream struct {
	r                 *Renderer
	id                gfx.TextureID
	source            *neuraltexture.Pages
	levels            []neuralPageLevel
	root, table, pool int // pinned mip and byte offsets within the packed model
	slots             []neuralSlot
	live              map[int]int
	epoch             uint64
}

// NeuralStreamStats counts changes during one UpdateRegions call. A fault
// is a requested page that was absent at the start of the update.
type NeuralStreamStats struct {
	Mip, Faults, Loaded, Evicted, Pending, Resident int
	UploadBytes                                     uint64
}

// NewNeuralStream reads a power-of-two TNTC base colour map with a complete
// mip chain. slots bounds the number of fine 32×32 pages. The six coarsest
// levels stay pinned. Keep the source open for the lifetime of the stream.
func (r *Renderer) NewNeuralStream(label string, source io.ReaderAt, slots int) (*NeuralStream, error) {
	if err := r.optionAllowed("neural streaming"); err != nil {
		return nil, err
	}
	if _, ok := r.dev.(neuralRegionWriter); !ok || !r.dev.Caps().Backend.DesktopCompute() {
		return nil, gfx.ErrUnsupported
	}
	src, err := neuraltexture.OpenPages(source)
	if err != nil {
		return nil, err
	}
	w, h := src.Size()
	if slots < 1 || max(w, h) <= neuralPageSide {
		return nil, fmt.Errorf("render: neural stream needs a fine mip and at least one slot")
	}
	s := &NeuralStream{r: r, source: src, live: make(map[int]int)}
	count := 0
	for i := range gfx.MipCount(w, h) {
		mw, mh := gfx.MipSize(w, h, i)
		cols, rows := max(1, int(mw)/neuralPageSide), max(1, int(mh)/neuralPageSide)
		if max(cols, rows) > 1 {
			s.root++
		}
		s.levels = append(s.levels, neuralPageLevel{count, cols, rows})
		count += cols * rows
	}
	slots = min(slots, s.levels[s.root].start)
	prefix := src.Header()
	s.table = len(prefix)
	s.pool = s.table + count*4
	size := s.pool + (len(s.levels)-s.root+slots)*neuralPageBytes
	if uint64(size) > r.cullLimit() {
		return nil, gfx.ErrUnsupported
	}
	data := make([]byte, size)
	copy(data, prefix)
	data[18] = 1 // shader-only paged flag
	for level, l := range s.levels {
		if level < s.root {
			for i := range l.cols * l.rows {
				putU32(data[s.table+(l.start+i)*4:], s.fallback(level))
			}
			continue
		}
		at := s.pool + (level-s.root)*neuralPageBytes
		if err := src.ReadPage(level, 0, 0, data[at:at+neuralPageBytes]); err != nil {
			return nil, err
		}
		putU32(data[s.table+l.start*4:], uint32(at/4))
	}
	if err = r.registerNeuralMaterial(); err != nil {
		return nil, err
	}
	s.id, err = r.wordTexture(label+".slot", make([]byte, 4))
	if err != nil {
		return nil, err
	}
	if r.neural.resident == nil {
		r.neural.resident = make(map[gfx.TextureID]residentNeural)
	}
	r.neural.resident[s.id] = residentNeural{shared: &neuralSet{remaining: 1}, alpha: true}
	maps := [5]neuralChannel{{tail: neuralTail{blocks: data}}}
	if err = r.installNeuralSet([]*gfx.TextureID{&s.id}, maps); err == nil && r.autoGI.src.Textures != nil {
		err = s.gi(prefix, data[s.pool:s.pool+neuralPageBytes])
	}
	if err != nil {
		_ = r.DestroyTexture(s.id)
		return nil, err
	}
	s.slots = make([]neuralSlot, slots)
	for i := range s.slots {
		s.slots[i].page = -1
	}
	return s, nil
}

// The CPU baker uses a dense, at most 32×32 proxy of the pinned root.
func (s *NeuralStream) gi(prefix, root []byte) error {
	w, h := s.source.Size()
	w, h = gfx.MipSize(w, h, uint32(s.root))
	binary.LittleEndian.PutUint32(prefix[4:], w)
	binary.LittleEndian.PutUint32(prefix[8:], h)
	prefix[16] = 1
	const stride = neuralPageBytes / (neuralPageSide / 4)
	for row := range (h + 3) / 4 {
		prefix = append(prefix, root[stride*row:stride*row+((w+3)/4)*16]...)
	}
	d, err := neuraltexture.Open(prefix)
	if err != nil {
		return err
	}
	return s.r.neuralGI(s.id, neuralChannel{d: d})
}

// Texture is the material's BaseColor handle. Close after destroying its materials.
func (s *NeuralStream) Texture() gfx.TextureID { return s.id }

func (s *NeuralStream) fallback(level int) uint32 {
	return uint32(s.pool/4) | uint32(s.root-level)<<28
}

// Close frees the logical handle and returns the atlas range for reuse.
func (s *NeuralStream) Close() error {
	if s.id == 0 {
		return nil
	}
	err := s.r.DestroyTexture(s.id)
	s.id = 0
	s.source = nil
	return err
}

type neuralRequest struct{ page, level, x, y int }

// UpdateRegions requests the union of visible level-zero texel rectangles
// at mip and mip+1. Split wrapped rectangles at the repeat seam. The filter
// border is included automatically. Coarsen until the protected set fits,
// loading at most budget missing pages. Call again to finish pending work.
func (s *NeuralStream) UpdateRegions(visible []image.Rectangle, mip, budget int) (stats NeuralStreamStats, err error) {
	if _, ok := s.r.neural.resident[s.id]; !ok {
		return stats, gfx.ErrInvalidHandle
	}
	if err = s.r.optionAllowed("neural streaming"); err != nil {
		return stats, err
	}
	if mip < 0 || mip >= len(s.levels) || budget < 0 || len(visible) == 0 {
		return stats, fmt.Errorf("render: invalid neural footprint")
	}
	w, h := s.source.Size()
	for _, b := range visible {
		if b.Empty() || !b.In(image.Rect(0, 0, int(w), int(h))) {
			return stats, fmt.Errorf("render: invalid neural region %v", b)
		}
	}
	var queue []neuralRequest
	wanted := make(map[int]bool)
	for ; mip < s.root; mip++ {
		clear(wanted)
		queue = queue[:0]
		for level := mip; level < min(mip+2, s.root); level++ {
			s.requests(level, visible, wanted, &queue)
		}
		if len(queue) <= len(s.slots) {
			break
		}
	}
	if mip >= s.root {
		queue = nil
	}
	s.epoch++
	stats.Mip = mip
	for _, q := range queue {
		if slot, ok := s.live[q.page]; ok {
			s.slots[slot].last = s.epoch
		} else {
			stats.Faults++
		}
	}
	defer func() {
		stats.Pending = stats.Faults - stats.Loaded
		stats.Resident = len(s.live)
		if stats.UploadBytes > 0 {
			s.r.viewCache.valid = false
			s.r.shadowCache.invalidate()
		}
	}()
	for _, q := range queue {
		if stats.Loaded == budget {
			break
		}
		if _, ok := s.live[q.page]; ok {
			continue
		}
		if err = s.load(q, &stats); err != nil {
			return stats, err
		}
	}
	return stats, nil
}

func (s *NeuralStream) requests(level int, regions []image.Rectangle, wanted map[int]bool, out *[]neuralRequest) {
	l := s.levels[level]
	for _, b := range regions {
		x0, y0 := ((b.Min.X>>level)-1+neuralPageSide*l.cols)/neuralPageSide, ((b.Min.Y>>level)-1+neuralPageSide*l.rows)/neuralPageSide
		x1, y1 := (((b.Max.X-1)>>level)+1)/neuralPageSide+l.cols, (((b.Max.Y-1)>>level)+1)/neuralPageSide+l.rows
		for y := y0; y <= y1; y++ {
			for x := x0; x <= x1; x++ {
				page := l.start + (y%l.rows)*l.cols + x%l.cols
				if wanted[page] {
					continue
				}
				wanted[page] = true
				*out = append(*out, neuralRequest{page, level, x % l.cols, y % l.rows})
				if len(*out) > len(s.slots) {
					return
				}
			}
		}
	}
}

func (s *NeuralStream) load(q neuralRequest, stats *NeuralStreamStats) error {
	var data [neuralPageBytes]byte
	if err := s.source.ReadPage(q.level, q.x, q.y, data[:]); err != nil {
		return err
	}
	best := 0
	for i, slot := range s.slots {
		if slot.last < s.slots[best].last {
			best = i
		}
	}
	m := s.r.neural.resident[s.id]
	write := func(offset int, src []byte) error {
		n := &s.r.neural
		if err := writeNeuralRange(s.r.dev.(neuralRegionWriter), n.atlas, n.width, m.base+uint32(offset/4), src); err != nil {
			return err
		}
		copy(m.words[offset:], src)
		stats.UploadBytes += uint64(len(src))
		return nil
	}
	entry := func(page int, address uint32) error {
		var buf [4]byte
		putU32(buf[:], address)
		return write(s.table+4*page, buf[:])
	}
	// Never leave a live pointer to a partially overwritten page. If an
	// upload fails the evicted area still samples the pinned root.
	old := &s.slots[best]
	if old.page >= 0 {
		if err := entry(old.page, s.fallback(old.level)); err != nil {
			return err
		}
		delete(s.live, old.page)
		*old = neuralSlot{page: -1}
		stats.Evicted++
	}
	at := s.pool + (len(s.levels)-s.root+best)*neuralPageBytes
	if err := write(at, data[:]); err != nil {
		return err
	}
	if err := entry(q.page, uint32(at/4)); err != nil {
		return err
	}
	*old = neuralSlot{q.page, q.level, s.epoch}
	s.live[q.page] = best
	stats.Loaded++
	return nil
}
