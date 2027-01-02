package arch_test

import (
	"testing"
	"testing/fstest"

	"github.com/trogonengine/trogon"
	"github.com/trogonengine/trogon/audio/mixer"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/perf"
	"github.com/trogonengine/trogon/foundation/diagnostics"
	"github.com/trogonengine/trogon/graphics/effects"
	"github.com/trogonengine/trogon/presentation/text"
	"github.com/trogonengine/trogon/presentation/text/shape"
)

// Check the actual versions selected by Go together in one headless host.
func TestPluginSet(t *testing.T) {
	app := trogon.NewSimulation(diagnostics.NewPlugin(diagnostics.Config{}))
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	})
	if !app.HasCapability(perf.CapStats) {
		t.Fatal("diagnostic counters unavailable")
	}
	packet := gfx.FramePacket{}
	emitter := effects.Emitter{ID: 17, Count: 2, Lifetime: 60}
	emitter.Append(&packet, 42, 0)
	if len(packet.Billboards) != 2 || packet.Billboards[0].Emitter != emitter.ID {
		t.Fatal("effects did not populate the frame packet")
	}
	buf := []float32{1, -1, 1, -1}
	mixer.New(audio.Format{Rate: 48000, Channels: 2}, 4).Render(buf)
	for _, x := range buf {
		if x != 0 {
			t.Fatal("idle mixer must clear the device buffer")
		}
	}
	files := fstest.MapFS{"en.json": {Data: []byte(`{"ready":"Ready"}`)}, "ar.json": {Data: []byte(`{"ready":"جاهز"}`)}}
	c, err := text.Load(files, "ar", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	label := c.Format("ready", 1, nil)
	if line := shape.Layout(label, 16, false); label != "جاهز" || !line.RTL() || line.Width() <= 0 {
		t.Fatalf("invalid shaped label %q", label)
	}
}
