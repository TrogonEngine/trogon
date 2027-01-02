package render

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// GaussianStreamStats reports the packed texture pool. View-dependent
// indices, sort scratch and the ordinary billboard stream are separate.
type GaussianStreamStats struct {
	ResidentBytes                             uint64
	ResidentPages, VisiblePages, PreviewPages int
	Uploaded, Discarded, Reading              bool
}

type gaussianSlot struct {
	texture gfx.TextureID
	page    int
	records []gfx.Billboard
}

type pageRead struct {
	page    int
	payload packedCloudData
	err     error
}

// GaussianStream keeps a bounded number of packed textures and a single
// outstanding read. Append and Close run on the renderer thread. The reader
// and directory must remain valid and unchanged until Close returns.
type GaussianStream struct {
	r              *Renderer
	source         io.ReaderAt
	pages          []GaussianPage
	slots          []gaussianSlot
	resident       map[int]int
	capacity, size int
	room           int // slots that fit now, with those in use
	buffer         []byte
	pending        chan pageRead
	priority       []int
	extent         []float32
	wanted         []bool
}

// NewGaussianStream uses equal-size slots sized for the largest input
// page. budget is the maximum total byte size of their GPU textures.
func (r *Renderer) NewGaussianStream(source io.ReaderAt, pages []GaussianPage, budget uint64) (*GaussianStream, error) {
	if err := r.optionAllowed("Gaussian streaming"); err != nil {
		return nil, err
	}
	if source == nil || len(pages) == 0 {
		return nil, fmt.Errorf("render: empty Gaussian stream")
	}
	largest := 0
	for i, page := range pages {
		if page.Offset < 0 || page.Size <= 0 || page.Size > math.MaxInt-16 || int64(page.Size) > math.MaxInt64-page.Offset || !finite(page.Bounds[:]...) || page.Bounds[3] <= 0 || len(page.Preview) == 0 {
			return nil, fmt.Errorf("render: invalid Gaussian page %d", i)
		}
		for _, g := range page.Preview {
			if _, err := g.billboard(); err != nil {
				return nil, err
			}
			if len(g.SH) > 0 {
				if err := validateSH(g.SH); err != nil {
					return nil, err
				}
			}
		}
		largest = max(largest, page.Size+16)
	}
	w, h := wordExtent(uint64(largest), r.limits.MaxTextureDimension2D)
	bytes := w * h * 4
	if bytes == 0 || bytes > budget || bytes > r.StreamingHeadroom() {
		return nil, fmt.Errorf("render: Gaussian page exceeds available pool: %w", gfx.ErrUnsupported)
	}
	if err := r.warmPacked(); err != nil {
		return nil, err
	}
	return &GaussianStream{r: r, source: source, pages: pages, capacity: int(min(uint64(len(pages)), budget/bytes)), size: largest,
		buffer: make([]byte, bytes), resident: make(map[int]int), extent: make([]float32, len(pages)), wanted: make([]bool, len(pages))}, nil
}

func (s *GaussianStream) request(i int) {
	done := make(chan pageRead, 1)
	s.pending = done
	page, src := s.pages[i], s.source
	go func() {
		data := make([]byte, page.Size)
		n, err := src.ReadAt(data, page.Offset)
		result := pageRead{page: i}
		if n == len(data) && (err == nil || errors.Is(err, io.EOF)) {
			result.payload, result.err = packedPayload(data, nil)
		} else if err != nil {
			result.err = err
		} else {
			result.err = io.ErrUnexpectedEOF
		}
		done <- result
	}()
}

