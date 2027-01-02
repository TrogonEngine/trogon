package mixer

import (
	"context"
	"errors"
	"io"

	a "github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

// A seek checkpoint points to the page containing the start of a packet,
// including the sequence state immediately before that page.
type packetMark struct {
	sequence a.OggSequence
	offset   int64
	segment  int
}

type oggPackets struct {
	src          io.Reader
	offset       int64
	sequence     a.OggSequence
	mark         packetMark
	page         a.OggPage
	buf          [a.OggPageSize]byte
	data, packet []byte
}

type packetInput struct {
	context.Context
	io.Reader
}

func (r packetInput) Read(b []byte) (int, error) {
	if err := r.Err(); err != nil {
		return 0, err
	}
	n, err := r.Reader.Read(b)
	if n == 0 && err == nil {
		return 0, io.ErrNoProgress
	}
	return n, err
}

func (r *oggPackets) pageDone() bool { return r.mark.segment == len(r.page.Lacing) }

func (r *oggPackets) loadPage(ctx context.Context) error {
	if r.sequence.Ended() {
		return io.EOF
	}
	p, err := a.ReadOggPage(packetInput{ctx, r.src}, r.buf[:])
	if err == io.EOF {
		return io.ErrUnexpectedEOF
	}
	if err != nil {
		return err
	}
	r.mark = packetMark{sequence: r.sequence, offset: r.offset}
	if err = r.sequence.Accept(p); err != nil {
		return err
	}
	r.offset += int64(27 + len(p.Lacing) + len(p.Data))
	r.page, r.data = p, p.Data
	return nil
}

func (r *oggPackets) next(ctx context.Context) ([]byte, packetMark, error) {
	var at packetMark
	r.packet = r.packet[:0]
	for {
		if err := ctx.Err(); err != nil {
			return nil, at, err
		}
		if r.pageDone() {
			if err := r.loadPage(ctx); err != nil {
				return nil, at, err
			}
		}
		if len(r.packet) == 0 {
			at = r.mark
		}
		n := int(r.page.Lacing[r.mark.segment])
		if len(r.packet)+n > a.MaxVorbisPacket {
			return nil, at, errors.New("Vorbis packet too large")
		}
		r.packet = append(r.packet, r.data[:n]...)
		r.data = r.data[n:]
		r.mark.segment++
		if n < 255 {
			if len(r.packet) == 0 {
				return nil, at, errors.New("empty Vorbis packet")
			}
			return r.packet, at, nil
		}
	}
}
