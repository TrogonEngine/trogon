package audio

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
)

// The test signal was generated with FFmpeg, with a 440 Hz left channel
// and a 660 Hz right channel, independent of any game content.
// ffmpeg -f lavfi -i 'aevalsrc=0.125*sin(2*PI*440*t)|0.125*sin(2*PI*660*t):s=48000:d=0.25' -map_metadata -1 -flags:a +bitexact -fflags +bitexact -c:a libvorbis -q:a 3 testdata/tone.ogg
func vorbisTone(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/tone.ogg")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestVorbis(t *testing.T) {
	src := vorbisTone(t)
	b, err := EncodeVorbis(src, 480, 11760)
	if err != nil {
		t.Fatal(err)
	}
	v, err := DecodeVorbis(b)
	if err != nil {
		t.Fatal(err)
	}
	if v.Rate != 48000 || v.Channels != 2 || v.Frames != 12000 || v.LoopStart != 480 || v.LoopEnd != 11760 ||
		!bytes.Equal(src, v.Data) || &b[VorbisHeaderSize] != &v.Data[0] {
		t.Fatal("incorrect Vorbis metadata or payload")
	}
}

func TestVorbisEnvelope(t *testing.T) {
	src := vorbisTone(t)
	b, err := EncodeVorbis(src, 0, 12000)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i <= VorbisHeaderSize; i++ {
		if _, err := DecodeVorbis(b[:i]); err == nil {
			t.Fatal("short header", i)
		}
	}
	for _, offset := range []int{0, 4, 8, 12, 16, 20} {
		bad := bytes.Clone(b)
		binary.LittleEndian.PutUint32(bad[offset:], 0xffffffff)
		if _, err := DecodeVorbis(bad); err == nil {
			t.Fatal("invalid header field", offset)
		}
	}
	for _, offset := range []int{4, 20, len(b) - 1} {
		bad := bytes.Clone(b)
		bad[offset] ^= 1
		if _, err := DecodeVorbis(bad); err == nil {
			t.Fatal("mismatched stream", offset)
		}
	}
}

// Recompute the CRC so mutations exercise stream checks beyond the checksum.
func testOggPage(sequence uint32, flags byte, granule int64, lacing, data []byte) []byte {
	page := make([]byte, 27)
	copy(page, "OggS")
	page[5], page[26] = flags, byte(len(lacing))
	binary.LittleEndian.PutUint64(page[6:], uint64(granule))
	binary.LittleEndian.PutUint32(page[18:], sequence)
	page = append(page, lacing...)
	page = append(page, data...)
	binary.LittleEndian.PutUint32(page[22:], oggChecksum(page))
	return page
}

func TestOggPage(t *testing.T) {
	src := vorbisTone(t)
	buf := make([]byte, OggPageSize)
	if _, err := ReadOggPage(bytes.NewReader(src), buf[:1]); !errors.Is(err, io.ErrShortBuffer) {
		t.Fatal(err)
	}
	r := bytes.NewReader(src)
	var seq OggSequence
	for i := 0; i < 3; i++ {
		pageBytes := src[len(src)-r.Len():]
		page, err := ReadOggPage(r, buf)
		if err != nil || page.Sequence != uint32(i) {
			t.Fatal(i, err)
		}
		if err := seq.Accept(page); err != nil || seq.Ended() != (i == 2) {
			t.Fatal(i, err)
		}
		for cut := 1; cut < len(pageBytes)-r.Len(); cut++ {
			if _, err := ReadOggPage(bytes.NewReader(pageBytes[:cut]), buf); !errors.Is(err, io.ErrUnexpectedEOF) {
				t.Fatal("truncation", i, cut, err)
			}
		}
	}
	if _, err := ReadOggPage(r, buf); !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
	if _, err := EncodeVorbis(append(bytes.Clone(src), src...), 0, 0); err == nil {
		t.Fatal("chained streams")
	}
}

