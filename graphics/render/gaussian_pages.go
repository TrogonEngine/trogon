package render

import (
	"fmt"
	"io"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
)

// GaussianPage locates a complete compressed PLY in an io.ReaderAt.
// Bounds stores world centre and radius. Preview stays available while
// the full page is outside the GPU pool or awaiting I/O.
type GaussianPage struct {
	Offset  int64
	Size    int
	Bounds  mgl32.Vec4
	Preview []Gaussian
}

// WritePages writes concatenated, spatially contiguous compressed PLYs
// starting at byte zero. Save the returned directory with the asset.
// Each page follows EncodeCompressedPLY's colour and SH restrictions.
func (h *GaussianHierarchy) WritePages(w io.Writer, maxPoints int) ([]GaussianPage, error) {
	if w == nil || h == nil || len(h.nodes) == 0 || maxPoints < 4 {
		return nil, fmt.Errorf("render: Gaussian pages require a writer and capacity of at least four")
	}
	// The tree's leaf ranges are already contiguous in spatial order.
	type span struct{ first, count uint32 }
	ranges := make([]span, len(h.nodes))
	for i := len(ranges) - 1; i >= 0; i-- {
		n := &h.nodes[i]
		if n.count != 0 {
			ranges[i] = span{n.leftOrFirst, n.count}
		} else {
			left, right := ranges[n.leftOrFirst], ranges[n.leftOrFirst+1]
			ranges[i] = span{left.first, left.count + right.count}
		}
	}
	var pages []GaussianPage
	var offset int64
	var preview func(uint32, []Gaussian) []Gaussian
	preview = func(i uint32, out []Gaussian) []Gaussian {
		n := &h.nodes[i]
		if !n.splitOnly && (n.count > 0 || ranges[i].count <= 32 && !n.edge) {
			g := n.coarse
			g.SH = slices.Clone(g.SH)
			return append(out, g)
		}
		if n.count > 0 {
			for _, g := range h.leaves[n.leftOrFirst:][:n.count] {
				g.SH = slices.Clone(g.SH)
				out = append(out, g)
			}
			return out
		}
		return preview(n.leftOrFirst+1, preview(n.leftOrFirst, out))
	}
	var write func(uint32) error
	write = func(i uint32) error {
		n, part := &h.nodes[i], ranges[i]
		if int(part.count) > maxPoints {
			if err := write(n.leftOrFirst); err != nil {
				return err
			}
			return write(n.leftOrFirst + 1)
		}
		data, err := EncodeCompressedPLY(h.leaves[part.first:][:part.count])
		if err != nil {
			return err
		}
		if int64(len(data)) > math.MaxInt64-offset {
			return fmt.Errorf("render: Gaussian asset exceeds file offsets")
		}
		nwrite, err := w.Write(data)
		if err != nil {
			return err
		}
		if nwrite != len(data) {
			return io.ErrShortWrite
		}
		pages = append(pages, GaussianPage{Offset: offset, Size: nwrite, Bounds: n.bounds, Preview: preview(i, nil)})
		offset += int64(nwrite)
		return nil
	}
	if err := write(0); err != nil {
		return nil, err
	}
	return pages, nil
}
