package mixer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"

	"github.com/jfreymuth/oggvorbis/vorbis"
	a "github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

// NewVorbisDecoder reads the headers of one bounded Ogg Vorbis asset.
// Pass the returned format to NewStream and the decoder to Stream.Run on a
// producer task. The caller retains and closes src after the producer exits.
// Cancellation is checked between packets and reads. A blocking source must
// arrange its own I/O cancellation. A nonzero loop requires a stable ReadSeeker
// and repeats [loopStart, loopEnd) in source frames after playing [0, loopEnd).
// The decoder reports an end past EOF when the producer reaches the final page.
func NewVorbisDecoder(ctx context.Context, src io.Reader, loopStart, loopEnd int) (a.Format, Decode, error) {
	if err := ctx.Err(); err != nil {
		return a.Format{}, nil, err
	}
	if src == nil || loopStart < 0 || loopEnd < 0 || loopEnd > math.MaxInt32 || (loopStart != 0 && loopStart >= loopEnd) {
		return a.Format{}, nil, errors.New("invalid Vorbis source or loop")
	}
	d := &vorbisStream{oggPackets: oggPackets{src: src}, start: int64(loopStart), end: int64(loopEnd)}
	if loopEnd != 0 {
		seek, ok := src.(io.ReadSeeker)
		if !ok {
			return a.Format{}, nil, errors.New("Vorbis loop requires a seekable source")
		}
		off, err := seek.Seek(0, io.SeekCurrent)
		if err != nil {
			return a.Format{}, nil, err
		}
		d.seek, d.offset = seek, off
	}
	f, err := d.headers(ctx)
	if err != nil {
		return a.Format{}, nil, err
	}
	d.channels = f.Channels
	d.pcm = make([]float32, d.codec.BufferSize())
	return f, d.decode, nil
}

type vorbisStream struct {
	oggPackets
	codec                vorbis.Decoder
	channels             int
	pcm, block           []float32
	base, position       int64 // first frame of block and next frame to deliver
	seek                 io.Seeker
	start, end, loopBase int64
	previous, anchor     packetMark
	frames               a.VorbisFrames
	begun                bool
	terminal             error
}

func (d *vorbisStream) headers(ctx context.Context) (f a.Format, err error) {
	header, _, err := d.next(ctx)
	if err != nil {
		return f, err
	}
	if len(d.page.Lacing) != 1 || d.page.Granule != 0 {
		return f, errors.New("invalid Vorbis identification page")
	}
	if f, err = a.VorbisFormat(header); err != nil {
		return f, err
	}
	if err = d.codec.ReadHeader(header); err != nil {
		return f, err
	}
	identification := bytes.Clone(header)
	// Loop points are asset metadata. Comments never need to be expanded.
	header, _, err = d.next(ctx)
	if err != nil {
		return f, err
	}
	if err = a.ValidateVorbisComment(header); err != nil {
		return f, err
	}
	header, _, err = d.next(ctx)
	if err != nil {
		return f, err
	}
	if !d.pageDone() || d.sequence.Ended() || d.page.Granule != 0 {
		return f, errors.New("invalid Vorbis setup page")
	}
	if d.frames, err = a.NewVorbisFrames(identification, header); err != nil {
		return f, err
	}
	defer codecError(&err)
	err = d.codec.ReadHeader(header)
	return f, err
}

// A corrupt packet may contain out-of-range table references. Contain only
// decoder faults, never panics from the caller's Reader or the mixer.
func codecError(err *error) {
	if r := recover(); r != nil {
		*err = fmt.Errorf("invalid Vorbis packet: %v", r)
	}
}

func (d *vorbisStream) decodePacket(packet []byte) (pcm []float32, err error) {
	defer codecError(&err)
	return d.codec.DecodeInto(packet, d.pcm)
}

