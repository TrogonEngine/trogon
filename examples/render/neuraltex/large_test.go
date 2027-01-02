package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// A large cutout holds many blocks with exact texels, and its file is longer
// than one of the same size with a fixed rate.
func TestExtractLargeVariable(t *testing.T) {
	const side, header = 8192, 532
	blocks := 0
	for l := range gfx.MipCount(side, side) {
		w, h := gfx.MipSize(side, side, l)
		blocks += int((w+3)/4) * int((h+3)/4)
	}
	// Every third block has 64 bytes of texels, the others 4 of their mean.
	record := func(i int) (mode uint32, bytes int) {
		if i%3 == 0 {
			return 2, 64
		}
		return 0, 4
	}
	at := header + 4*blocks
	size := at
	for i := range blocks {
		_, n := record(i)
		size += n
	}
	data := make([]byte, size)
	copy(data, "TNTC")
	binary.LittleEndian.PutUint32(data[4:], side)
	binary.LittleEndian.PutUint32(data[8:], side)
	data[16], data[17], data[18] = byte(gfx.MipCount(side, side)), 1, 16
	for i := range blocks {
		mode, n := record(i)
		binary.LittleEndian.PutUint32(data[header+4*i:], uint32(at/4)|mode<<30)
		at += n
	}
	if len(data) <= 1<<27 {
		t.Fatalf("the payload has only %d bytes", len(data))
	}
	out := filepath.Join(t.TempDir(), "mip.png")
	if err := extract(bytes.NewReader(data), out, 8); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(out); err != nil {
		t.Fatal(err)
	}
}

func TestPayloadLimit(t *testing.T) {
	if data, err := readPayload(strings.NewReader("1234"), 4); err != nil || len(data) != 4 {
		t.Fatal(len(data), err)
	}
	if _, err := readPayload(strings.NewReader("12345"), 4); err == nil || !strings.Contains(err.Error(), "exceeds 4 bytes") {
		t.Fatal("a cut payload is not reported:", err)
	}
}
