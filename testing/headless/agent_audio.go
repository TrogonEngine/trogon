//go:build agentapi

package headless

import (
	"github.com/trogonengine/trogon/internal/audiofile"
	"github.com/trogonengine/trogon/tools/agents/agentapi"
)

// sound is the agent host's audio.listen and audio.clip backend. Any host can
// measure files; only a project with ListenScenario can be listened to.
func sound(o Options) *agentapi.Audio {
	return &agentapi.Audio{Dir: o.ScenarioDir, Listen: o.ListenScenario, Decode: audiofile.Decode}
}
