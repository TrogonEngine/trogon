package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/contracts/assets"
	a "github.com/trogonengine/trogon/contracts/audio"
	"github.com/trogonengine/trogon/plugins/assets/bake"
	"github.com/trogonengine/trogon/plugins/audio"
)

// Exercise the default importer, .meta frame offsets, cache, decoder,
// prebuffer and mixer together. Compare unaligned seams against a single
// linear decode so an extra or missing sample on either channel fails.
func TestLoopPointsVorbis(t *testing.T) {
	data, err := os.ReadFile("../../contracts/audio/testdata/tone.ogg")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	const meta = `{"schema_version":1,"guid":"0b5c3f6e-8a7d-4c1b-9e2f-3a4b5c6d7e8f","importer":"ogg","settings":{"loop_start":483,"loop_end":11761}}`
	for file, contents := range map[string][]byte{"music.ogg": data, "music.ogg.meta": []byte(meta)} {
		if err := os.WriteFile(filepath.Join(root, file), contents, 0600); err != nil {
			t.Fatal(err)
		}
	}
	b, err := bake.Open(bake.Config{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	g, ok := b.GUIDOf("music.ogg")
	if !ok {
		t.Fatal("missing music asset")
	}
	raw, err := b.Open(t.Context(), g)
	if err != nil {
		t.Fatal(err)
	}
	id, item, err := assets.Decode(raw, assets.DefaultLimits())
	if err != nil || id != g {
		t.Fatal(id, err)
	}
	blob := item.(*assets.Blob).Data
	v, err := a.DecodeVorbis(blob)
	if err != nil {
		t.Fatal(err)
	}
	const start, end = 483, 11761
	if v.LoopStart != start || v.LoopEnd != end || v.Frames != 12000 || v.Channels != 2 || v.Rate != 48000 || !bytes.Equal(v.Data, data) {
		t.Fatal("compressed audio or loop bounds changed during bake")
	}

	// Independent of loop and mixer cursors, and with a different read size.
	f, read, err := audio.NewVorbisDecoder(t.Context(), bytes.NewReader(data), 0, 0)
	if err != nil || f != v.Format {
		t.Fatal(f, err)
	}
	var linear []float32
	var buf [502]float32
	for {
		n, err := read(t.Context(), buf[:])
		linear = append(linear, buf[:n]...)
		if err == io.EOF {
			break
		}
		if err != nil || n == 0 || len(linear) > v.Channels*v.Frames {
			t.Fatal(n, err)
		}
	}
	if len(linear) != v.Channels*v.Frames {
		t.Fatal("wrong linear decode length", len(linear))
	}
	if _, _, err := audio.OpenVorbis(t.Context(), blob[:len(blob)-1]); err == nil {
		t.Fatal("accepted a truncated asset")
	}
	stream, run, err := audio.OpenVorbis(t.Context(), blob)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- run(ctx) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error("producer", err)
		}
	}()
	<-stream.Ready()
	m := audio.New(f, 1)
	if !m.Submit(a.Command{Kind: a.Play, ID: 1, Sound: a.Sound{Bus: a.Music, Clip: &a.Clip{Stream: stream}, Gain: 1}}) {
		t.Fatal("play")
	}
	var block [254]float32
	var power float64
	for n := range 720 {
		m.Render(block[:])
		for j := range len(block) / 2 {
			frame := 127*n + j
			if frame < 300 {
				continue
			} // skip the initial attack
			src := frame
			if src >= end {
				src = start + (src-start)%(end-start)
			}
			for ch := range 2 {
				got, want := block[2*j+ch], linear[2*src+ch]
				if got != want {
					t.Fatalf("frame %d channel %d source %d got %.9f want %.9f", frame, ch, src, got, want)
				}
				power += float64(got * got)
			}
		}
	}
	if power < 1 || m.Dropped() != 0 || stream.Starvations() != 0 {
		t.Fatal(power, m.Dropped(), stream.Starvations())
	}
}

func TestVorbisLoudnessReport(t *testing.T) {
	const path = "../../plugins/audio/testdata/mono.ogg"
	var out bytes.Buffer
	if err := run([]string{"-bus", "music", "-target-lufs", "-22", path}, &out); err != nil {
		t.Fatal(err, out.String())
	}
	var row struct {
		Level float64 `json:"integrated_lufs"`
	}
	// Reference from ffmpeg -af ebur128=metadata=1,ametadata=print:key=lavfi.r128.I.
	if err := json.Unmarshal(out.Bytes(), &row); err != nil || math.Abs(row.Level+21.730) > .1 {
		t.Fatal(out.String(), err)
	}
	if err := run([]string{"-bus", "music", "-target-lufs", "-16", path}, io.Discard); err == nil {
		t.Fatal("out of tolerance")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := measureVorbis(io.MultiReader(bytes.NewReader(raw), bytes.NewReader(raw))); err == nil {
		t.Fatal("chained Ogg")
	}
	if _, err := measureVorbis(bytes.NewReader([]byte("OggS"))); err == nil {
		t.Fatal("truncated Ogg")
	}
}
