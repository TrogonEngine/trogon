package audio

import (
	"encoding/binary"
	"errors"
	"io"
)

const (
	oggHeader = 27
	// OggPageSize is the largest page, including header and lacing table.
	OggPageSize = oggHeader + 255 + 255*255
	// MaxVorbisPacket bounds packet reassembly across continued pages.
	MaxVorbisPacket = 1 << 20
)

// OggPage describes one checksum-verified page. Lacing and Data borrow the
// caller's storage until it is reused. A lacing value below 255 ends a packet.
type OggPage struct {
	Serial, Sequence uint32
	Granule          int64
	Flags            byte
	Lacing, Data     []byte
}

// ReadOggPage reads exactly one page into buf (at least OggPageSize bytes).
// Only an EOF at a page boundary returns io.EOF.
func ReadOggPage(r io.Reader, buf []byte) (OggPage, error) {
	if len(buf) < OggPageSize {
		return OggPage{}, io.ErrShortBuffer
	}
	if _, err := io.ReadFull(r, buf[:oggHeader]); err != nil {
		return OggPage{}, err
	}
	if string(buf[:4]) != "OggS" || buf[4] != 0 || buf[5]&^7 != 0 {
		return OggPage{}, errors.New("invalid Ogg header")
	}
	offset := oggHeader + int(buf[26])
	lacing := buf[oggHeader:offset:offset]
	if err := readPageBody(r, lacing); err != nil {
		return OggPage{}, err
	}
	end := offset
	for _, n := range lacing {
		end += int(n)
	}
	data := buf[offset:end:end]
	if err := readPageBody(r, data); err != nil {
		return OggPage{}, err
	}
	le := binary.LittleEndian
	if le.Uint32(buf[22:]) != oggChecksum(buf[:end]) {
		return OggPage{}, errors.New("Ogg page checksum mismatch")
	}
	return OggPage{Flags: buf[5], Granule: int64(le.Uint64(buf[6:])), Serial: le.Uint32(buf[14:]), Sequence: le.Uint32(buf[18:]), Lacing: lacing, Data: data}, nil
}

func readPageBody(r io.Reader, b []byte) error {
	_, err := io.ReadFull(r, b)
	if errors.Is(err, io.EOF) {
		return io.ErrUnexpectedEOF
	}
	return err
}

// Ogg uses the non-reflected CRC-32 polynomial with zero initial and final
// XOR. The stored checksum is treated as zero without changing the page.
var oggTable = func() (table [256]uint32) {
	for i := range table {
		n := uint32(i) << 24
		for range 8 {
			top := n >> 31
			n = n<<1 ^ top*0x04c11db7
		}
		table[i] = n
	}
	return table
}()

func oggChecksum(page []byte) uint32 {
	var value uint32
	for i, c := range page {
		if i >= 22 && i < 26 {
			c = 0
		}
		value = value<<8 ^ oggTable[byte(value>>24)^c]
	}
	return value
}

// OggSequence tracks a single logical Vorbis stream. Its zero value starts
// at the first page. Copy it at a page boundary to save a seek checkpoint.
type OggSequence struct {
	serial, next              uint32
	granule                   int64
	started, continued, ended bool
}

// Accept checks stream identity, page order, continuation and granules.
// Pass pages returned by ReadOggPage, in order. Chaining is unsupported.
func (s *OggSequence) Accept(p OggPage) error {
	if s.ended || len(p.Lacing) == 0 || p.Sequence != s.next || (p.Flags&2 != 0) == s.started ||
		(s.started && p.Serial != s.serial) || (p.Flags&1 != 0) != s.continued {
		return errors.New("invalid Ogg page sequence")
	}
	continued := p.Lacing[len(p.Lacing)-1] == 255
	ended := p.Flags&4 != 0
	complete := false
	for _, n := range p.Lacing {
		if n < 255 {
			complete = true
			break
		}
	}
	if (ended && continued) || (complete && p.Granule < s.granule) ||
		(!complete && p.Granule != -1 && p.Granule != 0) {
		return errors.New("invalid Ogg continuation or granule")
	}
	if complete {
		s.granule = p.Granule
	}
	s.serial, s.next = p.Serial, p.Sequence+1
	s.started, s.continued, s.ended = true, continued, ended
	return nil
}

// Ended reports whether the final page has arrived. EOF before it is invalid.
func (s OggSequence) Ended() bool { return s.ended }
