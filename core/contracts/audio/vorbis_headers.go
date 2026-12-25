package audio

import (
	"encoding/binary"
	"errors"
)

// VorbisFormat validates a complete Vorbis I identification packet,
// including its packet type and signature.
func VorbisFormat(header []byte) (Format, error) {
	le := binary.LittleEndian
	if len(header) != 30 || string(header[:7]) != "\x01vorbis" || le.Uint32(header[7:]) != 0 || header[29]&1 == 0 {
		return Format{}, errors.New("invalid Vorbis identification")
	}
	f := Format{Rate: int(le.Uint32(header[12:])), Channels: int(header[11])}
	small, large := header[28]&15, header[28]>>4
	if !validPCM(f, 1, 0, 0) || small < 6 || large > 13 || small > large {
		return Format{}, errors.New("unsupported Vorbis format")
	}
	return f, nil
}

// ValidateVorbisComment bounds every length and the number of comments
// before a decoder can allocate strings from the packet.
func ValidateVorbisComment(header []byte) error {
	invalid := errors.New("invalid Vorbis comment")
	if len(header) < 16 || len(header) > MaxVorbisPacket || string(header[:7]) != "\x03vorbis" {
		return invalid
	}
	b := header[7:]
	// First the vendor, followed by a count and that many comments.
	skip := func() bool {
		if len(b) < 4 {
			return false
		}
		n := binary.LittleEndian.Uint32(b)
		if uint64(n) > uint64(len(b)-4) {
			return false
		}
		b = b[4+int(n):]
		return true
	}
	if !skip() || len(b) < 4 {
		return invalid
	}
	count := binary.LittleEndian.Uint32(b)
	b = b[4:]
	for range count {
		if !skip() {
			return invalid
		}
	}
	if len(b) == 0 || b[0]&1 == 0 {
		return invalid
	}
	return nil
}
