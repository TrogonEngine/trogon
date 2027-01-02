package neuraltexture

import (
	"encoding/binary"
	"fmt"
	"io"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// PageSide is the number of texels on a side of one resident page.
const PageSide = 32

// PageBytes is the number of encoded bytes in a padded page.
const PageBytes = PageSide / side * (PageSide / side) * blockBytes

// Pages reads individual regions of a TNTC mip chain. Only the header,
// decoder weights and mip offsets are retained. The caller owns the source.
type Pages struct {
	src           io.ReaderAt
	prefix        [headerBytes + modelBytes]byte
	offsets       []int64
	width, height uint32
}

// OpenPages validates the header of a power-of-two texture with a complete
// mip chain. Truncation of a specific page is reported when reading it.
func OpenPages(src io.ReaderAt) (*Pages, error) {
	if src == nil {
		return nil, fmt.Errorf("neuraltexture: nil page source")
	}
	p := &Pages{src: src}
	if _, err := src.ReadAt(p.prefix[:], 0); err != nil {
		return nil, err
	}
	h := p.prefix[:]
	w, v := binary.LittleEndian.Uint32(h[4:]), binary.LittleEndian.Uint32(h[8:])
	levels := uint32(h[16])
	if _, err := size(w, v, levels); err != nil || string(h[:4]) != magic || h[17] > 1 || h[18] != 0 || h[19] != 0 ||
		w&(w-1) != 0 || v&(v-1) != 0 || levels != gfx.MipCount(w, v) {
		return nil, fmt.Errorf("neuraltexture: expected complete power-of-two TNTC chain")
	}
	p.width, p.height = w, v
	pos := int64(len(h))
	for l := range levels {
		p.offsets = append(p.offsets, pos)
		x, y := gfx.MipSize(w, v, l)
		pos += int64(blocks(x, y) * blockBytes)
	}
	return p, nil
}

// Header returns a copy of the TNTC header and decoder.
func (p *Pages) Header() []byte { return append([]byte(nil), p.prefix[:]...) }

// Size reports the level-zero dimensions.
func (p *Pages) Size() (uint32, uint32) { return p.width, p.height }

// ReadPage reads the encoded blocks in one page, padding unused rows
// and columns at low mips. x and y are page indices at the specified mip.
func (p *Pages) ReadPage(level, x, y int, dst []byte) error {
	if level < 0 || level >= len(p.offsets) || len(dst) != PageBytes {
		return fmt.Errorf("neuraltexture: invalid level or page buffer")
	}
	w, h := gfx.MipSize(p.width, p.height, uint32(level))
	if x < 0 || y < 0 || x >= (int(w)+PageSide-1)/PageSide || y >= (int(h)+PageSide-1)/PageSide {
		return fmt.Errorf("neuraltexture: invalid page coordinates")
	}
	const tile = PageSide / side
	cols, rows := (int(w)+side-1)/side, (int(h)+side-1)/side
	clear(dst)
	for j := range min(rows, tile) {
		at := p.offsets[level] + int64(((y*tile+j)*cols+x*tile)*blockBytes)
		begin := j * tile * blockBytes
		if _, err := p.src.ReadAt(dst[begin:begin+min(tile, cols)*blockBytes], at); err != nil {
			return err
		}
	}
	return nil
}