func (s *GaussianStream) upload(result pageRead) error {
	r, p := s.r, result.payload
	if result.err != nil {
		return fmt.Errorf("render: Gaussian page %d: %w", result.page, result.err)
	}
	copy(s.buffer, p.header[:])
	copy(s.buffer[16:], p.body)
	at := len(s.slots)
	if at < s.room {
		id, err := r.wordTexture("splats.page", s.buffer[:s.size])
		if err != nil {
			return err
		}
		s.slots = append(s.slots, gaussianSlot{texture: id})
	} else {
		// Never evict a page selected for this frame. An arriving page
		// outside the current selection was discarded before this call.
		for j := range s.slots {
			old := s.slots[j].page
			if !s.wanted[old] && (at == len(s.slots) || s.extent[old] < s.extent[s.slots[at].page]) {
				at = j
			}
		}
		if at == len(s.slots) {
			return fmt.Errorf("render: no evictable Gaussian page")
		}
		slot := &s.slots[at]
		if err := r.dev.WriteTexture(slot.texture, 0, 0, s.buffer); err != nil {
			return err
		}
		delete(s.resident, slot.page)
	}
	slot := &s.slots[at]
	for i := range p.records {
		p.records[i].PackedCloud = slot.texture
	}
	slot.records, slot.page = p.records, result.page
	s.resident[result.page] = at
	r.keepPacked(slot.texture, p, len(p.records))
	r.viewCache.valid = false
	return nil
}

// Append selects pages for all current views. It polls the previous read
// without blocking and starts at most one new read. Submit this packet
// before calling Append again, since texture slots may then be reused.
func (s *GaussianStream) Append(p *gfx.FramePacket) (GaussianStreamStats, error) {
	var stats GaussianStreamStats
	if s.r == nil {
		return stats, gfx.ErrClosed
	}
	if err := s.r.optionAllowed("Gaussian streaming"); err != nil {
		return stats, err
	}
	if p == nil || len(p.Views) == 0 {
		return stats, fmt.Errorf("render: Gaussian stream needs a view")
	}
	views := splatCameras(p)
	clear(s.wanted)
	s.priority = s.priority[:0]
	for i := range s.pages {
		s.extent[i] = splatExtent(views, s.pages[i].Bounds)
		if s.extent[i] >= 0 {
			s.priority = append(s.priority, i)
		}
	}
	slices.SortFunc(s.priority, func(i, j int) int { return cmp.Or(cmp.Compare(s.extent[j], s.extent[i]), cmp.Compare(i, j)) })
	s.room = s.capacity
	if n := s.capacity - len(s.slots); n > 0 {
		// Other assets may have taken the memory that the budget counts on.
		s.room = len(s.slots) + int(min(uint64(n), s.r.StreamingHeadroom()/uint64(len(s.buffer))))
	}
	selected := s.priority[:min(s.room, len(s.priority))]
	for _, i := range selected {
		s.wanted[i] = true
	}
	select {
	case result := <-s.pending:
		s.pending = nil
		if s.wanted[result.page] {
			if err := s.upload(result); err != nil {
				return stats, err
			}
			stats.Uploaded = true
		} else {
			stats.Discarded = true
		}
	default:
	}
	if s.pending == nil {
		for _, i := range selected {
			if _, ok := s.resident[i]; !ok {
				s.request(i)
				break
			}
		}
	}
	stats.Reading = s.pending != nil
	stats.ResidentPages = len(s.slots)
	stats.ResidentBytes = uint64(len(s.slots)) * uint64(len(s.buffer))
	stats.VisiblePages = len(s.priority)
	start, band := len(p.Billboards), len(p.GaussianSH)
	materials := len(p.GaussianMaterials)
	for _, i := range s.priority {
		if slot, ok := s.resident[i]; ok {
			p.Billboards = append(p.Billboards, s.slots[slot].records...)
		} else {
			stats.PreviewPages++
			if err := AppendGaussians(p, s.pages[i].Preview); err != nil {
				p.Billboards, p.GaussianSH = p.Billboards[:start], p.GaussianSH[:band]
				p.GaussianMaterials = p.GaussianMaterials[:materials]
				return stats, err
			}
		}
	}
	return stats, nil
}

// Close drains any outstanding reader before releasing the pool. The
// caller retains ownership of the file or other source.
func (s *GaussianStream) Close() error {
	if s.r == nil {
		return nil
	}
	if s.pending != nil {
		<-s.pending
	}
	var err error
	if !s.r.closed {
		for _, slot := range s.slots {
			err = errors.Join(err, s.r.DestroyTexture(slot.texture))
		}
	}
	*s = GaussianStream{}
	return err
}
