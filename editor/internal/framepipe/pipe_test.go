package framepipe

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"io"
	"testing"

	"github.com/trogonengine/trogon/core"
)

func TestFrameBounds(t *testing.T) {
	for _, h := range []header{{0, 1, 1, 1, 0}, {frameMagic, 2, 1, 1, 0}, {frameMagic, 1, 0, 1, 0}, {frameMagic, 1, 4096, 4096, 0}, {frameMagic, 1, 1, 1, MaxEvents + 1}} {
		var buf bytes.Buffer
		if err := binary.Write(&buf, binary.LittleEndian, h); err != nil {
			t.Fatal(err)
		}
		err := Serve(&buf, io.Discard, func(*image.RGBA, []core.InputEvent, int) error { t.Fatal("drew malformed input"); return nil })
		if !errors.Is(err, ErrFrame) {
			t.Fatal(h, err)
		}
	}
	var data bytes.Buffer
	binary.Write(&data, binary.LittleEndian, header{frameMagic, 1, 4, 1, 0})
	if _, _, err := Request(io.Discard, &data, 1, image.Pt(1, 1), nil, nil, Command{}); !errors.Is(err, ErrFrame) {
		t.Fatal(err)
	}
	binary.Write(&data, binary.LittleEndian, header{frameMagic, 1, 1, 1, 0})
	data.WriteByte(1)
	if _, _, err := Request(io.Discard, &data, 1, image.Pt(1, 1), nil, nil, Command{}); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
}
