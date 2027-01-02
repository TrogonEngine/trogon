package studio

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/studio/internal/recovery"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/authoring/editor/workspace/merge"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

// rooms holds every open scene. The session's scene is the one in front.
type rooms struct {
	open   []*project.Scene
	picked map[string]uuid.UUID // selection of each scene, by path
	// A save waiting for explicit choices, and the choices made so far.
	conflict     *document.Conflict
	graphs       map[string]*graphPanel // by scene path, loaded on first view
	decisions    map[*document.Document]document.Resolution
	checkpointed bool
	sessions     recovery.Writer
	background   bool // journals and session written off the UI thread
	autosaves
}

// The first scene of -scene names the session.
func (e *studio) key() string { return strings.Split(e.path, ",")[0] }

func (e *studio) docs() []*document.Document {
	docs := make([]*document.Document, len(e.open))
	for i, s := range e.open {
		docs[i] = s.Document
	}
	return docs
}

// Automatic restore respects an explicitly different scene list. Only
// -recover and an update handoff can override it with the saved list.
func (e *studio) openRooms(a *core.App) error {
	root, err := filepath.Abs(e.root)
	if err != nil {
		return err
	}
	e.root = root
	if e.program != nil {
		return e.openCode(a)
	}
	// Read source before the first scene parse. A type unknown at parse
	// time would be kept as opaque JSON instead of editable fields.
	if err := e.readComponents(a); err != nil {
		return fmt.Errorf("Go components: %w", err)
	}
	names := strings.Split(e.path, ",")
	state := project.Session{SchemaVersion: 1, Open: names, Active: names[0]}
	restored := false
	if e.recover || e.prefs != nil && e.prefs.RestoreSession {
		s, err := project.ReadSession(e.root, e.key())
		if err == nil && (e.recover || e.keepTabs || strings.Join(s.Open, ",") == e.path) {
			if !e.recover {
				s = lastTabs(e.root, s, state)
			}
			state, restored = s, true
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		// A first-time edit can have a journal even without session metadata.
		e.recover = true
	}
	e.open, err = project.OpenSession(a, e.root, state, document.Recovery{Replay: e.recover})
	if err != nil {
		return err
	}
	e.picked = map[string]uuid.UUID{}
	for name, r := range state.Rooms {
		e.picked[name] = r.Selected
	}
	e.activate(state.Active)
	e.status = e.readyStatus()
	if restored {
		e.status = "Restored session    /    " + state.Active
	}
	for _, s := range e.open {
		c, err := s.Document.RecoveryConflict()
		if err != nil {
			e.status = s.Path + ": " + err.Error()
		}
		if c != nil {
			e.ask(c)
			break
		}
	}
	return nil
}

// activate brings the scene called name to the front with its selection.
func (e *studio) activate(name string) {
	for _, s := range e.open {
		if s.Path == name {
			if e.scene != nil && len(e.nodes) > 0 {
				e.picked[e.scene.Path] = e.current().id
			}
			id, known := e.picked[name]
			e.keepCamera()
			e.scene, e.selected = s, 0
			if known && id == (uuid.UUID{}) {
				e.selectNone()
			}
			e.graph = e.graphFor(s.Document, s.Path)
			e.refresh(e.picked[name])
			e.recallCamera()
			return
		}
	}
}

// nextRoom cycles the scene in front and returns its selected entity.
func (e *studio) nextRoom() uuid.UUID {
	for i, s := range e.open {
		if s == e.scene {
			e.activate(e.open[(i+1)%len(e.open)].Path)
			break
		}
	}
	e.status = "Scene    /    " + e.scene.Path
	return e.current().id
}

// navigate undoes or redoes the latest step of any open scene, in commit
// order, and brings that scene to the front.
func (e *studio) navigate(redo bool) (uuid.UUID, error) {
	revs := make([]uint64, len(e.open))
	for i, s := range e.open {
		revs[i] = s.Document.Revision()
	}
	if err := document.Navigate(e.docs(), redo); err != nil {
		return e.current().id, err
	}
	for i, s := range e.open {
		if s != e.scene && s.Document.Revision() != revs[i] {
			e.activate(s.Path)
			break
		}
	}
	return e.current().id, nil
}

// save asks for explicit choices when scene edits conflict.
func (e *studio) save() {
	if e.program != nil {
		e.status = document.ErrPreview.Error()
		return
	}
	err := e.saveAll(false)
	if c, ok := errors.AsType[*document.Conflict](err); ok {
		e.design.on, e.char.on = false, false
		e.ask(c)
		return
	}
	if err != nil {
		e.saveFailed(err)
	}
}

// saveAll includes inactive views. Only an explicit save can confirm a disk
// conflict or write a separate look draft. It first waits for an autosave
// in flight.
func (e *studio) saveAll(automatic bool) error {
	e.waitSave()
	if err := document.SaveResolved(e.docs(), e.decisions); err != nil {
		return err
	}
	return e.saveViews(automatic, true)
}

// saveViews saves the character and the screen once the scenes are saved.
// Without scenesSaved an autosave wrote the scenes while edits went on:
// those stay for its next round.
func (e *studio) saveViews(automatic, scenesSaved bool) error {
	e.conflict, e.decisions = nil, nil
	if c := e.char.ed; c != nil && c.Dirty() {
		if err := c.Save(); err != nil {
			return fmt.Errorf("%s: %w", c.Path(), err)
		}
	}
	if s := e.design.s; s != nil && (s.Edited() || !automatic && e.design.on) {
		save := s.SaveAutomatic
		if !automatic {
			if err := s.WriteLook(); err != nil {
				return err
			}
			save = s.Save
		}
		if err := save(); err != nil {
			return fmt.Errorf("%s: %w", s.Path(), err)
		}
	}
	draft := e.design.s != nil && e.design.s.Edited() || e.char.ed != nil && e.char.ed.Dirty()
	if draft || scenesSaved && e.unsaved() {
		return errors.New("finish the open draft before saving")
	}
	e.status = "Saved    /    " + e.openNames()
	if !automatic && e.design.on {
		e.checkDesign()
	} else if e.char.on {
		e.status = "Saved    /    " + e.char.ed.Path()
	}
	return nil
}

func (e *studio) ask(c *document.Conflict) {
	e.conflict = c
	for _, s := range e.open {
		if s.Document == c.Document {
			e.activate(s.Path)
		}
	}
	e.prompt()
}

func undecided(c *document.Conflict) int {
	for i, f := range c.Fields {
		if c.Resolution.Choices[f.Path] == "" {
			return i
		}
	}
	return -1
}

func (e *studio) prompt() {
	c := e.conflict
	i := undecided(c)
	if i < 0 {
		e.conflict = nil
		return
	}
	f := c.Fields[i]
	value := func(v []byte) string {
		var b bytes.Buffer
		if json.Compact(&b, v) != nil || b.Len() == 0 {
			return "none"
		}
		return b.String()
	}
	e.status = fmt.Sprintf("Disk changed %s %s (%d of %d)    /    1  Keep mine %s    2  Keep disk %s    Ctrl+1/2  All    Esc  Later",
		e.scene.Path, f.Path, i+1, len(c.Fields), value(f.Ours), value(f.Theirs))
}

// choose takes one side for the open conflict: 1 keeps the editor's value,
// 2 the disk's, with Ctrl for every field. Esc leaves both versions as
// they are. The save resumes once every field has a choice.
func (e *studio) choose(key platform.Key, ctrl bool) {
	c := e.conflict
	i := undecided(c)
	if i < 0 {
		e.conflict = nil
		return
	}
	var side merge.Side
	switch key {
	case platform.Key1:
		side = merge.Ours
	case platform.Key2:
		side = merge.Theirs
	case platform.KeyEscape:
		e.conflict, e.decisions = nil, nil
		e.status = "Not saved    /    Both versions kept, Ctrl+S to choose"
		return
	default:
		e.prompt()
		return
	}
	if ctrl {
		c.Choose(side)
	} else {
		c.Resolution.Choices[c.Fields[i].Path] = side
	}
	if undecided(c) >= 0 {
		e.prompt()
		return
	}
	if e.decisions == nil {
		e.decisions = map[*document.Document]document.Resolution{}
	}
	e.decisions[c.Document] = c.Resolution
	// Keep the choices for another save attempt, but close the completed
	// prompt even if disk publication fails.
	e.conflict = nil
	e.save()
}

// checkpoint records the open scenes, the one in front and the selections
// for -recover. Play records nothing: its selection and changes belong to
// the running copy.
//
// In the window both the journals and the session are written in the
// background (see startWriters): a crash loses at most the edits of the
// last journal group commit, about 100 ms, and the selection or scene
// switch of the session write in flight. While the disk refuses writes
// the journals keep their records in memory and retry each second; the
// status line reports it. Save, close, Discard and a restart for an update
// wait for both.
func (e *studio) checkpoint() error {
	if e.play != nil || e.program != nil {
		return nil
	}
	dirty := e.checkpointed || e.prefs != nil && e.prefs.RestoreSession
	for _, s := range e.open {
		dirty = dirty || s.Document.Dirty()
	}
	if !dirty {
		return nil
	}
	err := e.sessions.Request(e.root, e.key(), e.sessionState())
	e.checkpointed = e.checkpointed || err == nil
	return err
}

// writeSession writes the session now, on the caller's goroutine.
func (e *studio) writeSession() error {
	if e.program != nil {
		return nil
	}
	if err := e.sessions.Write(e.root, e.key(), e.sessionState()); err != nil {
		return err
	}
	e.checkpointed = true
	return nil
}

func (e *studio) sessionState() project.Session {
	if len(e.nodes) > 0 {
		e.picked[e.scene.Path] = e.current().id
	}
	s := project.Session{SchemaVersion: 1, Active: e.scene.Path, Rooms: map[string]project.Room{}}
	for _, r := range e.open {
		s.Open = append(s.Open, r.Path)
		if id := e.picked[r.Path]; id != (uuid.UUID{}) {
			s.Rooms[r.Path] = project.Room{Selected: id}
		}
	}
	return s
}

// startWriters moves the journal records of the open scenes and the
// recovery session off the UI thread onto g: an edit then costs no fsync
// there. Studio calls it in its window, where it owns its task groups.
func (e *studio) startWriters(g *core.TaskGroup) error {
	for _, s := range e.open {
		if err := s.Document.StartJournalWriter(g); err != nil {
			return fmt.Errorf("%s: %w", s.Path, err)
		}
	}
	e.background, e.saveGroup = true, g
	return e.sessions.Start(g)
}

// journalFailure is the first background journal write that failed and
// has not succeeded on retry since.
func (e *studio) journalFailure() error {
	if !e.background {
		return nil // an edit returns its own write's error
	}
	for _, s := range e.open {
		if _, _, err := s.Document.JournalStatus(); err != nil {
			return fmt.Errorf("%s: %w", s.Path, err)
		}
	}
	return nil
}