// lead is how many frames to drop at the start: those by which the packets of
// the first audio page pass its position. A stream cut out of a longer one
// without encoding it again begins like that. packet is the first of them.
func (d *vorbisStream) lead(packet []byte) (extra int64) {
	if d.sequence.Ended() {
		return 0 // there, the position trims the end
	}
	frames, data, at := d.frames, d.data, 0
	total, _ := frames.Next(packet)
	for _, n := range d.page.Lacing[d.mark.segment:] {
		if at += int(n); n == 255 {
			continue
		}
		// An invalid packet fails when its turn comes.
		add, _ := frames.Next(data[:at])
		total += add
		data, at = data[at:], 0
	}
	return max(0, total-d.page.Granule)
}

func (d *vorbisStream) advance(ctx context.Context) error {
	d.base += int64(len(d.block) / d.channels)
	packet, at, err := d.next(ctx)
	if err != nil {
		return err
	}
	block, err := d.decodePacket(packet)
	if err != nil {
		return err
	}
	if !d.begun {
		d.begun = true
		d.base = -d.lead(packet)
	}
	upto := d.base + int64(len(block)/d.channels)
	if d.pageDone() && !d.sequence.Ended() && d.page.Granule != upto {
		return errors.New("inconsistent Vorbis page granule")
	}
	if d.pageDone() && d.sequence.Ended() {
		// The last packet can include encoder padding beyond the EOS granule.
		if d.page.Granule < d.base || d.page.Granule > upto || d.page.Granule <= 0 || d.end > d.page.Granule {
			return errors.New("invalid Vorbis frame count or loop end")
		}
		upto = d.page.Granule
		block = block[:int(upto-d.base)*d.channels]
	}
	if d.end != 0 && d.base <= d.start && d.start < upto {
		// One packet of pre-roll reconstructs the exact overlap at the seam.
		d.anchor, d.loopBase = d.previous, d.base
	}
	d.previous, d.block = at, block
	for i, v := range d.block {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return errors.New("non-finite Vorbis PCM")
		}
		d.block[i] = max(-1, min(1, v))
	}
	return nil
}

func (d *vorbisStream) rewind(ctx context.Context) error {
	d.position = d.start
	// A short loop can stay entirely within one decoded packet.
	if d.start >= d.base {
		return nil
	}
	p, err := d.seek.Seek(d.anchor.offset, io.SeekStart)
	if err != nil {
		return err
	}
	if p != d.anchor.offset {
		return errors.New("incorrect Vorbis seek position")
	}
	d.sequence, d.offset = d.anchor.sequence, p
	if err = d.loadPage(ctx); err != nil {
		return err
	}
	if d.anchor.segment >= len(d.page.Lacing) {
		return errors.New("invalid Vorbis loop checkpoint")
	}
	for _, n := range d.page.Lacing[:d.anchor.segment] {
		d.data = d.data[int(n):]
	}
	d.mark.segment = d.anchor.segment
	d.codec.Clear()
	d.base, d.block = d.loopBase, nil
	return nil
}

func (d *vorbisStream) decode(ctx context.Context, dst []float32) (n int, err error) {
	if d.terminal != nil {
		return 0, d.terminal
	}
	if len(dst)%d.channels != 0 {
		return 0, io.ErrShortBuffer
	}
	defer func() { d.terminal = err }()
	for n < len(dst) {
		if err := ctx.Err(); err != nil {
			return n, err
		}
		if d.end != 0 && d.position == d.end {
			if err := d.rewind(ctx); err != nil {
				return n, err
			}
		}
		at := int(d.position-d.base) * d.channels
		if at >= len(d.block) {
			if err := d.advance(ctx); err != nil {
				return n, err
			}
			continue
		}
		rest := dst[n:]
		if d.end > 0 {
			rest = rest[:min(len(rest)/d.channels, int(d.end-d.position))*d.channels]
		}
		k := copy(rest, d.block[at:])
		n += k
		d.position += int64(k / d.channels)
	}
	return n, nil
}
