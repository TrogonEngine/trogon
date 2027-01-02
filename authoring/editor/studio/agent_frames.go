package studio

import (
	"bytes"
	"image"
	"image/draw"
	"image/jpeg"
	"slices"

	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/testing/playtest"
)

const (
	replayInterval   = 6
	replayFrameLimit = 240
	replayByteLimit  = 2 << 20
	replayWidth      = 480
	replayHeight     = 270
)

// Each sample belongs to a preview tick. The picture is kept out of the
// clipboard JSON and only enters the local archive by explicit request.
type replaySample struct {
	Tick     uint64        `json:"tick"`
	Position *playtest.Vec `json:"position,omitempty"`
	Event    string        `json:"event,omitempty"`
	picture  []byte
}

type storedHistory struct {
	agentHistory
	Pictures [][]byte `json:"pictures,omitempty"`
}

func (h *agentHistory) stored() storedHistory {
	out := storedHistory{agentHistory: *h}
	if h.keepPictures {
		for _, f := range h.Samples {
			out.Pictures = append(out.Pictures, f.picture)
		}
	}
	return out
}

func (s *storedHistory) restorePictures() bool {
	if len(s.Samples) > replayFrameLimit || len(s.Pictures) != 0 && len(s.Pictures) != len(s.Samples) {
		return false
	}
	for i := range s.Samples {
		f := &s.Samples[i]
		if i > 0 && s.Samples[i-1].Tick >= f.Tick {
			return false
		}
		if len(s.Pictures) > 0 {
			f.picture = s.Pictures[i]
			s.bytes += len(f.picture)
			if s.bytes > replayByteLimit {
				return false
			}
		}
	}
	s.keepPictures = s.bytes > 0
	return true
}

func (f replaySample) decode() *image.RGBA {
	if len(f.picture) == 0 {
		return nil
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(f.picture))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > replayWidth || cfg.Height > replayHeight {
		return nil
	}
	img, err := jpeg.Decode(bytes.NewReader(f.picture))
	if err != nil {
		return nil
	}
	rgba := image.NewRGBA(img.Bounds())
	draw.Draw(rgba, rgba.Rect, img, img.Bounds().Min, draw.Src)
	return rgba
}

// Prefer the first and last samples, then faults, then an even spread of
// movement. This also bounds a session with thousands of one-tick steps.
func (h *agentHistory) trimSamples() {
	for len(h.Samples) > replayFrameLimit || h.bytes > replayByteLimit {
		at := 0
		best := ^uint64(0)
		for i := 1; i+1 < len(h.Samples); i++ {
			if h.Samples[i].Event != "" {
				continue
			}
			if span := h.Samples[i+1].Tick - h.Samples[i-1].Tick; span < best {
				at, best = i, span
			}
		}
		h.bytes -= len(h.Samples[at].picture)
		h.Samples = slices.Delete(h.Samples, at, at+1)
	}
}

func (e *studio) captureReplay(l *runtimeLink, force bool, img *image.RGBA) {
	if e.runtimeMCP != l || e.play == nil || l.preview != e.play || l.history == nil {
		return
	}
	h, tick := l.history, e.play.Tick
	if len(h.Entries) == 0 {
		return
	}
	event := l.pendingEvent
	l.pendingEvent = ""
	if n := len(h.Samples); n > 0 {
		last := &h.Samples[n-1]
		if last.Tick == tick {
			if event != "" {
				last.Event = event
			}
			if len(last.picture) > 0 || img == nil {
				return
			}
			event = last.Event
			h.Samples = h.Samples[:n-1]
		} else if !force && event == "" && (l.current == nil || tick-last.Tick < replayInterval) {
			return
		}
	} else if !force && event == "" {
		return
	}
	f := replaySample{Tick: tick, Event: event}
	if pos, ok := playerPosition(e.play.Store(), l.player); ok {
		f.Position = &pos
	}
	// An extra software 3D render can take longer than the entire MCP
	// request deadline. Reuse the game's requested pictures on CPU hosts.
	auto := e.flat
	if !auto && img == nil {
		if r, _ := e.view.w.App().Resource[gfx.Renderer](); r != nil {
			caps := r.Caps()
			auto = caps.Backend != gfx.BackendSoftware && caps.DeviceType != gfx.DeviceCPU
		}
	}
	v := runtimeView{e}
	size := v.Size()
	if img != nil {
		size = img.Rect.Size()
	}
	if (auto || img != nil) && size.X > 0 && size.Y > 0 {
		w := min(replayWidth, size.X)
		height := max(1, w*size.Y/size.X)
		if height > replayHeight {
			height = replayHeight
			w = max(1, height*size.X/size.Y)
		}
		if img == nil {
			img, _ = v.draw(image.Pt(w, height))
		} else if size != image.Pt(w, height) {
			img = scaleImage(img, image.Pt(w, height))
		}
		if img != nil {
			var data bytes.Buffer
			if jpeg.Encode(&data, img, &jpeg.Options{Quality: 86}) == nil {
				f.picture = data.Bytes()
			}
		}
	}
	h.bytes += len(f.picture)
	h.Samples = append(h.Samples, f)
	h.trimSamples()
}

// Boundaries between consecutive steps can share one picture.
func (e *studio) observeReplay(l *runtimeLink, a agent.PlayActivity) {
	l.activity(a)
	e.captureReplay(l, true, nil)
	if e.sheet != nil && (e.sheet.name == "agent-history" || e.sheet.name == "agent-activity" || e.sheet.name == "agent-live" || e.sheet.name == "agent-entry" || e.sheet.name == "agent-replay") {
		e.painted = image.Point{}
	}
}
