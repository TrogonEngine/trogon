package main

import (
	"bytes"
	"encoding/json"
	"io"
	"math"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/audio/audioscan"
)

func TestScan(t *testing.T) {
	wav := loudnessFixtures(t)[0] // a second of 997 Hz
	var out bytes.Buffer
	if err := run([]string{"scan", "-buckets", "4", wav, "testdata/mono.ogg"}, &out); err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(&out)
	for _, path := range []string{wav, "testdata/mono.ogg"} {
		var row struct {
			Path string
			Clip audioscan.Facts
		}
		if err := dec.Decode(&row); err != nil {
			t.Fatal(err)
		}
		if row.Path != path || row.Clip.LUFS == nil || len(row.Clip.Timeline) > 4 {
			t.Errorf("%+v", row)
		}
		if path == wav && (math.Abs(row.Clip.ToneHz-997) > 5 || row.Clip.Seconds != 1) {
			t.Errorf("%+v", row.Clip)
		}
	}
	for _, bad := range [][]string{{"scan"}, {"scan", "none.wav"}, {"scan", "main.go"}, {"scan", "-buckets", "-1", wav}} {
		if err := run(bad, io.Discard); err == nil {
			t.Errorf("%v was accepted", bad)
		}
	}
}
