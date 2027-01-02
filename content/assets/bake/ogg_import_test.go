package bake

import (
	"bytes"
	"errors"
	"os"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

func TestOggImporter(t *testing.T) {
	src, err := os.ReadFile("testdata/tone.ogg")
	if err != nil {
		t.Fatal(err)
	}
	importer := OggImporter{}
	if importer.Name() != "ogg" || importer.Version() != 1 || importer.Extensions()[0] != ".ogg" {
		t.Fatal("unexpected Ogg importer identity")
	}
	run := func(source []byte, settings string, limit int64) ([]byte, error) {
		t.Helper()
		lim := assets.DefaultLimits()
		lim.MaxFileBytes = limit
		in := NewImportContext("music.ogg", assets.GUID{}, source, []byte(settings), lim, nil)
		err := importer.Import(t.Context(), in)
		if err != nil {
			if len(in.Outputs()) != 0 {
				t.Fatalf("accepted %q at limit %d", settings, limit)
			}
			return nil, err
		}
		if len(in.Outputs()) != 1 {
			t.Fatal("expected one output")
		}
		return in.Outputs()[0].Data, nil
	}
	const loop = `{"loop_start":11999,"loop_end":12000}`
	baked, err := run(src, loop, 65536)
	if err != nil {
		t.Fatal(err)
	}
	size := int64(len(baked))
	again, err := run(src, loop, size)
	if err != nil || !bytes.Equal(baked, again) {
		t.Fatal("non-deterministic Ogg bake", err)
	}
	once, err := run(src, "", size)
	if err != nil || bytes.Equal(baked, once) {
		t.Fatal("ignored loop metadata", err)
	}
	_, a, err := assets.Decode(baked, assets.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	v, err := audio.DecodeVorbis(a.(*assets.Blob).Data)
	if err != nil || v.LoopStart != 11999 || v.LoopEnd != 12000 || !bytes.Equal(src, v.Data) {
		t.Fatal("invalid baked audio", err)
	}
	for _, limit := range []int64{size - 1, int64(len(src)) - 1} {
		if _, err := run(src, loop, limit); !errors.Is(err, assets.ErrLimit) {
			t.Fatal(limit, err)
		}
	}
	if _, err := run(src[:len(src)-1], loop, size); err == nil {
		t.Fatal("truncated source")
	}
	for _, bad := range []string{`{"loop_start":-1,"loop_end":30}`, `{"loop_start":20}`, `{"loop_end":12001}`, `{"loop_start":2,"loop_end":2}`, `{"loop_end":2.5}`, `{"loop_ends":20}`} {
		if _, err := run(src, bad, size); err == nil {
			t.Fatal("accepted invalid settings", bad)
		}
	}
}
