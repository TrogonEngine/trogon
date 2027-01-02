//go:build agentapi

package headless

import (
	"context"
	"os"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/audio/audioscan"
	"github.com/trogonengine/trogon/testing/playtest"
)

// Every host measures files; only a project with a runner can be listened to.
func TestAgentAudioOption(t *testing.T) {
	data, err := os.ReadFile("../../audio/mixer/testdata/tone.ogg")
	if err != nil {
		t.Fatal(err)
	}
	a := sound(Options{ScenarioDir: "d"})
	if a.Listen != nil {
		t.Error("a listener without a runner")
	}
	if c, err := a.Decode(t.Context(), data); err != nil || c.Rate != 48000 || len(c.PCM) == 0 {
		t.Errorf("%+v, %v", c, err)
	}
	run := func(context.Context, string, []byte) (playtest.Case, *audioscan.Recording, error) {
		return playtest.Case{}, nil, nil
	}
	if a := sound(Options{ScenarioDir: "d", ListenScenario: run}); a.Dir != "d" || a.Listen == nil {
		t.Errorf("%+v", a)
	}
}
