package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"

	"github.com/trogonengine/trogon/authoring/agents/attach"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

func (b *bridge) liveTools() []tool {
	out := tools(liveMethods())
	t := &out[0]
	props := t.InputSchema["properties"].(map[string]any)
	op := props["op"].(map[string]any)
	add := func(name, doc string) {
		op["enum"] = append(op["enum"].([]string), name)
		t.Description += "\n" + name + ": " + doc
	}
	add("visual", "Check a game frame for blank output. Set baseline to a label to compare, and record=true only to create a baseline in the local cache.")
	add("scenario", "Run a continuous scenario from the current state, then release control. Pass scenario with steps [{action,ticks,expect}], optional repeat, checks, budget. Optional pictures maps step numbers to visual baseline labels. Explicit record creates references.")
	props["scenario"] = map[string]any{"type": "object", "required": []string{"steps"}, "properties": map[string]any{
		"steps":  map[string]any{"type": "array", "items": map[string]any{"type": "object", "required": []string{"action", "ticks"}, "properties": map[string]any{"action": map[string]any{"type": "string"}, "ticks": map[string]any{"type": "integer", "minimum": 1}, "expect": map[string]any{"type": "string"}}}},
		"repeat": map[string]any{"type": "integer", "minimum": 1}, "checks": map[string]any{"type": "object"}, "budget": map[string]any{"type": "object"}, "mode": map[string]any{"type": "string"}, "scene": map[string]any{"type": "string"}}}
	props["pictures"] = map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}}
	props["record"] = map[string]any{"type": "boolean"}
	props["baseline"] = map[string]any{"type": "string"}
	if b.eng.auto {
		add("runtimes", "List explicitly shared local games and Studio previews.")
		add("select", "Choose a listed runtime by runtime_id. Releases the previous connection.")
		props["runtime_id"] = map[string]any{"type": "string"}
	}
	return out
}

func textResult(data any) *toolResult {
	raw, err := json.Marshal(data)
	if err != nil {
		return errorResult(core.CodeInternal, err.Error(), 0, nil)
	}
	return &toolResult{Content: []content{{Type: "text", Text: string(raw)}}}
}

func (e *engine) choose(r attach.Runtime) {
	timeout := e.timeout
	e.shutdown()
	e.timeout = timeout
	e.attachDir, e.socket = r.Directory, attach.Socket(r.Directory)
}

func (b *bridge) runtimeCommand(method string, args map[string]json.RawMessage) (*toolResult, *rpcError) {
	list := attach.Runtimes()
	if method == "play.runtimes" {
		return textResult(list), nil
	}
	var id string
	if json.Unmarshal(args["runtime_id"], &id) == nil {
		for _, r := range list {
			if r.ID == id {
				b.eng.choose(r)
				return textResult(r), nil
			}
		}
	}
	return errorResult(core.CodeNotFound, "choose a runtime_id from runtimes", 0, nil), nil
}

type frameCheck struct {
	Tick          uint64  `json:"tick"`
	Blank         bool    `json:"possibly_blank"`
	DifferentSize bool    `json:"different_size,omitempty"`
	Changed       float64 `json:"changed_fraction"`
	Recorded      bool    `json:"recorded,omitempty"`
	Review        bool    `json:"review"`
}

func decodeFrame(data []byte) (image.Image, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width > 4096 || cfg.Height > 4096 || cfg.Width*cfg.Height > 4<<20 {
		return nil, errors.New("invalid or oversized game image")
	}
	return png.Decode(bytes.NewReader(data))
}

func checkFrame(img, base image.Image) frameCheck {
	r := img.Bounds()
	c := frameCheck{DifferentSize: base != nil && r != base.Bounds()}
	var changed int
	diff := func(a, b uint32) uint32 { return max(a, b) - min(a, b) }
	different := func(a, b image.Image, x, y int) bool {
		ar, ag, ab, aa := a.At(x, y).RGBA()
		br, bg, bb, ba := b.At(x, y).RGBA()
		return max(diff(ar, br), diff(ag, bg), diff(ab, bb), diff(aa, ba)) > 12*257
	}
	first := image.NewUniform(img.At(r.Min.X, r.Min.Y))
	c.Blank = true
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if c.Blank && different(img, first, x, y) {
				c.Blank = false
			}
			if base != nil && !c.DifferentSize && different(img, base, x, y) {
				changed++
			}
		}
	}
	c.Changed = float64(changed) / float64(r.Dx()*r.Dy())
	c.Review = c.Blank || c.DifferentSize || c.Changed > .01
	return c
}

func (b *bridge) visual(args map[string]json.RawMessage) (*toolResult, *rpcError) {
	var label string
	var record bool
	if v := args["record"]; v != nil && json.Unmarshal(v, &record) != nil {
		return nil, &rpcError{Code: agent.CodeInvalidParams, Message: "record must be boolean"}
	}
	if v := args["baseline"]; v != nil && json.Unmarshal(v, &label) != nil || record && label == "" || len(label) > 96 {
		return nil, &rpcError{Code: agent.CodeInvalidParams, Message: "use a short baseline name"}
	}
	raw, fail := b.forward(agent.MethodPlayLook, json.RawMessage(`{"picture":true,"width":480}`))
	if fail != nil {
		return fail, nil
	}
	var shot agent.PlayResult
	if json.Unmarshal(raw, &shot) != nil || len(shot.PNG) == 0 {
		return errorResult(core.CodeInvalid, "game picture unavailable: "+shot.NoPicture, 0, nil), nil
	}
	errResult := func(err error) (*toolResult, *rpcError) {
		return errorResult(core.CodeInvalid, err.Error(), 0, nil), nil
	}
	img, err := decodeFrame(shot.PNG)
	if err != nil {
		return errResult(err)
	}
	var base image.Image
	if label != "" {
		root, err := os.UserCacheDir()
		if err != nil {
			return errResult(err)
		}
		key := fmt.Sprintf("%x.png", sha256.Sum256([]byte(b.eng.attachDir+"\x00"+b.eng.agentID+"\x00"+label)))
		file := filepath.Join(root, "Trogon", "baselines", key)
		if record {
			if err = os.MkdirAll(filepath.Dir(file), 0700); err != nil {
				return errResult(err)
			}
			if err = core.WriteFileAtomic(file, shot.PNG); err != nil {
				return errResult(err)
			}
		} else {
			info, err := os.Stat(file)
			if err != nil || info.Size() > 16<<20 {
				return errResult(errors.New("baseline unavailable, record a reference first"))
			}
			data, err := os.ReadFile(file)
			if err != nil {
				return errResult(err)
			}
			base, err = decodeFrame(data)
			if err != nil {
				return errResult(err)
			}
		}
	}
	result := checkFrame(img, base)
	result.Tick, result.Recorded = shot.Tick, record
	return textResult(result), nil
}
