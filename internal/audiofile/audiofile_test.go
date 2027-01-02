package audiofile

import (
	"os"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/audio/audioscan"
)

func TestDecodeOgg(t *testing.T) {
	data, err := os.ReadFile("../../audio/mixer/testdata/tone.ogg")
	if err != nil {
		t.Fatal(err)
	}
	c, err := Decode(t.Context(), data)
	if err != nil {
		t.Fatal(err)
	}
	f, err := audioscan.ScanClip(c, 60, audioscan.View{})
	if err != nil || f.ToneHz == 0 || f.Peak < -30 {
		t.Errorf("%+v, %v", f, err)
	}
	for _, bad := range [][]byte{nil, []byte("OggS"), []byte("RIFF"), append(append([]byte{}, data...), data...)} {
		if _, err := Decode(t.Context(), bad); err == nil {
			t.Errorf("%d bad bytes were accepted", len(bad))
		}
	}
}
