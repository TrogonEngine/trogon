//go:build agentapi

package agentapi

// Presence: what each session points at, for the host to show the human
// (blueprint §10, attribution and the agents panel) and for
// selection.get. It is not world state, so it has no revision and ends
// with the session.

import (
	"slices"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// sessionPresence is one session's presence in one world, guarded by
// Plugin.mu. Its slices are replaced, never written to.
type sessionPresence struct {
	selection []uuid.UUID
	edited    []uuid.UUID
	editedAt  time.Time
	label     string
	active    time.Time
}

// Presence is what one session is doing in a world.
type Presence struct {
	Session uint32
	AgentID string
	// Paused is set while the human holds the session (Plugin.Pause).
	Paused bool
	// Active is the session's last call naming the world.
	Active time.Time
	// Selection is what the agent selected, in its order.
	Selection []uuid.UUID
	// Edited is what its last change to the world wrote or created, at
	// EditedAt. It may name entities deleted since.
	Edited   []uuid.UUID
	EditedAt time.Time
	// Label is the label the agent gave that change: untrusted text.
	Label string
}

// Presence lists the sessions that have called, selected or changed
// something in the named world, in session order. The slices are shared:
// read them only. Safe from any goroutine.
func (p *Plugin) Presence(world string) []Presence {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []Presence
	for _, s := range p.sessions {
		if v, ok := s.presence[world]; ok {
			out = append(out, Presence{Session: s.id, AgentID: s.agentID, Paused: s.ctl.paused, Active: v.active,
				Selection: v.selection, Edited: v.edited, EditedAt: v.editedAt, Label: v.label})
		}
	}
	slices.SortFunc(out, func(a, b Presence) int { return int(a.Session) - int(b.Session) })
	return out
}

// PresenceVersion changes whenever Presence may answer differently, so a
// host can poll it every frame. Safe from any goroutine.
func (p *Plugin) PresenceVersion() uint64 { return p.presenceVersion.Load() }

// updatePresence changes s's presence in world.
func (p *Plugin) updatePresence(s *session, world string, change func(*sessionPresence)) {
	p.mu.Lock()
	if !s.closed {
		v := s.presence[world]
		change(&v)
		if s.presence == nil {
			s.presence = map[string]sessionPresence{}
		}
		s.presence[world] = v
	}
	p.mu.Unlock()
	p.presenceVersion.Add(1)
}

// forgetPresence drops every session's presence in a destroyed world.
func (p *Plugin) forgetPresence(world string) {
	p.mu.Lock()
	for _, s := range p.sessions {
		delete(s.presence, world)
	}
	p.mu.Unlock()
	p.presenceVersion.Add(1)
}

// selectionOf returns s's selection in world. Read it only.
func (p *Plugin) selectionOf(s *session, world string) []uuid.UUID {
	p.mu.Lock()
	defer p.mu.Unlock()
	return s.presence[world].selection
}

// noteEdits records what s's changes to world after revision since wrote
// or created. It runs on the App goroutine.
func (p *Plugin) noteEdits(s *session, world string, ws *worldState, since uint64) {
	if ids := ws.touched(since); len(ids) > 0 {
		now, label := p.now(), ws.log[len(ws.log)-1].Label.Text
		p.updatePresence(s, world, func(v *sessionPresence) { v.edited, v.editedAt, v.label = ids, now, label })
	}
}

// touched lists the entities still alive that the revisions after since
// wrote or created, at most MaxSelection of them, the latest first.
func (ws *worldState) touched(since uint64) []uuid.UUID {
	var ids []uuid.UUID
	seen := map[uuid.UUID]bool{}
	for i := len(ws.log) - 1; i >= 0 && ws.log[i].Revision > since && len(ids) < agent.MaxSelection; i-- {
		if id := ws.log[i].Entity; !seen[id] {
			seen[id] = true
			if ws.ents.Has(id) {
				ids = append(ids, id)
			}
		}
	}
	return ids
}
