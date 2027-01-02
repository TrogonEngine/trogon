package audio

import (
	"bytes"
	"os"
	"testing"
)

func TestVorbisSetupBounds(t *testing.T) {
	data, err := os.ReadFile("testdata/tone.ogg")
	if err != nil {
		t.Fatal(err)
	}
	src := bytes.NewReader(data)
	buf := make([]byte, OggPageSize)
	page, err := ReadOggPage(src, buf)
	if err != nil {
		t.Fatal(err)
	}
	id := bytes.Clone(page.Data)
	if page, err = ReadOggPage(src, buf); err != nil {
		t.Fatal(err)
	}
	setup := page.Data[int(page.Lacing[0]):]
	if _, err := NewVorbisFrames(id, setup); err != nil {
		t.Fatal(err)
	}
	for _, at := range []int{0, 8, 11, 16, len(setup) / 2, len(setup) - 1} {
		if _, err := NewVorbisFrames(id, setup[:at]); err == nil {
			t.Fatalf("accepted %d-byte setup", at)
		}
	}
	for _, field := range []struct {
		at   int
		data []byte
	}{
		{11, []byte{0, 0}}, {13, []byte{0, 0, 0}}, {13, []byte{255, 255, 255}}, {16, []byte{1, 0, 0, 0}},
	} {
		broken := bytes.Clone(setup)
		copy(broken[field.at:], field.data)
		if _, err := NewVorbisFrames(id, broken); err == nil {
			t.Fatal("accepted invalid codebook", field)
		}
	}
}
