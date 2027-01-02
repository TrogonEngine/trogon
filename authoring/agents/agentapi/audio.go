//go:build agentapi

package agentapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"

	request "github.com/trogonengine/trogon/authoring/agents/internal/params"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio/audioscan"
	"github.com/trogonengine/trogon/testing/playtest"
)

// Audio lets audio.listen and audio.clip turn sound into facts.
type Audio struct {
	// Dir is the scenario corpus audio.listen reads a saved scenario from;
	// empty refuses names, so only inline scenarios run.
	Dir string
	// Listen runs a scenario as [Scenarios.Run] does, with the game's sound
	// going into a mixer.Recorder. A scenario that fails still returns the
	// recording up to there, or nil if it never started. Its error is for
	// an invalid request or cancellation only. Nil refuses audio.listen.
	Listen func(ctx context.Context, name string, data []byte) (playtest.Case, *audioscan.Recording, error)
	// Decode reads a whole sound file. Nil refuses audio.clip.
	Decode func(ctx context.Context, data []byte) (*audio.Clip, error)
}

// maxAudioFile caps the file of one audio.clip.
const maxAudioFile = 64 << 20

func (p *Plugin) audioListen(ctx context.Context, _ *conn, params json.RawMessage) (any, error) {
	in, err := decode[request.AudioListen](params)
	if err != nil {
		return nil, err
	}
	a := p.cfg.Audio
	switch {
	case a == nil || a.Listen == nil:
		return nil, errorf(core.CodeNotFound, "this host runs no scenarios with sound")
	case len(in.Scenario) == 0 && in.Name == "":
		return nil, errorf(core.CodeInvalid, "give the name of a saved scenario or an inline scenario")
	case len(in.Scenario) == 0 && a.Dir == "":
		return nil, errorf(core.CodeNotFound, "this host has no saved scenarios; send the scenario inline")
	}
	data := []byte(in.Scenario)
	if len(data) == 0 {
		data, err = readScenario(a.Dir, in.Name)
		if errors.Is(err, errBadName) {
			return nil, errorf(core.CodeInvalid, "invalid scenario name %q", in.Name)
		}
		if err != nil {
			return nil, errorf(core.CodeNotFound, "no saved scenario %q", in.Name)
		}
	} else if in.Name == "" {
		in.Name = "inline"
	}
	c, rec, err := a.Listen(ctx, in.Name, data)
	if err != nil {
		return nil, scenarioError(ctx, err)
	}
	out := struct {
		Case   playtest.Case     `json:"case"`
		Passed bool              `json:"passed"` // the scenario, whatever its sound
		Audio  *audioscan.Report `json:"audio,omitempty"`
	}{Case: c, Passed: c.Failure == ""}
	if rec != nil && rec.Mix.Ticks() > 0 {
		out.Audio, err = rec.Report(audioscan.View{From: in.From, To: in.To, Rows: in.Rows, Buckets: in.Buckets})
		if err != nil {
			return nil, errorf(core.CodeInvalid, "%v", err)
		}
	}
	return out, nil
}

func (p *Plugin) audioClip(ctx context.Context, _ *conn, params json.RawMessage) (any, error) {
	in, err := decode[request.AudioClip](params)
	if err != nil {
		return nil, err
	}
	if p.cfg.Audio == nil || p.cfg.Audio.Decode == nil {
		return nil, errorf(core.CodeNotFound, "this host reads no sound files")
	}
	if p.cfg.AssetRoot == "" {
		return nil, errorf(core.CodeInvalid, "this engine instance has no asset root (headless -agent-asset-root)")
	}
	path, err := assetPath(in.Path)
	if err != nil {
		return nil, errorf(core.CodeInvalid, "path %q: name a sound file by its clean, relative path in the asset root (assets.list)", in.Path)
	}
	data, err := readAsset(p.cfg.AssetRoot, path)
	if err != nil {
		return nil, err
	}
	clip, err := p.cfg.Audio.Decode(ctx, data)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, errorf(core.CodeInvalid, "%s is not a readable WAV or Ogg Vorbis file: %v", path, err)
	}
	facts, err := audioscan.ScanClip(clip, audioscan.ClipTickRate, audioscan.View{Rows: in.Rows, Buckets: in.Buckets})
	if err != nil {
		return nil, errorf(core.CodeInvalid, "%v", err)
	}
	return struct {
		Path     string          `json:"path"`
		TickRate int             `json:"tick_rate"`
		Clip     audioscan.Facts `json:"clip"`
	}{path, audioscan.ClipTickRate, facts}, nil
}

// readAsset reads a regular file below the asset root.
func readAsset(dir, path string) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, errorf(core.CodeInternal, "opening the asset root failed")
	}
	defer root.Close()
	info, err := root.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, errorf(core.CodeNotFound, "no source file %q", path)
	}
	if info.Size() > maxAudioFile {
		return nil, errorf(core.CodeQuota, "%s is over %d MiB", path, maxAudioFile>>20)
	}
	f, err := root.Open(path)
	if err != nil {
		return nil, errorf(core.CodeNotFound, "no source file %q", path)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxAudioFile))
	if err != nil {
		return nil, errorf(core.CodeInternal, "reading %s failed", path)
	}
	return data, nil
}
