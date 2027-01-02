package studio

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/testing/playtest"
)

const (
	historySessions = 8
	historyEntries  = 256
	// JSON metadata plus optional, base64-encoded pictures.
	maxHistoryBytes = 4<<20 + historySessions*(replayByteLimit*4/3+1024)
)

// A history is local to one shared preview. Never put previous sessions
// in the game's See response or persist typed text or raw requests.
type agentHistory struct {
	HandEdited   bool            `json:"hand_edited,omitempty"`
	Scene        string          `json:"scene"`
	Mode         string          `json:"mode"`
	Started      time.Time       `json:"started"`
	Player       string          `json:"player,omitempty"`
	Steps        int             `json:"steps"`
	Dropped      int             `json:"omitted,omitempty"`
	Entries      []*historyEntry `json:"entries"`
	Samples      []replaySample  `json:"samples,omitempty"`
	bytes        int
	keepPictures bool
}

// From and To are preview ticks immediately before and after the step.
// A look, a release and an already-satisfied condition have From == To.
type historyEntry struct {
	Number    int                   `json:"number"`
	Agent     string                `json:"agent,omitempty"`
	Edit      *agent.PlayEditParams `json:"edit,omitempty"`
	Client    uint32                `json:"client"`
	Method    string                `json:"method"`
	Mark      string                `json:"mark,omitempty"`
	Trial     uint64                `json:"trial,omitempty"`
	From      uint64                `json:"from"`
	To        uint64                `json:"to"`
	Step      int                   `json:"step,omitempty"`
	Count     int                   `json:"count,omitempty"`
	Held      string                `json:"held,omitempty"`
	Tapped    string                `json:"tapped,omitempty"`
	Turn      *[2]float32           `json:"turn,omitempty"`
	Requested int                   `json:"requested_ticks,omitempty"`
	Until     bool                  `json:"until,omitempty"`
	Picture   bool                  `json:"picture_requested,omitempty"`
	Film      int                   `json:"film_interval,omitempty"`
	Before    *playtest.Vec         `json:"before,omitempty"`
	After     *playtest.Vec         `json:"after,omitempty"`
	Ended     string                `json:"ended,omitempty"`
	Event     string                `json:"event,omitempty"`
	EventTick uint64                `json:"event_tick,omitempty"`
	Source    *AgentSource          `json:"source,omitempty"`
}

type historyArchive struct {
	path     string
	sessions []*agentHistory // newest first
	problem  error
}

// Open the cache on demand, never once per frame.
func (e *studio) stepArchive() *historyArchive {
	name, err := e.runtimeCache("agent-history")
	if err != nil {
		return &historyArchive{problem: err}
	}
	name += ".json"
	if a := e.tester.history; a != nil && a.path == name {
		return a
	}
	a := &historyArchive{path: name}
	a.problem = a.load(e.scene.Path)
	e.tester.history = a
	return a
}

func (a *historyArchive) load(scene string) error {
	f, err := os.Open(a.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxHistoryBytes+1))
	if err != nil {
		return err
	}
	var stored []*storedHistory
	invalid := errors.New("invalid agent step history")
	if len(b) > maxHistoryBytes || json.Unmarshal(b, &stored) != nil || len(stored) > historySessions {
		return invalid
	}
	var sessions []*agentHistory
	for _, h := range stored {
		if h == nil || h.Scene != scene || len(h.Entries) > historyEntries || h.Dropped < 0 || !h.restorePictures() {
			return invalid
		}
		for i, m := range h.Entries {
			if m == nil || m.To < m.From || m.Number != h.Dropped+i+1 {
				return invalid
			}
		}
		sessions = append(sessions, &h.agentHistory)
	}
	a.sessions = sessions
	return nil
}

func (a *historyArchive) save() error {
	if a.path == "" {
		return a.problem
	}
	items := make([]storedHistory, len(a.sessions))
	for i, h := range a.sessions {
		items[i] = h.stored()
	}
	b, err := json.Marshal(items)
	if err != nil {
		return err
	}
	if len(b) > maxHistoryBytes {
		return errors.New("agent step history is too large")
	}
	if err = os.MkdirAll(filepath.Dir(a.path), 0700); err != nil {
		return err
	}
	return core.WriteFileAtomic(a.path, b)
}

