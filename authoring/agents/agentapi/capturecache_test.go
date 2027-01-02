//go:build agentapi

package agentapi_test

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"testing"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// fakeRegistry is the part of assets.Registry the agent API uses: event
// subscriptions.
type fakeRegistry struct {
	assets.Registry // nil: other methods are not used
	mu              sync.Mutex
	subs            []func(assets.Event)
}

func (r *fakeRegistry) Subscribe(fn func(assets.Event)) func() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.subs = append(r.subs, fn)
	return func() {}
}

// emit delivers an event to the subscribers; call it on the App
// goroutine, where the asset plugin delivers events.
func (r *fakeRegistry) emit(e assets.Event) {
	r.mu.Lock()
	subs := slices.Clone(r.subs)
	r.mu.Unlock()
	for _, fn := range subs {
		fn(e)
	}
}

type registryPlugin struct {
	core.BasePlugin
	r *fakeRegistry
}

func (registryPlugin) ID() string                  { return "test.assets" }
func (registryPlugin) Provides() []core.Capability { return []core.Capability{assets.CapAssets} }
func (p registryPlugin) Build(app *core.App) error {
	app.SetResource[assets.Registry](p.r)
	return nil
}

// TestCaptureCache (blueprint §15.9, "capture cache returns a stale
// image"): a repeated identical capture is served from the session's
// cache without drawing; an edit, an asset load, a size change, a new
// camera, overlays and a tick each draw anew. A crop of a cached capture
// is cut from the cached image.
func TestCaptureCache(t *testing.T) {
	fr := &fakeRenderer{}
	reg := &fakeRegistry{}
	h := newHarness(t, agentapi.Config{}, rendererPlugin{r: fr}, registryPlugin{r: reg})
	c := h.session("a", tokenA)
	const w = "ws:cache"
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: w}, nil)
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: w, Commands: room()}, nil)

	capture := func(what string, prm agent.ViewportParams, cached bool) agent.CaptureResult {
		t.Helper()
		prm.World = w
		before := len(fr.frames)
		var res agent.CaptureResult
		c.ok(agent.MethodViewportCapture, prm, &res)
		drew := len(fr.frames) > before
		if res.Cached != cached || drew == cached || !res.Settled || len(res.PNG) == 0 {
			t.Errorf("%s: cached %v, drew %v, settled %v; want cached %v", what, res.Cached, drew, res.Settled, cached)
		}
		return res
	}
	first := capture("first capture", agent.ViewportParams{}, false)
	again := capture("the same capture", agent.ViewportParams{}, true)
	if string(again.PNG) != string(first.PNG) || again.Revision != first.Revision {
		t.Error("the cached capture differs from the first")
	}
	crop := capture("a crop of it", agent.ViewportParams{Crop: &agent.Rect{X: 0, Y: 0, W: 10, H: 10}}, true)
	if crop.Width != 10 || crop.Height != 10 {
		t.Errorf("crop %dx%d", crop.Width, crop.Height)
	}

	// An edit: a new revision.
	c.ok(agent.MethodCmdBatch, agent.BatchParams{World: w, Commands: []agent.BatchCommand{{Op: agent.OpSet, Entity: id(6),
		Component: "test.transform", Field: "position", Value: json.RawMessage("[1, 2.5, 0]")}}}, nil)
	edited := capture("after an edit", agent.ViewportParams{}, false)
	if edited.Revision != first.Revision+1 {
		t.Errorf("revision %d after the edit, %d before", edited.Revision, first.Revision)
	}
	capture("after an edit, again", agent.ViewportParams{}, true)

	// An asset load: the registry's event count changes.
	if err := h.app.Do(context.Background(), func() error {
		reg.emit(assets.Event{Type: assets.EventLoaded, Kind: assets.KindMesh})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	capture("after an asset load", agent.ViewportParams{}, false)
	capture("after an asset load, again", agent.ViewportParams{}, true)

	// A size change, overlays, another camera: each a new key.
	capture("another size", agent.ViewportParams{Width: 64, Height: 32}, false)
	capture("with ids", agent.ViewportParams{Width: 64, Height: 32, WithIDs: true}, false)
	capture("with ids, again", agent.ViewportParams{Width: 64, Height: 32, WithIDs: true}, true)
	capture("another camera", agent.ViewportParams{Width: 64, Height: 32, WithIDs: true,
		Camera: &agent.Camera{Eye: [3]float32{1, 2, 3}, Target: [3]float32{0, 0, 0}}}, false)

	// Animation time: a tick of the workspace.
	c.ok(agent.MethodSimStep, agent.StepParams{World: w, Ticks: 1}, nil)
	capture("after a tick", agent.ViewportParams{Width: 64, Height: 32, WithIDs: true}, false)

	// settle on a settled capture answers at once.
	var res agent.CaptureResult
	c.ok(agent.MethodViewportCapture, agent.ViewportParams{World: w, Settle: true}, &res)
	if !res.Settled || res.PendingLoads != 0 {
		t.Errorf("settle: %+v", res)
	}
}
