package audio

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
)

// Vorbis describes one compressed, single-stream Ogg Vorbis asset. Data
// contains the original Ogg pages. Loop points are half-open source frame
// indices. A zero end disables looping.
type Vorbis struct {
	Format
	Frames, LoopStart, LoopEnd int
	Data                       []byte
}

// VorbisHeaderSize is the size of the OGG1 envelope: signature, rate,
// channels, loop start, loop end and frame count. Integers are uint32 LE.
const VorbisHeaderSize = 24

// EncodeVorbis validates the Ogg stream and loop without decoding PCM.
func EncodeVorbis(data []byte, start, end int) ([]byte, error) {
	if len(data) > math.MaxInt-VorbisHeaderSize {
		return nil, errors.New("Vorbis blob too large")
	}
	f, frames, err := inspectVorbis(data)
	if err != nil {
		return nil, err
	}
	if !validPCM(f, frames, start, end) {
		return nil, errors.New("invalid Vorbis loop")
	}
	b := make([]byte, VorbisHeaderSize+len(data))
	copy(b, "OGG1")
	for i, n := range [...]int{f.Rate, f.Channels, start, end, frames} {
		binary.LittleEndian.PutUint32(b[4+i*4:], uint32(n))
	}
	copy(b[VorbisHeaderSize:], data)
	return b, nil
}

// DecodeVorbis checks the envelope, page checksums and stream headers.
// The returned data aliases b, which must remain immutable during playback.
// Audio packets are decoded by the streaming worker.
func DecodeVorbis(b []byte) (*Vorbis, error) {
	if len(b) < VorbisHeaderSize || string(b[:4]) != "OGG1" {
		return nil, errors.New("invalid Vorbis blob header")
	}
	field := func(i int) int { return int(binary.LittleEndian.Uint32(b[i:])) }
	v := &Vorbis{Format: Format{Rate: field(4), Channels: field(8)}, LoopStart: field(12), LoopEnd: field(16), Frames: field(20), Data: b[VorbisHeaderSize:len(b):len(b)]}
	if !validPCM(v.Format, v.Frames, v.LoopStart, v.LoopEnd) {
		return nil, errors.New("invalid Vorbis layout or loop")
	}
	f, frames, err := inspectVorbis(v.Data)
	if err != nil {
		return nil, err
	}
	if f != v.Format || frames != v.Frames {
		return nil, errors.New("Vorbis blob does not match stream")
	}
	return v, nil
}

func inspectVorbis(data []byte) (Format, int, error) {
	r := bytes.NewReader(data)
	buf := make([]byte, OggPageSize)
	var sequence OggSequence
	var scan vorbisScan
	for r.Len() > 0 {
		page, err := ReadOggPage(r, buf)
		if err != nil {
			return Format{}, 0, fmt.Errorf("invalid Ogg stream: %w", err)
		}
		if err = sequence.Accept(page); err != nil {
			return Format{}, 0, err
		}
		if err = scan.accept(page); err != nil {
			return Format{}, 0, err
		}
		if sequence.Ended() {
			if r.Len() != 0 || page.Granule <= 0 || page.Granule > math.MaxInt32 {
				return Format{}, 0, errors.New("invalid Vorbis stream end")
			}
			return scan.format, int(page.Granule), nil
		}
	}
	return Format{}, 0, errors.New("missing final Ogg page")
}

// Only the comment and setup packets may need reassembly. For audio,
// validate the packet type and lengths, and that each page stands where the
// frames of its packets put it: a stream decoder ends at any other page.
type vorbisScan struct {
	format     Format
	first      [30]byte // the identification
	header     []byte
	headers    int
	size       int
	frames     VorbisFrames
	add        int64 // frames of the packet being read
	before, at int64 // the position around the last whole packet
	placed     bool  // a page has given a position
}

func (s *vorbisScan) accept(page OggPage) error {
	// A page on which no packet ends has no position. OggSequence checks that.
	if s.headers < 3 && page.Granule != 0 && slices.ContainsFunc(page.Lacing, func(n byte) bool { return n < 255 }) {
		return errors.New("invalid Vorbis header granule")
	}
	if s.headers == 0 {
		if len(page.Lacing) != 1 || page.Lacing[0] != 30 {
			return errors.New("expected one Vorbis identification packet")
		}
		f, err := VorbisFormat(page.Data)
		if err != nil {
			return err
		}
		s.format, s.headers = f, 1
		copy(s.first[:], page.Data)
		return nil
	}
	data := page.Data
	whole := false // an audio packet ends on this page
	for i, n := range page.Lacing {
		part := data[:int(n)]
		data = data[int(n):]
		if s.size+len(part) > MaxVorbisPacket {
			return errors.New("Vorbis packet too large")
		}
		if s.headers < 3 {
			s.header = append(s.header, part...)
		} else if s.size == 0 {
			var err error
			if s.add, err = s.frames.Next(part); err != nil {
				return err
			}
		}
		s.size += len(part)
		if n == 255 {
			continue
		}
		s.size = 0
		switch s.headers {
		case 1:
			if err := ValidateVorbisComment(s.header); err != nil {
				return err
			}
			s.header = s.header[:0]
			s.headers++
		case 2:
			if i != len(page.Lacing)-1 {
				return errors.New("Vorbis setup must end its page")
			}
			var err error
			if s.frames, err = NewVorbisFrames(s.first[:], s.header); err != nil {
				return err
			}
			s.header = nil
			s.headers++
		default:
			s.before, s.at = s.at, s.at+s.add
			whole = true
		}
	}
	if !whole {
		return nil
	}
	switch {
	case page.Flags&4 != 0:
		// The last packet can hold padding beyond the end.
		if page.Granule < s.before || page.Granule > s.at {
			return errors.New("impossible Vorbis frame count")
		}
	case !s.placed && page.Granule < s.at:
		// The first frames of a stream cut out of a longer one do not play.
		s.at = page.Granule
	case page.Granule != s.at:
		return errors.New("inconsistent Vorbis page granule")
	}
	s.placed = true
	return nil
}
