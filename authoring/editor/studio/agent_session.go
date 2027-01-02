package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/authoring/editor/internal/runtimeplay"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/testing/playtest"
)

// PlaySession is owned by one stdio client. Calls must be serialized.
// The saved scene and scripts stay pinned until an explicit reset.
type PlaySession struct {
	root, scene, mode string
	saved             *project.Saved
	state             AgentState
	steps             []AgentStep
	last              *AgentReport
	baseline          runtimeplay.ProfileBaseline
	recordTrace       bool
}

func NewPlaySession(root, scene, mode string) *PlaySession {
	return &PlaySession{root: root, scene: scene, mode: mode}
}

type AgentState struct {
	Scene     string        `json:"scene"`
	Mode      string        `json:"mode"`
	Player    string        `json:"player,omitempty"`
	Position  playtest.Vec  `json:"position"`
	Grounded  bool          `json:"grounded"`
	Tick      int           `json:"tick"`
	Steps     int           `json:"steps"`
	Ended     bool          `json:"ended"`
	Goal      bool          `json:"goal_reached"`
	Controls  AgentControls `json:"controls"`
	Platforms [][4]float32  `json:"platforms_xy,omitempty"`
	Goals     [][4]float32  `json:"goals_xy,omitempty"`
	Truncated bool          `json:"truncated,omitempty"`
}

func inspectAgent(g *agentGame, scene, mode, player string) AgentState {
	st := g.play.Store()
	s := AgentState{Scene: scene, Mode: mode, Player: player, Position: g.Position(), Grounded: g.OnGround(), Controls: testCatalog(st, g.flat)}
	if g.flat && player != "" {
		if level, err := map2d.Read(st); err == nil {
			boxes := func(list []map2d.Box) (out [][4]float32) {
				if len(list) > 64 {
					s.Truncated = true
					list = list[:64]
				}
				for _, b := range list {
					out = append(out, [4]float32{b.MinX, b.MinY, b.MaxX, b.MaxY})
				}
				return out
			}
			s.Platforms, s.Goals = boxes(level.Solids), boxes(level.Goals)
		}
	}
	return s
}

func (s *PlaySession) Inspect(ctx context.Context) (AgentState, error) {
	if s.state.Scene == "" {
		if _, err := s.run(ctx, AgentTicks, nil, true); err != nil {
			return AgentState{}, err
		}
	}
	return s.state, nil
}

// Reset loads a fresh saved scene. Keep the previous session if reload fails.
func (s *PlaySession) Reset(ctx context.Context) (AgentState, error) {
	next := NewPlaySession(s.root, s.scene, s.mode)
	state, err := next.Inspect(ctx)
	if err == nil {
		*s = *next
	}
	return state, err
}

// Step replays the accepted prefix against the same snapshot. A cancelled
// or invalid move cannot leave a partially advanced session.
func (s *PlaySession) Step(ctx context.Context, step AgentStep) (*AgentReport, error) {
	if _, err := s.Inspect(ctx); err != nil {
		return nil, err
	}
	if s.state.Ended {
		return nil, errors.New("run ended, call trogon_reset before continuing")
	}
	test := &AgentTest{Steps: append(slices.Clone(s.steps), step)}
	if err := s.state.Controls.check(test.Steps); err != nil {
		return nil, err
	}
	r, err := s.run(ctx, AgentTicks, test, false)
	if err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	s.steps = test.Steps
	s.state.Steps, s.state.Tick = len(s.steps), r.Ticks
	s.state.Goal = r.Goal != nil
	s.state.Ended = r.Failures != 0 || r.Goal != nil || s.state.Steps == s.state.Controls.MaxSteps || r.Ticks >= s.state.Controls.MaxTicks
	if len(r.Observations) > 0 {
		last := r.Observations[len(r.Observations)-1]
		s.state.Position, s.state.Grounded = last.Position, last.Grounded
	}
	for _, f := range r.Findings {
		if f.Kind == playtest.Fell {
			s.state.Ended = true
		}
		if f.Kind == playtest.Crash {
			s.state.Position = f.Place
		}
	}
	s.last = &r
	return &r, nil
}

func (s *PlaySession) Explore(ctx context.Context, ticks int) (*AgentReport, error) {
	r, err := s.run(ctx, ticks, nil, false)
	if err != nil {
		return nil, err
	}
	s.last = &r
	return &r, nil
}

func (s *PlaySession) Report() (*AgentReport, error) {
	if s.last == nil {
		return nil, errors.New("call trogon_step or trogon_explore first")
	}
	return s.last, nil
}

// Only explicit publication bridges the isolated simulation and the UI.
// A single per-user, per-scene file lives outside the project.
func agentReportPath(root, scene, mode string) (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return "", err
	}
	id := sha256.Sum256([]byte(filepath.Join(root, scene) + "\x00" + mode))
	return filepath.Join(base, "Trogon", "Studio", "playtests", fmt.Sprintf("%x.json", id)), nil
}

const maxAgentReport = 2 << 20

func (s *PlaySession) Publish() error {
	r, err := s.Report()
	if err != nil {
		return err
	}
	path, err := agentReportPath(s.root, s.scene, s.mode)
	if err != nil {
		return err
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if len(b) > maxAgentReport {
		return errors.New("report exceeds 2 MiB")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return core.WriteFileAtomic(path, b)
}
