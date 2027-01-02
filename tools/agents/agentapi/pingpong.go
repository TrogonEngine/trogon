//go:build agentapi

package agentapi

// The ping-pong detector (blueprint §10, "Fair scheduling and quotas";
// M5.9): two sessions that write the same field alternately more than
// pingPongLimit times in pingPongWindow are both paused, with a notice to
// the human in the log. Their sessions then get busy until the human
// resumes them (Plugin.Pause).

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

const (
	pingPongLimit  = 50
	pingPongWindow = 60 * time.Second
)

// fieldWrites is one field's recent alternating writers, guarded by
// Plugin.mu.
type fieldWrites struct {
	last  uint32      // the session that wrote it last
	pair  [2]uint32   // the two sessions alternating
	flips []time.Time // when the writer changed between the pair
}

// batchFields lists the fields a batch writes, as world/entity/component.field.
func batchFields(params json.RawMessage) []string {
	var b agent.BatchParams
	if json.Unmarshal(params, &b) != nil {
		return nil
	}
	var out []string
	for _, c := range b.Commands {
		base := b.World + "/" + c.Entity.String() + "/"
		switch {
		case c.Field != "":
			out = append(out, base+c.Component+"."+c.Field)
		case len(c.Values) > 0:
			for f := range c.Values {
				out = append(out, base+c.Component+"."+f)
			}
		}
		for comp, fields := range c.Components {
			if c.Op == "spawn" {
				continue // creating is not writing someone else's field
			}
			for f := range fields {
				out = append(out, base+comp+"."+f)
			}
		}
	}
	return out
}

// notePingPong records a successful batch's field writes and pauses an
// alternating pair.
func (p *Plugin) notePingPong(s *session, params json.RawMessage) {
	fields := batchFields(params)
	if len(fields) == 0 {
		return
	}
	now := p.now()
	var pause [2]uint32
	p.mu.Lock()
	if p.pingPong == nil {
		p.pingPong = map[string]*fieldWrites{}
	}
	for _, f := range fields {
		w := p.pingPong[f]
		if w == nil {
			if len(p.pingPong) > 1<<16 {
				clear(p.pingPong)
			}
			w = &fieldWrites{last: s.id}
			p.pingPong[f] = w
			continue
		}
		if w.last == s.id {
			continue
		}
		pair := [2]uint32{min(w.last, s.id), max(w.last, s.id)}
		if pair != w.pair {
			w.pair, w.flips = pair, w.flips[:0]
		}
		w.last = s.id
		w.flips = append(w.flips, now)
		w.flips = slices.DeleteFunc(w.flips, func(t time.Time) bool { return now.Sub(t) > pingPongWindow })
		if len(w.flips) > pingPongLimit {
			pause = pair
			w.flips = w.flips[:0]
		}
	}
	paused := false
	for _, id := range pause {
		if o := p.sessions[id]; o != nil && id != 0 {
			o.ctl.paused, paused = true, true
		}
	}
	p.mu.Unlock()
	if paused {
		p.log.Warn("agentapi: paused two sessions writing the same field alternately; resume them from the agents panel",
			"sessions", pause, "limit", pingPongLimit, "window", pingPongWindow)
	}
}
