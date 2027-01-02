package studio

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/authoring/agents/attach"
	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/authoring/editor/internal/runtimeplay"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// Only the input clock and the player API belong to this app. No editor
// resources or worlds are registered with the socket host. All reads and
// input application happen between Studio frames, on the editor goroutine.
type runtimeLink struct {
	profile      *runtimeProfile
	baseline     runtimeplay.ProfileBaseline
	monitor      *runtimeplay.Monitor
	unregister   func()
	app          *core.App
	plugin       attach.Plugin
	preview      *project.Preview
	player       uuid.UUID
	controls     *core.ActionMap
	events       agent.PlayLog
	driving      bool
	restored     bool
	buttons      map2d.Input
	keys         uint8
	report       *AgentReport
	archive      *historyArchive
	trial        uint64 // monotonic within this share, even across restores
	history      *agentHistory
	current      *historyEntry
	pendingEvent string
	startY       float64
	fell         bool
}

func (e *studio) runtimeDir() (string, error) {
	return e.runtimeCache("live")
}

func (e *studio) runtimeCache(section string) (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	root, err := filepath.Abs(e.root)
	if err != nil {
		return "", err
	}
	id := sha256.Sum256([]byte(filepath.Join(root, e.scene.Path)))
	return filepath.Join(base, "Trogon", section, fmt.Sprintf("%x", id[:10])), nil
}

func (e *studio) canShareRuntime() bool {
	return attach.Enabled && e.play != nil && e.game.host == nil && e.script == nil && e.recording == nil && !e.char.on && e.layout == nil && e.program == nil && e.scene != nil && e.playing.over == nil
}

func (e *studio) shareRuntime() error {
	if !e.canShareRuntime() || e.runtimeMCP != nil {
		return errors.New("start a regular Studio Play session first")
	}
	dir, err := e.runtimeDir()
	if err != nil {
		return err
	}
	l := &runtimeLink{preview: e.play, monitor: runtimeplay.NewMonitor("")}
	l.player = runtimeplay.Player(e.play.Store())
	l.controls, err = runtimeplay.Controls(l.player != (uuid.UUID{}), e.playFlat, false)
	if err != nil {
		return err
	}
	l.plugin, err = attach.New(attach.Config{Dir: dir, Access: e.clientAccess(), Window: true, Logger: e.log})
	if err != nil {
		return err
	}
	l.app = core.NewApp(l.plugin)
	l.app.SetResource(&agent.Playable{
		About:    "Live Studio Play. The state tick is the actual preview tick. Use mark to save, back to restore that exact preview tick, or try to compare plans from here and return. Distances in metres, Y up. Hold named actions together, e.g. right and jump. In 3D, turn [right,down] uses 0.003 radians per unit per tick. Use picture to see the game or film for a sequence. Stop on goal, fell or fault. Read /report for findings and recent inputs. Release control when done.",
		Controls: l.controls, Events: &l.events, See: func() any { return e.runtimeState() }, View: runtimeView{e},
		History: func() any {
			review := l.monitor.Review(l.plugin.Sessions())
			review.Diagnosis = e.diagnosis()
			return review
		},
		Profile: func(q agent.PlayProfileParams) (any, error) { return e.profileRuntime(l, q) },
		Edit: func(edit agent.PlayEditParams) error {
			if e.play != l.preview || e.drag != nil {
				return errors.New("finish the current interaction")
			}
			if err := runtimeplay.Edit(e.play.Store(), edit); err != nil {
				return err
			}
			e.editedRun = true
			e.refresh(e.current().id)
			e.redraw()
			return nil
		},
		Activity: func(a agent.PlayActivity) {
			if e.runtimeMCP == l && e.play != nil && l.preview == e.play {
				l.monitor.Observe(a, e.runtimeState().State)
				if a.Method == agent.MethodPlayMark {
					l.monitor.Problem = ""
					if err := e.keepCheckpoint(a.Mark); err != nil {
						l.monitor.Problem = err.Error()
					}
				}
			}
			e.observeReplay(l, a)
		},
		Mark: func() (func() error, error) { return e.markRuntime(l) },
	})
	if err := l.app.Start(); err != nil {
		return err
	}
	l.unregister, err = attach.Register(dir, "Studio · "+filepath.Base(e.root)+" · "+e.scene.Path)
	if err != nil {
		return errors.Join(err, l.app.Shutdown())
	}
	l.app.Clock().SetPaused(true)
	e.runtimeMCP = l
	e.beginLiveReport(l)
	l.archive = e.stepArchive()
	l.history = &agentHistory{Scene: l.report.Scene, Mode: l.report.Mode, Player: l.report.Player, Started: time.Now()}
	e.status = "Sharing live Play over MCP"
	e.painted = image.Point{}
	return nil
}

