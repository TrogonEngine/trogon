package runtimeplay

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"os"
	"path/filepath"
	"runtime/metrics"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/perf"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Startup is a snapshot of a game launch. Replace it as a whole
// when the first complete scene arrives, since the writer retains snapshots.
// In a preview the image times end at readback, before transport to Studio.
type Startup struct {
	Preview       bool          `json:"preview,omitempty"`
	Scene         string        `json:"scene"`
	Status        string        `json:"status"`
	FirstPresent  time.Duration `json:"first_present_ns,omitempty"`
	ScenePresent  time.Duration `json:"scene_present_ns,omitempty"`
	ProjectSetup  time.Duration `json:"project_setup_ns"`
	WindowSetup   time.Duration `json:"window_setup_ns"`
	AppStart      time.Duration `json:"app_start_ns"`
	ScreenPrepare time.Duration `json:"screen_prepare_ns,omitempty"`
	ScreenSubmit  time.Duration `json:"screen_submit_ns,omitempty"`
	StartupScreen bool          `json:"startup_screen"`
	LargestStage  string        `json:"largest_stage,omitempty"`
	NextCheck     string        `json:"next_check"`
}

// A Log describes one share, across scene changes and alternate plans.
// Keep game actions, never raw requests, key codes or text input.
type Log struct {
	Memory      *MemoryReport   `json:"memory_sample,omitempty"`
	Logic       *LogicReport    `json:"logic_sample,omitempty"`
	Updated     time.Time       `json:"updated"`
	Started     time.Time       `json:"started"`
	Entries     []Entry         `json:"entries"`
	Omitted     int             `json:"omitted"`
	Clients     []string        `json:"clients"`
	Performance Stats           `json:"performance"`
	Startup     *Startup        `json:"startup,omitempty"`
	Diagnosis   *perf.Diagnosis `json:"diagnosis,omitempty"`
	Problem     string          `json:"problem,omitempty"`
}

type Entry struct {
	At      time.Time      `json:"at"`
	Agent   string         `json:"agent"`
	Session uint32         `json:"session"`
	Scene   string         `json:"scene"`
	Method  string         `json:"method"`
	Action  string         `json:"action,omitempty"`
	From    uint64         `json:"from"`
	To      uint64         `json:"to"`
	Before  [3]float32     `json:"before"`
	After   [3]float32     `json:"after"`
	Ended   string         `json:"ended,omitempty"`
	Fault   string         `json:"fault,omitempty"`
	Stuck   bool           `json:"possibly_stuck,omitempty"`
	Cost    agent.PlayCost `json:"cost,omitzero"`
}

type Stats struct {
	FPS           float64 `json:"host_fps"`
	SlowFrames    int     `json:"frames_over_33ms"`
	Stalls        int     `json:"stalls_over_250ms"`
	Longest       int64   `json:"longest_frame_ms"`
	Heap          uint64  `json:"heap_bytes"`
	Peak          uint64  `json:"peak_heap_bytes"`
	MemoryWarning bool    `json:"heap_over_512mib"`
}

type Monitor struct {
	Log
	path         string
	writer       *historyWriter
	last, window time.Time
	stepFrame    time.Time
	stepCost     agent.PlayCost // survives eviction of an active row by other clients
	frames       int
	active       int
}

func logFile(root string) (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "Trogon", "runtime-history", fmt.Sprintf("%x.json", sha256.Sum256([]byte(abs)))), nil
}

func NewMonitor(root string) *Monitor {
	m := &Monitor{Log: Log{Started: time.Now()}, active: -1}
	if root != "" {
		var err error
		m.path, err = logFile(root)
		if err != nil {
			m.Problem = err.Error()
		}
	}
	return m
}

func ReadLog(root string) (Log, error) {
	name, err := logFile(root)
	if err != nil {
		return Log{}, err
	}
	fi, err := os.Stat(name)
	if err != nil {
		return Log{}, err
	}
	if fi.Size() > 4<<20 {
		return Log{}, errors.New("oversized runtime history")
	}
	b, err := os.ReadFile(name)
	if err != nil {
		return Log{}, err
	}
	var l Log
	if json.Unmarshal(b, &l) != nil || len(l.Entries) > 256 {
		return Log{}, errors.New("invalid runtime history")
	}
	if time.Since(l.Updated) > 4*time.Second {
		l.Clients = nil
	}
	return l, nil
}

