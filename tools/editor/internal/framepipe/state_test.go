package framepipe

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"io"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
)

func TestStateControlBounds(t *testing.T) {
	var input bytes.Buffer
	for _, h := range []header{
		{Magic: captureMagic, Count: maxState + 1},
		{Magic: captureMagic, Sequence: 1},
		{Magic: failedMagic, Count: maxProblem + 1},
		{Magic: frameMagic},
	} {
		input.Reset()
		binary.Write(&input, binary.LittleEndian, h)
		if _, err := Capture(io.Discard, &input); !errors.Is(err, ErrFrame) {
			t.Fatalf("%v: %v", h, err)
		}
	}
	if err := Restore(io.Discard, make([]byte, maxState+1)); !errors.Is(err, ErrFrame) {
		t.Fatal(err)
	}
	for _, headers := range [][]header{
		{{Magic: restoreMagic}},
		{{Magic: openMagic}, {Magic: openMagic}},
		{{Magic: openMagic}, {Magic: captureMagic}},
		{{Magic: openMagic}, {Magic: restoreMagic, Count: maxState + 1}},
		{{Magic: openMagic}, {Magic: restoreMagic}, {Magic: restoreMagic}},
	} {
		input.Reset()
		binary.Write(&input, binary.LittleEndian, headers)
		state := State{
			Capture: func() ([]byte, error) { t.Fatal("capture before first frame"); return nil, nil },
			Restore: func([]byte) error { return nil },
		}
		if err := ServeWithState(&input, io.Discard, nil, &state); !errors.Is(err, ErrFrame) {
			t.Fatalf("%v: %v", headers, err)
		}
	}
}

func TestCaptureDoesNotAdvanceFrames(t *testing.T) {
	var in, out bytes.Buffer
	binary.Write(&in, binary.LittleEndian, header{Magic: openMagic})
	if err := Restore(&in, []byte{51}); err != nil {
		t.Fatal(err)
	}
	for seq := uint32(1); seq <= 2; seq++ {
		binary.Write(&in, binary.LittleEndian, header{Magic: frameMagic, Sequence: seq, Width: 1, Height: 1})
		binary.Write(&in, binary.LittleEndian, Command{})
		binary.Write(&in, binary.LittleEndian, header{Magic: captureMagic})
	}
	var n byte
	state := State{
		Restore: func(b []byte) error { n = b[0]; return nil },
		Capture: func() ([]byte, error) {
			if n == 52 {
				return nil, errors.New("retry")
			}
			return []byte{n}, nil
		},
	}
	draw := func(img *image.RGBA, _ []core.InputEvent, _ int) error { n++; img.Pix[0] = n; return nil }
	if err := ServeWithState(&in, &out, draw, &state); err != nil {
		t.Fatal(err)
	}
	if enabled, err := Open(io.Discard, &out); err != nil || !enabled {
		t.Fatal(enabled, err)
	}
	for seq := uint32(1); seq <= 2; seq++ {
		img, _, err := Request(io.Discard, &out, seq, image.Pt(1, 1), nil, nil, Command{})
		if err != nil || img.Pix[0] != 51+byte(seq) {
			t.Fatal(seq, err)
		}
		data, err := Capture(io.Discard, &out)
		if seq == 1 && (err == nil || err.Error() != "retry") || seq == 2 && (err != nil || !bytes.Equal(data, []byte{53})) {
			t.Fatal(data, err)
		}
	}
}
