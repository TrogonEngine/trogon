package render

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// PrewarmEntry describes a graphics permutation without retaining device
// handles or driver binaries. Save a manifest with encoding/json.
type PrewarmEntry struct {
	Key         gfx.PipelineKey
	Fingerprint string
}

type layoutReader interface {
	LayoutEntries(gfx.BindGroupLayoutID) ([]gfx.BindingLayout, bool)
}

// BeginPrewarmRecording records graphics pipelines actually bound in
// submitted frames, including cache hits. Background builds alone do not
// enter the manifest.
func (r *Renderer) BeginPrewarmRecording() error {
	if err := r.optionAllowed("record pipelines"); err != nil {
		return err
	}
	if _, ok := r.dev.(layoutReader); !ok {
		return gfx.ErrUnsupported
	}
	if r.recorded != nil {
		return fmt.Errorf("render: already recording pipelines")
	}
	r.recorded = make(map[gfx.PipelineKey]string)
	return nil
}

func (r *Renderer) recordPipelines() {
	used := make(map[gfx.PipelineID]bool)
	for _, c := range r.cmds.Cmds {
		if c.Op == gfx.OpSetPipeline {
			used[gfx.PipelineID(c.ID)] = true
		}
	}
	r.cache.mu.Lock()
	var keys []gfx.PipelineKey
	for k, id := range r.cache.pipes {
		if used[id] {
			keys = append(keys, k)
		}
	}
	r.cache.mu.Unlock()
	for _, k := range keys {
		if r.recorded[k] == "" {
			if hash := r.pipelineFingerprint(k); hash != "" {
				r.recorded[k] = hash
			}
		}
	}
}

func (r *Renderer) pipelineFingerprint(k gfx.PipelineKey) string {
	c := r.cache
	c.mu.Lock()
	p := c.programs[k.Shader]
	if p == nil || k.Features>>len(p.src.Features) != 0 || k.VertexLayout != 0 && (p.shape != nil && k.VertexLayout > 1 || p.shape == nil && int(k.VertexLayout) >= len(p.src.VertexLayouts)) {
		c.mu.Unlock()
		return ""
	}
	src, shape := p.src, p.shape
	mod := c.shaderModule(&src, k)
	c.mu.Unlock()
	desc := pipelineDesc(&src, shape, k, 0)
	layouts := desc.BindGroupLayouts
	desc.BindGroupLayouts = nil
	h := sha256.New()
	enc := json.NewEncoder(h)
	for _, value := range []any{k, src.WGSL, src.Features, mod, desc} {
		if enc.Encode(value) != nil {
			return ""
		}
	}
	reader, ok := r.dev.(layoutReader)
	if !ok {
		return ""
	}
	for _, id := range layouts {
		entries, ok := reader.LayoutEntries(id)
		if !ok || enc.Encode(entries) != nil {
			return ""
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

// EndPrewarmRecording returns a deterministic manifest in shader order.
func (r *Renderer) EndPrewarmRecording() []PrewarmEntry {
	out := make([]PrewarmEntry, 0, len(r.recorded))
	for k, h := range r.recorded {
		out = append(out, PrewarmEntry{k, h})
	}
	r.recorded = nil
	slices.SortFunc(out, func(a, b PrewarmEntry) int {
		if d := cmp.Compare(a.Key.Shader, b.Key.Shader); d != 0 {
			return d
		}
		return cmp.Compare(a.Fingerprint, b.Fingerprint)
	})
	return out
}

// PrewarmManifest synchronously compiles matching entries once at load.
// Unknown programs, changed source, feature definitions or layouts count
// as stale. Other entries can be warmed even when part of a level changed.
func (r *Renderer) PrewarmManifest(entries []PrewarmEntry) (stale int, err error) {
	if err = r.optionAllowed("prewarm manifest"); err != nil {
		return 0, err
	}
	if _, ok := r.dev.(layoutReader); !ok {
		return 0, gfx.ErrUnsupported
	}
	seen := make(map[gfx.PipelineKey]bool)
	var keys []gfx.PipelineKey
	for _, e := range entries {
		if e.Fingerprint == "" || r.pipelineFingerprint(e.Key) != e.Fingerprint {
			stale++
			continue
		}
		if !seen[e.Key] {
			keys = append(keys, e.Key)
			seen[e.Key] = true
		}
	}
	return stale, r.cache.Prewarm(keys...)
}