func TestOggMutations(t *testing.T) {
	src := vorbisTone(t)
	r := bytes.NewReader(src)
	var pages [3]OggPage
	for i := range pages {
		p, err := ReadOggPage(r, make([]byte, OggPageSize))
		if err != nil {
			t.Fatal(err)
		}
		pages[i] = p
	}
	header, setup, sound := pages[0], pages[1], pages[2]
	for name, change := range map[string]func([]byte, []byte, []byte){
		"Opus":     func(h, _, _ []byte) { copy(h, "OpusHead") },
		"channels": func(h, _, _ []byte) { h[11] = 3 },
		"rate":     func(h, _, _ []byte) { clear(h[12:16]) },
		"version":  func(h, _, _ []byte) { h[7] = 1 },
		"blocks":   func(h, _, _ []byte) { h[28] = 0x68 },
		"framing":  func(h, _, _ []byte) { h[29] = 0 },
		"comment":  func(_, s, _ []byte) { binary.LittleEndian.PutUint32(s[7:], 0xffffffff) },
		"comment count": func(_, s, _ []byte) {
			binary.LittleEndian.PutUint32(s[11+int(binary.LittleEndian.Uint32(s[7:])):], 0xffffffff)
		},
		"setup": func(_, s, _ []byte) { s[int(setup.Lacing[0])+8] ^= 1 },
		"audio": func(_, _, p []byte) { p[0] |= 1 },
	} {
		h, s, p := bytes.Clone(header.Data), bytes.Clone(setup.Data), bytes.Clone(sound.Data)
		change(h, s, p)
		bad := testOggPage(0, 2, 0, header.Lacing, h)
		bad = append(bad, testOggPage(1, 0, 0, setup.Lacing, s)...)
		bad = append(bad, testOggPage(2, 4, 12000, sound.Lacing, p)...)
		if _, err := EncodeVorbis(bad, 0, 0); err == nil {
			t.Fatal(name)
		}
	}
	prefix := src[:len(src)-27-len(sound.Lacing)-len(sound.Data)]
	for _, tail := range []struct {
		seq   uint32
		flags byte
		end   int64
	}{
		{3, 4, 12000}, {2, 0, 12000}, {2, 5, 12000}, {2, 6, 12000}, {2, 12, 12000}, {2, 4, -1}, {2, 4, 1 << 32}, {2, 4, 0}, {2, 4, 30000},
	} {
		bad := append(bytes.Clone(prefix), testOggPage(tail.seq, tail.flags, tail.end, sound.Lacing, sound.Data)...)
		if _, err := EncodeVorbis(bad, 0, 0); err == nil {
			t.Fatal(tail)
		}
	}
	// Move the setup continuation to its own page. The compressed stream
	// is still valid, even when the packet does not fit on its first page.
	split := int(setup.Lacing[0]) + 255
	multi := append(bytes.Clone(src[:58]), testOggPage(1, 0, 0, setup.Lacing[:2], setup.Data[:split])...)
	multi = append(multi, testOggPage(2, 1, 0, setup.Lacing[2:], setup.Data[split:])...)
	multi = append(multi, testOggPage(3, 4, 12000, sound.Lacing, sound.Data)...)
	if _, err := EncodeVorbis(multi, 0, 0); err != nil {
		t.Fatal(err)
	}
	// Pages full of 255-byte segments can otherwise grow one packet forever.
	large := bytes.Clone(prefix)
	for i := range 17 {
		flag := byte(1)
		if i == 0 {
			flag = 0
		}
		large = append(large, testOggPage(uint32(i+2), flag, -1, bytes.Repeat([]byte{255}, 255), make([]byte, 255*255))...)
	}
	if _, err := EncodeVorbis(large, 0, 0); err == nil || !strings.Contains(err.Error(), "packet too large") {
		t.Fatal(err)
	}
}

func TestOggSequence(t *testing.T) {
	var s OggSequence
	p := OggPage{Serial: 7, Flags: 2, Lacing: []byte{30}}
	if err := s.Accept(p); err != nil {
		t.Fatal(err)
	}
	checkpoint := s
	p.Flags, p.Sequence, p.Granule = 0, 1, 100
	if err := s.Accept(p); err != nil {
		t.Fatal(err)
	}
	p.Sequence = 2
	for _, change := range []func(*OggPage){
		func(b *OggPage) { b.Serial++ },
		func(b *OggPage) { b.Granule-- },
		func(b *OggPage) { b.Flags = 1 },
		func(b *OggPage) { b.Flags = 4; b.Lacing = []byte{255} },
	} {
		bad := p
		change(&bad)
		before := s
		if err := s.Accept(bad); err == nil || s != before {
			t.Fatal("accepted invalid page or modified checkpoint", bad)
		}
	}
	p.Sequence, p.Flags = 1, 4
	if err := checkpoint.Accept(p); err != nil || !checkpoint.Ended() || s.Ended() {
		t.Fatal(err)
	}
}