func saveLog(path string, l Log) error {
	data, err := json.Marshal(l)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return core.WriteFileAtomic(path, data)
}

// StartWriter keeps JSON encoding and both filesystem syncs off the frame
// thread. The monitor has one producer. Each snapshot includes the retained
// history, so a newer waiting snapshot can replace an older one.
func (m *Monitor) StartWriter(group *core.TaskGroup) error {
	if m.path == "" {
		return nil
	}
	if m.writer != nil {
		return errors.New("runtime history writer already started")
	}
	path := m.path
	w := &historyWriter{pending: make(chan Log, 1), failure: make(chan error, 1)}
	if err := group.Go("runtime history", func(ctx context.Context) error {
		return w.run(ctx, func(l Log) error { return saveLog(path, l) })
	}); err != nil {
		return err
	}
	m.writer = w
	return nil
}

type historyWriter struct {
	pending chan Log
	failure chan error
}

func (w *historyWriter) run(ctx context.Context, save func(Log) error) error {
	var last Log
	for {
		select {
		case last = <-w.pending:
			if err := save(last); err != nil {
				select {
				case w.failure <- err:
				default:
				}
			}
		case <-ctx.Done():
			// The frame loop has stopped. Persist the final action and leave
			// no connected clients in Studio, even if an earlier save was slow.
			select {
			case last = <-w.pending:
			default:
				if len(last.Clients) == 0 {
					return nil
				}
			}
			last.Clients = nil
			last.Updated = time.Now()
			if err := save(last); err != nil {
				slog.Warn("Could not save final runtime history", "error", err)
			}
			return nil
		}
	}
}

func (m *Monitor) Save() error {
	if m.path == "" {
		return nil
	}
	m.Updated = time.Now()
	w := m.writer
	if w == nil {
		return saveLog(m.path, m.Log)
	}
	l := m.Log
	l.Entries = slices.Clone(l.Entries)
	l.Clients = slices.Clone(l.Clients)
	if l.Diagnosis != nil {
		d := *l.Diagnosis
		l.Diagnosis = &d
	}
	select {
	case <-w.pending:
	default:
	}
	w.pending <- l
	select {
	case err := <-w.failure:
		return err
	default:
		return nil
	}
}

func heapObjectsBytes() uint64 {
	samples := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(samples)
	return samples[0].Value.Uint64()
}

// Count only the part of an interval that belongs to this action. Startup,
// thinking time and earlier actions still appear in the session statistics.
func (m *Monitor) stepInterval(now time.Time) {
	if m.stepFrame.IsZero() || !now.After(m.stepFrame) {
		return
	}
	ms := float64(now.Sub(m.stepFrame)) / float64(time.Millisecond)
	m.stepCost.FrameMS = max(m.stepCost.FrameMS, ms)
	m.stepFrame = now
}

// Frame measures host frames instead of the agent's requested simulation
// ticks. Sample the Go heap once a second and at action boundaries.
func (m *Monitor) Frame(now time.Time) bool {
	m.stepInterval(now)
	s := &m.Performance
	if !m.last.IsZero() {
		d := now.Sub(m.last)
		s.Longest = max(s.Longest, d.Milliseconds())
		if d > time.Second/30 {
			s.SlowFrames++
		}
		if d > 250*time.Millisecond {
			s.Stalls++
		}
		m.frames++
	}
	m.last = now
	if now.Sub(m.window) < time.Second {
		return false
	}
	if !m.window.IsZero() {
		s.FPS = math.Round(float64(m.frames)*10/now.Sub(m.window).Seconds()) / 10
	}
	m.frames = 0
	m.window = now
	s.Heap = heapObjectsBytes()
	if !m.stepFrame.IsZero() {
		m.stepCost.HeapBytes = max(m.stepCost.HeapBytes, s.Heap)
	}
	s.Peak = max(s.Peak, s.Heap)
	s.MemoryWarning = s.Heap > 512<<20
	return true
}

// Publish refreshes the standalone activity panel while a client is
// attached, even when the game is waiting for its next input.
func (m *Monitor) Publish(sessions []agent.SessionInfo) {
	if len(m.Clients) == 0 && len(sessions) == 0 {
		return
	}
	m.Clients = m.Review(sessions).Clients
	if err := m.Save(); err != nil {
		m.Problem = err.Error()
	}
}

