//go:build agentapi

package agentapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio/audioscan"
	"github.com/trogonengine/trogon/testing/playtest"
)

// fakeAudio plays half a second of silence with one event for any scenario.
func fakeAudio(t *testing.T) *agentapi.Audio {
	format := audio.Format{Rate: 8000, Channels: 1}
	return &agentapi.Audio{Dir: t.TempDir(),
		Listen: func(_ context.Context, name string, data []byte) (playtest.Case, *audioscan.Recording, error) {
			if strings.Contains(string(data), "host-error") {
				return playtest.Case{}, nil, errors.New("host refused")
			}
			if strings.Contains(string(data), "unstarted") {
				return playtest.Case{Name: name, Failure: "no start"}, nil, nil
			}
			mix, err := audioscan.NewScanner(format, 60, 0)
			if err != nil {
				return playtest.Case{}, nil, err
			}
			if err := mix.Add(make([]float32, 4000)); err != nil {
				return playtest.Case{}, nil, err
			}
			return playtest.Case{Name: name, Tick: 30}, &audioscan.Recording{TickRate: 60, First: 1, Mix: mix, Events: []audioscan.Event{{Tick: 5, Name: "shot"}}}, nil
		},
		Decode: func(_ context.Context, data []byte) (*audio.Clip, error) {
			if string(data) != "sound" {
				return nil, errors.New("not a sound")
			}
			return &audio.Clip{Format: format, PCM: make([]float32, 8000)}, nil
		},
	}
}

func TestAudioListen(t *testing.T) {
	a := fakeAudio(t)
	if err := os.WriteFile(filepath.Join(a.Dir, "ok.json"), []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c := newHarness(t, agentapi.Config{Audio: a}).session("reader", tokenR)
	var out struct {
		Case   playtest.Case     `json:"case"`
		Passed bool              `json:"passed"`
		Audio  *audioscan.Report `json:"audio"`
	}
	c.ok(agent.MethodAudioListen, map[string]any{"name": "ok"}, &out)
	if !out.Passed || out.Case.Name != "ok" || out.Audio.To != 30 || len(out.Audio.EventSounds) != 1 || out.Audio.EventSounds[0].Verdict != audioscan.NoSound {
		t.Errorf("%+v %+v", out, out.Audio)
	}
	out.Audio = nil
	c.ok(agent.MethodAudioListen, map[string]any{"scenario": json.RawMessage(`{"a":1}`), "from": 10, "buckets": 2}, &out)
	if out.Case.Name != "inline" || out.Audio.From != 10 || len(out.Audio.EventSounds) != 0 || len(out.Audio.Mix.Timeline) != 2 {
		t.Errorf("%+v %+v", out, out.Audio)
	}
	out.Audio = nil
	c.ok(agent.MethodAudioListen, map[string]any{"scenario": json.RawMessage(`"unstarted"`)}, &out)
	if out.Passed || out.Audio != nil {
		t.Errorf("%+v", out)
	}
	c.fail(agent.MethodAudioListen, map[string]any{}, core.CodeInvalid)
	c.fail(agent.MethodAudioListen, map[string]any{"name": "../ok"}, core.CodeInvalid)
	c.fail(agent.MethodAudioListen, map[string]any{"name": "missing"}, core.CodeNotFound)
	c.fail(agent.MethodAudioListen, map[string]any{"name": "ok", "from": 9, "to": 3}, core.CodeInvalid)
	c.fail(agent.MethodAudioListen, map[string]any{"name": "ok", "from": 900}, core.CodeInvalid)
	c.fail(agent.MethodAudioListen, map[string]any{"scenario": json.RawMessage(`"host-error"`)}, core.CodeInvalid)
	newHarness(t, agentapi.Config{}).session("reader", tokenR).fail(agent.MethodAudioListen, map[string]any{"name": "ok"}, core.CodeNotFound)
}

func TestAudioClip(t *testing.T) {
	dir := t.TempDir()
	for name, data := range map[string]string{"a.wav": "sound", "b.wav": "noise"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("a.wav", filepath.Join(dir, "link.wav")); err != nil {
		t.Fatal(err)
	}
	tokens := append(testTokens(), agentapi.Token{AgentID: "w", Token: tokenW, Scopes: []agent.Scope{agent.ScopeRead, agent.ScopeFiles}})
	h := newHarness(t, agentapi.Config{Tokens: tokens, Audio: fakeAudio(t), AssetRoot: dir})
	c := h.session("w", tokenW)
	var out struct {
		Path string          `json:"path"`
		Clip audioscan.Facts `json:"clip"`
	}
	c.ok(agent.MethodAudioClip, map[string]any{"path": "a.wav"}, &out)
	if out.Path != "a.wav" || out.Clip.Seconds != 1 || out.Clip.SilentShare != 1 {
		t.Errorf("%+v", out)
	}
	c.fail(agent.MethodAudioClip, map[string]any{"path": "b.wav"}, core.CodeInvalid)
	c.fail(agent.MethodAudioClip, map[string]any{"path": "../a.wav"}, core.CodeInvalid)
	c.fail(agent.MethodAudioClip, map[string]any{"path": "none.wav"}, core.CodeNotFound)
	c.fail(agent.MethodAudioClip, map[string]any{"path": "link.wav"}, core.CodeNotFound)
	c.fail(agent.MethodAudioClip, map[string]any{"path": "a.wav", "rows": 5000}, core.CodeInvalid)
	h.session("reader", tokenR).fail(agent.MethodAudioClip, map[string]any{"path": "a.wav"}, core.CodeDenied)
}
