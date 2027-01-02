package texcodec

import (
	"errors"
	"fmt"
	"runtime"
	"sync"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// ErrInvalidBlock is returned by [Decode] for a block that is not a valid
// encoding of its format, or (ASTC) one that needs the HDR profile.
var ErrInvalidBlock = errors.New("texcodec: invalid block")

// Supports reports whether the package encodes and decodes f.
func Supports(f gfx.TextureFormat) bool { return f.IsETC2() || f.IsASTC() }

// codec is one format: its block size and per-block functions. A block's
// texels are row-major, n by n.
type codec struct {
	n, bytes int
	encode   func(dst []byte, px [][4]byte)
	decode   func(src []byte, px [][4]byte) error
}

func codecOf(f gfx.TextureFormat) (codec, error) {
	srgb := f.IsSRGB()
	switch f {
	case gfx.FormatETC2RGB8Unorm, gfx.FormatETC2RGB8UnormSRGB:
		return codec{4, 8, encodeETC2RGB, func(b []byte, px [][4]byte) error { decodeETC2RGB(b, px); return nil }}, nil
	case gfx.FormatETC2RGBA8Unorm, gfx.FormatETC2RGBA8UnormSRGB:
		return codec{4, 16, func(dst []byte, px [][4]byte) {
			encodeEACAlpha(dst, px, 3)
			encodeETC2RGB(dst[8:], px)
		}, func(b []byte, px [][4]byte) error {
			decodeETC2RGB(b[8:], px)
			decodeEACAlpha(b, px, 3)
			return nil
		}}, nil
	case gfx.FormatEACR11Unorm:
		return codec{4, 8, func(dst []byte, px [][4]byte) { encodeEAC11(dst, px, 0) }, func(b []byte, px [][4]byte) error {
			for i := range px {
				px[i] = [4]byte{0, 0, 0, 255}
			}
			decodeEAC11(b, px, 0)
			return nil
		}}, nil
	case gfx.FormatEACRG11Unorm:
		return codec{4, 16, func(dst []byte, px [][4]byte) {
			encodeEAC11(dst, px, 0)
			encodeEAC11(dst[8:], px, 1)
		}, func(b []byte, px [][4]byte) error {
			for i := range px {
				px[i] = [4]byte{0, 0, 0, 255}
			}
			decodeEAC11(b, px, 0)
			decodeEAC11(b[8:], px, 1)
			return nil
		}}, nil
	}
	if f.IsASTC() {
		n := int(f.BlockSize())
		e := newASTCEncoder(n, srgb)
		return codec{n, 16, e.encode, func(b []byte, px [][4]byte) error { return decodeASTC(b, n, n, srgb, px) }}, nil
	}
	return codec{}, fmt.Errorf("texcodec: %s is not an ETC2, EAC or ASTC format", f)
}

// Decode decodes one level of w by h texels of format f into tightly
// packed RGBA8. EAC R11 gives (r, 0, 0, 255) and RG11 (r, g, 0, 255), as
// sampling the compressed texture would; 11-bit values round to 8 bits.
// sRGB formats decode to sRGB-encoded bytes.
func Decode(f gfx.TextureFormat, w, h int, src []byte) ([]byte, error) {
	c, err := codecOf(f)
	if err != nil {
		return nil, err
	}
	if w <= 0 || h <= 0 || uint64(len(src)) != gfx.LevelBytes(f, uint32(w), uint32(h), 0) {
		return nil, fmt.Errorf("texcodec: %s %dx%d needs %d bytes, got %d", f, w, h, gfx.LevelBytes(f, uint32(max(w, 0)), uint32(max(h, 0)), 0), len(src))
	}
	out := make([]byte, 4*w*h)
	bw, bh := (w+c.n-1)/c.n, (h+c.n-1)/c.n
	err = forRows(bh, bw*bh*c.n*c.n, func(by int, px [][4]byte) error {
		for bx := range bw {
			if err := c.decode(src[(by*bw+bx)*c.bytes:][:c.bytes], px); err != nil {
				return fmt.Errorf("%w: %s block (%d, %d): %v", ErrInvalidBlock, f, bx, by, err)
			}
			for y := range min(c.n, h-by*c.n) {
				for x := range min(c.n, w-bx*c.n) {
					copy(out[4*((by*c.n+y)*w+bx*c.n+x):], px[y*c.n+x][:])
				}
			}
		}
		return nil
	}, c.n*c.n)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Encode compresses a w by h RGBA8 image (4 bytes a texel, rows packed)
// into format f. ETC2 RGB8 ignores alpha, EAC R11 encodes red and RG11
// red and green. Edges that do not fill a block repeat the last row and
// column. The output does not depend on the machine.
func Encode(f gfx.TextureFormat, rgba []byte, w, h int) ([]byte, error) {
	c, err := codecOf(f)
	if err != nil {
		return nil, err
	}
	if w <= 0 || h <= 0 || len(rgba) != 4*w*h {
		return nil, fmt.Errorf("texcodec: %d bytes for a %dx%d RGBA8 image", len(rgba), w, h)
	}
	bw, bh := (w+c.n-1)/c.n, (h+c.n-1)/c.n
	out := make([]byte, bw*bh*c.bytes)
	_ = forRows(bh, bw*bh*c.n*c.n, func(by int, px [][4]byte) error {
		for bx := range bw {
			for y := range c.n {
				sy := min(by*c.n+y, h-1)
				for x := range c.n {
					sx := min(bx*c.n+x, w-1)
					copy(px[y*c.n+x][:], rgba[4*(sy*w+sx):])
				}
			}
			c.encode(out[(by*bw+bx)*c.bytes:][:c.bytes], px)
		}
		return nil
	}, c.n*c.n)
	return out, nil
}

// forRows runs fn for every block row, on several goroutines when the
// level has enough texels to pay for them. Each goroutine has its own
// block buffer of texels entries.
func forRows(rows, work int, fn func(row int, px [][4]byte) error, texels int) error {
	workers := min(runtime.GOMAXPROCS(0), rows, max(work/(64*64), 1))
	if workers <= 1 {
		px := make([][4]byte, texels)
		for r := range rows {
			if err := fn(r, px); err != nil {
				return err
			}
		}
		return nil
	}
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		next  int
		first error
		at    = rows
	)
	for range workers {
		wg.Go(func() {
			px := make([][4]byte, texels)
			for {
				mu.Lock()
				r := next
				next++
				stop := first != nil
				mu.Unlock()
				if r >= rows || stop {
					return
				}
				if err := fn(r, px); err != nil {
					mu.Lock()
					// Report the first failing row, as a serial run would.
					if r < at {
						first, at = err, r
					}
					mu.Unlock()
				}
			}
		})
	}
	wg.Wait()
	return first
}

func clamp8(v int) int { return min(max(v, 0), 255) }

func sq(v int) int { return v * v }
