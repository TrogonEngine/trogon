package main

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	audio "github.com/trogonengine/trogon/audio/mixer"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	a "github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

// Exercise the real sidecar and cache, including the stereo frame offsets.
// The final frame is outside the loop and must never reach either channel.
func TestLoopPoints(t *testing.T) {
	root := t.TempDir()
	wav := make([]byte, 44+4*6)
	copy(wav, "RIFF")
	copy(wav[8:], "WAVEfmt ")
	copy(wav[36:], "data")
	le := binary.LittleEndian
	for pos, value := range map[int]uint32{4: 60, 16: 16, 20: 0x20001, 24: 48000, 28: 192000, 32: 0x100004, 40: 24} {
		le.PutUint32(wav[pos:], value)
	}
	for i := range 6 {
		x := int16(1024 * (i + 1))
		le.PutUint16(wav[44+4*i:], uint16(x))
		le.PutUint16(wav[46+4*i:], uint16(-x))
	}
	path := filepath.Join(root, "pump.wav")
	if err := os.WriteFile(path, wav, 0600); err != nil {
		t.Fatal(err)
	}
	const meta = `{"schema_version":1,"guid":"0b5c3f6e-8a7d-4c1b-9e2f-3a4b5c6d7e8f","importer":"wav","settings":{"loop_start":2,"loop_end":5}}`
	if err := os.WriteFile(path+".meta", []byte(meta), 0600); err != nil {
		t.Fatal(err)
	}
	b, err := bake.Open(bake.Config{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	g, ok := b.GUIDOf("pump.wav")
	if !ok {
		t.Fatal("missing WAV")
	}
	raw, err := b.Open(t.Context(), g)
	if err != nil {
		t.Fatal(err)
	}
	id, asset, err := assets.Decode(raw, assets.DefaultLimits())
	if err != nil || id != g {
		t.Fatal(id, err)
	}
	clip, err := a.DecodePCM(asset.(*assets.Blob).Data)
	if err != nil {
		t.Fatal(err)
	}
	if clip.LoopStart != 2 || clip.LoopEnd != 5 || clip.Channels != 2 || clip.Rate != 48000 {
		t.Fatal(clip)
	}
	m := audio.New(clip.Format, 1)
	if !m.Submit(a.Command{ID: 1, Kind: a.Play, Sound: a.Sound{Clip: clip, Bus: a.SFX, Gain: 1}}) {
		t.Fatal("play")
	}
	var block [254]float32
	for n := range 32 {
		m.Render(block[:])
		for j := range len(block) / 2 {
			frame := 127*n + j
			if frame < 300 {
				continue
			} // initial attack
			want := float32(3+(frame-2)%3) / 32
			if block[2*j] != want || block[2*j+1] != -want {
				t.Fatalf("frame %d got %v want ±%v", frame, block[2*j:2*j+2], want)
			}
		}
	}
}