func (l *runtimeLink) finishHistory() {
	if l.current != nil {
		l.current.Ended = "interrupted"
		if tick := l.report.Live.FailedTick; tick != 0 {
			l.current.Event, l.current.EventTick = "failure", tick
		}
		l.current = nil
	}
	if l.history == nil || len(l.history.Entries) == 0 {
		return
	}
	l.archive.add(l.history)
	l.archive.problem = l.archive.save()
}

func (a *historyArchive) add(h *agentHistory) {
	a.sessions = append([]*agentHistory{h}, a.sessions[:min(len(a.sessions), historySessions-1)]...)
}

// At a checkpoint every step is finished. Only the slices themselves can
// change (append, trim or replace a sample). Share immutable JPEG data.
func (h agentHistory) branch() agentHistory {
	h.Entries = slices.Clone(h.Entries)
	h.Samples = slices.Clone(h.Samples)
	return h
}

func (l *runtimeLink) restoreHistory(saved agentHistory) {
	old := *l.history
	if len(old.Entries) > 0 && !slices.Equal(old.Entries, saved.Entries) {
		if l.current != nil {
			l.current.Ended = "interrupted"
		}
		l.archive.add(&old)
	}
	// Keep the live history object bound to the open panel. The next plan
	// gets the entire input prefix so replay from spawn remains possible.
	*l.history = saved.branch()
	l.history.keepPictures = old.keepPictures
	l.current, l.pendingEvent = nil, ""
}

func (h *agentHistory) append(m *historyEntry) {
	if len(h.Entries) == historyEntries {
		h.Entries = slices.Delete(h.Entries, 0, 1)
		h.Dropped++
		for len(h.Samples) > 0 && h.Samples[0].Tick < h.Entries[0].From {
			h.bytes -= len(h.Samples[0].picture)
			h.Samples = slices.Delete(h.Samples, 0, 1)
		}
	}
	m.Number = h.Dropped + len(h.Entries) + 1
	h.Entries = append(h.Entries, m)
}

// Observe the bridge's step boundaries, not changes in held keys. Two
// identical moves and a tapped action each remain distinct requests.
func (l *runtimeLink) activity(a agent.PlayActivity) {
	if a.Ended != "" {
		if l.current != nil {
			l.current.Ended = a.Ended
			l.current = nil
		}
		return
	}
	tick := l.report.Live.EndTick
	m := &historyEntry{Agent: a.Agent, Edit: a.Edit, Client: a.Session, Method: a.Method, Mark: a.Mark, From: tick, To: tick, Picture: a.Picture, Film: a.Film}
	if a.Method == agent.MethodPlayTry {
		if a.Index == 1 {
			l.trial++
		}
		m.Trial = l.trial
		m.Step, m.Count = a.Index, a.Count
	}
	if s := a.Step; s != nil {
		m.Step, m.Count, m.Requested, m.Until = a.Index, a.Count, s.Ticks, s.Until != nil
		m.Held, m.Tapped = strings.Join(s.Hold, " + "), strings.Join(s.Tap, " + ")
		if s.Turn != nil {
			v := *s.Turn
			m.Turn = &v
		}
		if pos, ok := playerPosition(l.preview.Store(), l.player); ok {
			before, after := pos, pos
			m.Before, m.After = &before, &after
		}
		l.history.Steps++
		l.current = m
	}
	l.history.append(m)
}

func (l *runtimeLink) recordProgress(pos playtest.Vec, player, handEdited bool) {
	m := l.current
	if m == nil || !l.driving {
		return
	}
	// Manual Play changes affect the simulation without a recorded edit step.
	l.history.HandEdited = l.history.HandEdited || handEdited
	m.To = l.report.Live.EndTick
	if player && m.After != nil {
		*m.After = pos
	}
}

// Associate outcomes with the step even if the report's finding limit has
// been reached. Keep the first fault when several scripts fail together.
func (l *runtimeLink) event(name, detail string, source *AgentSource) {
	tick := l.report.Live.EndTick
	if l.pendingEvent == "" || name == "fault" {
		l.pendingEvent = name
	}
	l.events.Add(tick, name, detail)
	m := l.current
	if m != nil && l.driving && (m.Event == "" || name == "fault" && m.Event != "fault") {
		m.Event, m.EventTick, m.Source = name, tick, source
	}
}
