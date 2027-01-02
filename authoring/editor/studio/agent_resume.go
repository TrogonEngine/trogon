package studio

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

const maxPreviewTicks = 36000

// Record effective game input, never keyboard events or the contents of
// widgets. Re-simulation rebuilds contacts and private script state.
type previewInput struct {
	Agent   bool        `json:"agent,omitempty"`
	Buttons map2d.Input `json:"buttons,omitempty"`
	Keys    uint8       `json:"keys,omitempty"`
	Free    bool        `json:"free,omitempty"`
	Leap    bool        `json:"jump,omitempty"`
	Yaw     float32     `json:"yaw,omitempty"`
	Pitch   float32     `json:"pitch,omitempty"`
}

type savedPoint struct {
	Scene  string
	Name   string
	Flat   bool
	Camera project.Camera
	Input  []previewInput
	Digest string
}

func (e *studio) previewDigest() string {
	h := sha256.New()
	h.Write(world.AppendWorld(nil, e.play.Store(), core.SnapshotPersist))
	if e.play.Scripts != nil {
		fmt.Fprintf(h, "scripts:%x", e.play.Scripts.StateDigest())
	}
	if e.route != nil {
		fmt.Fprintf(h, "route:%x", e.route.Result().Hash)
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func pointFiles(dir string) []string {
	files, _ := os.ReadDir(dir)
	var names []string
	for _, f := range files {
		if f.Type().IsRegular() && strings.HasSuffix(f.Name(), ".point") {
			names = append(names, filepath.Join(dir, f.Name()))
		}
	}
	slices.Reverse(names)
	return names
}

func (e *studio) keepCheckpoint(label string) error {
	if !e.canShareRuntime() || e.playFlat != e.flat || e.scene.Document.Dirty() || len(e.byHand) > 0 || e.editedRun || uint64(len(e.tape)) != e.play.Tick {
		return errors.New("persistent checkpoints need a saved scene, no live edits and at most 36000 recorded ticks")
	}
	dir, err := e.runtimeCache("checkpoints")
	if err != nil {
		return err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	p := savedPoint{Scene: e.scene.Path, Name: label, Flat: e.playFlat, Camera: e.view.camera3D(), Input: e.tape, Digest: e.previewDigest()}
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	file := filepath.Join(dir, fmt.Sprintf("%019d.point", time.Now().UnixNano()))
	if err = core.WriteFileAtomic(file, b); err != nil {
		return err
	}
	files := pointFiles(dir)
	for _, old := range files[min(len(files), 16):] {
		if err = os.Remove(old); err != nil {
			return err
		}
	}
	return nil
}

func readPoint(file string) (savedPoint, error) {
	var p savedPoint
	fi, err := os.Lstat(file)
	if err != nil {
		return p, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > 8<<20 {
		return p, errors.New("invalid saved checkpoint")
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return p, err
	}
	if json.Unmarshal(b, &p) != nil || len(p.Input) > maxPreviewTicks || len(p.Digest) != 64 {
		return savedPoint{}, errors.New("invalid saved checkpoint")
	}
	return p, nil
}

func (e *studio) resumePoint(p savedPoint) error {
	if e.play != nil || e.scene == nil || p.Scene != e.scene.Path || e.scene.Document.Dirty() || e.game.dir != "" || e.layout != nil || e.char.on || e.program != nil || e.script != nil {
		return errors.New("open the saved checkpoint scene and stop Play first")
	}
	e.closeSheet()
	if p.Flat != e.flat {
		e.execute(keyFlat, false)
	}
	e.execute(keyPlay, false)
	if e.play == nil {
		return errors.New("the scene did not start")
	}
	e.hold(true)
	ok := false
	defer func() {
		e.restoring = nil
		if !ok {
			_ = e.toggle()
			e.endSim()
			e.refresh(e.current().id)
			e.redraw()
		}
	}()
	for i := range p.Input {
		e.restoring = &p.Input[i]
		if err := e.play.Step(); err != nil {
			return err
		}
		e.ticked()
		e.follow()
	}
	if e.previewDigest() != p.Digest {
		return errors.New("the scene or its behavior changed. Checkpoint replay diverged")
	}
	e.tape = p.Input
	e.view.setCamera3D(p.Camera)
	e.refresh(e.current().id)
	e.redraw()
	e.status = fmt.Sprintf(e.say("Restored checkpoint %s"), p.Name)
	ok = true
	return nil
}

func (e *studio) pointsRow() sheetRow {
	return sheetRow{id: "checkpoints", label: "Saved checkpoints", icon: "save", do: func() {
		s := &sheet{name: "agent-points", title: "Saved checkpoints", back: e.openAgentPlaytest}
		s.foot = []popupItem{{action{label: "Back", key: "Esc"}, s.back}}
		dir, err := e.runtimeCache("checkpoints")
		var rows []sheetRow
		if err == nil {
			for _, file := range pointFiles(dir) {
				point, err := readPoint(file)
				if err != nil || point.Scene != e.scene.Path {
					continue
				}
				mode := "3D"
				if point.Flat {
					mode = "2D"
				}
				fi, err := os.Stat(file)
				if err != nil {
					continue
				}
				title := point.Name + "    /    " + mode + "    /    " + fi.ModTime().Local().Format(time.DateTime)
				rows = append(rows, sheetRow{label: title, raw: true, icon: "play", note: fmt.Sprintf(e.say("Tick %d"), len(point.Input)), do: func() {
					if err := e.resumePoint(point); err != nil {
						e.fail(err)
					}
				}})
			}
		}
		if len(rows) == 0 {
			rows = textRows(e.say("Save a checkpoint during a shared Play session."))
		}
		s.rows = func(string) []sheetRow { return rows }
		e.showSheet(s)
	}}
}