func (s *session) stopRuntimeMCP() error {
	l := s.runtimeMCP
	s.runtimeMCP = nil
	if l == nil {
		return nil
	}
	l.stopProfiling()
	if l.unregister != nil {
		l.unregister()
	}
	err := l.app.Shutdown()
	l.finishHistory()
	return err
}

func (s *session) agentDriving() bool {
	return s.runtimeMCP != nil && s.runtimeMCP.plugin.Playing()
}

// A look leaves normal Play alone. While a client holds the controls,
// only requested ticks may advance the preview. A release restores its
// previous pause mode. Never apply a late request to a new Play instance.
func (e *studio) pollRuntimeMCP() {
	l := e.runtimeMCP
	if l == nil {
		return
	}
	if l.preview != e.play || !e.canShareRuntime() {
		if err := e.stopRuntimeMCP(); err != nil {
			e.fail(err)
		}
		return
	}
	l.monitor.Frame(time.Now())
	// The previous tick is now visible in the published game view.
	e.captureReplay(l, false, nil)
	before, owned := l.app.Clock().Tick(), l.plugin.Playing()
	if err := l.app.Frame(0); err != nil {
		e.fail(errors.Join(err, e.stopRuntimeMCP()))
		return
	}
	if owned != l.plugin.Playing() {
		e.painted = image.Point{}
		if e.sim != nil {
			e.sim.keys, e.sim.leap = 0, false
		}
	}
	if !l.plugin.Playing() {
		l.restored = false
		return
	}
	if before == l.app.Clock().Tick() {
		return
	}
	input := l.controls.Step(l.app.Input().Snapshot(), core.InputCapture{})
	// The bridge ticks once to clear held input and refresh the picture
	// on rewind. The preview itself stays at the saved simulation tick.
	if l.restored {
		l.restored = false
		return
	}
	down := func(name string) bool { return input.Down&l.controls.Action(name) != 0 }
	l.buttons, l.keys = runtimeControls(down)
	l.driving = true
	e.advance(1)
	l.driving = false
	if e.play == nil {
		if err := e.stopRuntimeMCP(); err != nil {
			e.fail(err)
		}
	}
}

func runtimeControls(down func(string) bool) (buttons map2d.Input, keys uint8) {
	if down("right") != down("left") {
		if down("left") {
			keys |= walkLeft
			buttons |= map2d.Left
		} else {
			keys |= walkRight
			buttons |= map2d.Right
		}
	}
	if down("forward") {
		keys |= walkAhead
	}
	if down("back") {
		keys |= walkBack
	}
	if down("jump") {
		keys |= walkJump
		buttons |= map2d.Jump
	} else if down("drop") {
		buttons |= map2d.Drop
	}
	return buttons, keys
}

type runtimeSnapshot struct {
	runtimeplay.State
	Report *AgentReport `json:"report"`
}

func (e *studio) runtimeState() runtimeSnapshot {
	l := e.runtimeMCP
	s := runtimeplay.Observe(e.play.Store(), l.player, e.play.Scripts)
	s.Scene, s.Tick, s.Paused, s.Controlled = e.scene.Path, e.play.Tick, e.held, l.plugin.Playing()
	if e.playFlat {
		s.Mode = "2d"
	}
	if e.route != nil {
		r := e.route.Result()
		s.Goal, s.Fell, s.Ended = r.Reached, r.Fell, e.route.Done()
	}
	s.Fell = s.Fell || l.fell
	return runtimeSnapshot{State: s, Report: l.report}
}
