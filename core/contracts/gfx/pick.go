package gfx

import "uuid"

// IDReader is an optional, synchronous editor operation. Call immediately
// after Render with the same single-view packet, before recycling it.
type IDReader interface {
	ReadIDs(*FramePacket) (*IDBuffer, error)
}

// FilteredIDReader omits editor decorations from both ID and depth.
// A true entry skips every instance with that Entity. As for IDReader,
// the caller keeps the rendered packet intact until readback completes.
type FilteredIDReader interface {
	IDReader
	ReadIDsExcept(*FramePacket, map[uuid.UUID]bool) (*IDBuffer, error)
}

// IDBuffer stores one-based instance indices in RGB, top row first.
type IDBuffer struct {
	Width, Height int
	Pixels        []byte
	Entities      []uuid.UUID
}

// At returns zero for background, anonymous geometry and out-of-view clicks.
func (b *IDBuffer) At(x, y int) uuid.UUID {
	if x >= 0 && y >= 0 && x < b.Width && y < b.Height {
		p := b.Pixels[(y*b.Width+x)*4:]
		n := int(p[0]) | int(p[1])<<8 | int(p[2])<<16
		if n > 0 && n <= len(b.Entities) {
			return b.Entities[n-1]
		}
	}
	return uuid.UUID{}
}
