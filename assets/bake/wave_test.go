package bake

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/trogonengine/trogon/core/contracts/assets"
)

func stereoWAV() []byte {
	// Extended stereo PCM, an odd-sized unknown chunk with pad and two frames.
	b := make([]byte, 90)
	copy(b, "RIFF")
	copy(b[8:], "WAVEfmt ")
	copy(b[60:], "JUNK")
	copy(b[70:], "data")
	le := binary.LittleEndian
	for offset, v := range map[int]uint32{4: 82, 16: 40, 20: 0x2fffe, 24: 44100, 28: 44100 * 6, 32: 0x180006, 36: 0x180016, 40: 3, 44: 1, 48: 0x100000, 52: 0xaa000080, 56: 0x719b3800, 64: 1, 74: 12} {
		le.PutUint32(b[offset:], v)
	}
	b[80], b[83] = 128, 64
	return b
}

func TestDecodeWAV(t *testing.T) {
	b := stereoWAV()
	c, err := DecodeWAV(b, 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	if c.Channels != 2 || c.Rate != 44100 || c.PCM[0] != -1 || c.PCM[1] != .5 || c.LoopStart != 1 || c.LoopEnd != 2 {
		t.Fatal(c)
	}
	if _, err := DecodeWAV(b, 1, 3); err == nil {
		t.Fatal("past last frame")
	}
	for i := range b {
		if _, err := DecodeWAV(b[:i], 0, 0); err == nil {
			t.Fatal("accepted truncated data", i)
		}
	}
	b[64] = 255
	if _, err := DecodeWAV(b, 0, 0); err == nil {
		t.Fatal("invalid chunk size")
	}
}

func TestWAVImporter(t *testing.T) {
	run := func(settings string, limit int64, valid bool) []byte {
		t.Helper()
		lim := assets.DefaultLimits()
		lim.MaxFileBytes = limit
		in := NewImportContext("pump.wav", assets.GUID{}, stereoWAV(), []byte(settings), lim, nil)
		err := (WAVImporter{}).Import(t.Context(), in)
		if !valid {
			if err == nil || len(in.Outputs()) != 0 {
				t.Fatalf("settings %q limit %d accepted", settings, limit)
			}
			return nil
		}
		if err != nil || len(in.Outputs()) != 1 {
			t.Fatal(err)
		}
		return in.Outputs()[0].Data
	}
	const settings = `{"loop_start":1,"loop_end":2}`
	data := run(settings, 1024, true)
	if !bytes.Equal(data, run(settings, int64(len(data)), true)) || bytes.Equal(data, run("", 1024, true)) {
		t.Fatal("unexpected PCM bake bytes")
	}
	run(settings, int64(len(data))-1, false)
	run(settings, 12, false)
	run(`{"loop_start":1}`, 1024, false)
	run(`{"loop_end":3}`, 1024, false)
	run(`{"loop_endd":2}`, 1024, false)
}