func (m *Monitor) Observe(a agent.PlayActivity, s State) {
	m.observe(a, s, time.Now())
}

func (m *Monitor) observe(a agent.PlayActivity, s State, now time.Time) {
	if a.Ended != "" {
		if m.stepFrame.IsZero() {
			return
		}
		m.stepInterval(now)
		m.stepCost.HeapBytes = max(m.stepCost.HeapBytes, heapObjectsBytes())
		if a.Cost != nil {
			*a.Cost = m.stepCost
		}
		m.stepFrame = time.Time{}
		if m.active < 0 {
			return
		}
		entry := &m.Entries[m.active]
		entry.Cost = m.stepCost
		entry.To, entry.After, entry.Ended = s.Tick, s.Position, a.Ended
		for _, o := range s.Objects {
			if o.Fault != "" {
				entry.Fault = o.Fault[:min(len(o.Fault), 1024)]
				break
			}
		}
		if s.Tick >= entry.From+90 && s.Screen == "" && a.Step != nil {
			for _, key := range a.Step.Hold {
				if key == "left" || key == "right" || key == "forward" || key == "back" {
					dx, dz := s.Position[0]-entry.Before[0], s.Position[2]-entry.Before[2]
					entry.Stuck = dx*dx+dz*dz < .0001
				}
			}
		}
		m.active = -1
	} else {
		if len(m.Entries) == 256 {
			m.Entries = slices.Delete(m.Entries, 0, 1)
			m.Omitted++
			if m.active >= 0 {
				m.active--
			}
		}
		entry := Entry{At: now, Agent: a.Agent, Session: a.Session, Method: a.Method, From: s.Tick, To: s.Tick, Scene: s.Scene, Before: s.Position, After: s.Position, Action: a.Mark}
		if a.Step != nil {
			m.stepFrame = now
			m.stepCost = agent.PlayCost{HeapBytes: heapObjectsBytes()}
			var actions []string
			if len(a.Step.Hold) > 0 {
				actions = append(actions, strings.Join(a.Step.Hold, "+"))
			}
			for _, tap := range a.Step.Tap {
				actions = append(actions, "tap "+tap)
			}
			if v := a.Step.Turn; v != nil {
				actions = append(actions, fmt.Sprintf("turn %g,%g", v[0], v[1]))
			}
			if len(actions) == 0 {
				actions = append(actions, "idle")
			}
			entry.Action = strings.Join(actions, " / ")
			if len(entry.Action) > 512 {
				entry.Action = entry.Action[:512]
			}
			m.active = len(m.Entries)
		}
		if a.Method == agent.MethodPlayTry {
			entry.Action = fmt.Sprintf("%d/%d", a.Index, a.Count)
			if a.Index == 0 {
				entry.Action = fmt.Sprintf("%d plans", a.Count)
			}
		}
		if a.Edit != nil {
			entry.Action = fmt.Sprintf("%s %v", a.Edit.Object, a.Edit.Position)
		}
		m.Entries = append(m.Entries, entry)
	}
	if m.path != "" {
		if err := m.Save(); err != nil {
			m.Problem = err.Error()
		}
	}
}

func (m *Monitor) Review(sessions []agent.SessionInfo) Log {
	out := m.Log
	clients := make(map[string]bool)
	for _, s := range sessions {
		if !s.Detached {
			clients[s.AgentID.Text] = true
		}
	}
	out.Clients = slices.Sorted(maps.Keys(clients))
	return out
}

// Edit never mutates an authored document or interprets a script.
func Edit(st world.Store, edit agent.PlayEditParams) error {
	id, err := uuid.Parse(edit.Object)
	if err != nil || len(edit.Position) != 3 {
		return errors.New("expected object UUID and local x, y, z")
	}
	h, ok := st.Lookup(id)
	if !ok {
		return errors.New("unknown object")
	}
	tr, ok := st.Get(h, world.TransformComponentID).(*world.Transform)
	if !ok {
		return errors.New("missing transform")
	}
	for _, v := range edit.Position {
		if !(v >= -1e6 && v <= 1e6) {
			return errors.New("position outside the supported range")
		}
	}
	copy(tr.Position[:], edit.Position)
	st.Touch()
	st.Propagate()
	return nil
}
