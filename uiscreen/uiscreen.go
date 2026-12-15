// Package uiscreen is an open screen file of package ui/screen: the layout
// of any program, be it a game or not. The visual editor changes it, and the
// project journal keeps every change, so that a crash loses nothing.
package uiscreen

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/gogpu/ui/screen"
	"github.com/gogpu/ui/screen/designer"
	"github.com/trogonengine/core"
	"github.com/trogonengine/editor/document"
)

// Session is a screen being edited.
type Session struct {
	*designer.Editor

	root, name string
	journal    *document.TextJournal
	recorded   string          // the text the journal has
	draft      *document.Draft // the look in it that was not saved
	kept       *document.Draft // one that does not open, for another time
	warned     string          // a change on the disk that Save has reported
}

// ErrChanged means that somebody else has changed the file since it was
// opened or saved. Saving again replaces that change.
var ErrChanged = errors.New("the file has changed on the disk    /    save again to replace it")

// Open opens a screen file relative to root; one that does not exist is
// created when it is saved. o may leave out Files, which is the folder of the
// file: forms and pictures are there. With recovery.Replay it brings back the edits
// that a crash left unsaved; without it, such edits are an error wrapping
// [document.ErrRecovery].
func Open(app *core.App, root, name string, o screen.Options, recovery document.Recovery) (*Session, error) {
	if filepath.Ext(name) != screen.Ext || !filepath.IsLocal(name) {
		return nil, errors.New("expected a project-relative .screen path")
	}
	name = filepath.Clean(name)
	data, err := os.ReadFile(filepath.Join(root, name))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	disk := string(data)
	j, err := document.OpenTextJournal(app, root, name, disk, recovery)
	if err != nil {
		return nil, err
	}
	text, draft, err := j.Text()
	if err != nil {
		return nil, errors.Join(err, j.Document().Close())
	}
	if o.Files == nil {
		o.Files = os.DirFS(filepath.Dir(filepath.Join(root, name)))
	}
	ed := designer.NewEditor(filepath.Base(name), text, o)
	ed.Saved(disk)
	ed.WriteFile = designer.Folder(filepath.Dir(filepath.Join(root, name)))
	s := &Session{Editor: ed, root: root, name: name, journal: j, recorded: text, draft: draft}
	if draft != nil && ed.ResumeLook(designer.LookDraft(*draft)) != nil { // the editor says why
		s.kept = draft
	}
	return s, nil
}

// Path returns the project-relative path.
func (s *Session) Path() string { return s.name }

// Record writes the changes since the last call to the journal, as one step: those
// of the screen, and those of a look that is being changed. Call it when a change
// is complete, not for every move of a drag.
func (s *Session) Record() error {
	draft := s.kept
	if d, ok := s.LookDraft(); ok {
		now := document.Draft(d)
		draft = &now
	}
	same := (draft == nil) == (s.draft == nil) && (draft == nil || *draft == *s.draft)
	if s.Text() == s.recorded && same {
		return nil
	}
	if err := s.journal.Edit("Edit "+filepath.Base(s.name), s.Text(), draft); err != nil {
		return err
	}
	had := s.draft != nil
	s.recorded, s.draft = s.Text(), draft
	if had && !s.Dirty() {
		// The look was saved or given up, and there is nothing left to recover.
		if err := s.journal.Save(s.Text(), s.unchanged); !errors.Is(err, ErrChanged) {
			return err
		}
	}
	return nil
}

// unchanged reports an error if the file does not hold the text.
func (s *Session) unchanged() error {
	data, err := os.ReadFile(filepath.Join(s.root, s.name))
	if err == nil && string(data) != s.Text() {
		err = ErrChanged
	}
	return err
}

// Save writes the look that is being changed, if there is one, and the file. See
// [ErrChanged].
func (s *Session) Save() error {
	if err := s.WriteLook(); err != nil {
		return err
	}
	path := filepath.Join(s.root, s.name)
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if disk := string(data); disk != s.SavedText() && disk != s.Text() && disk != s.warned {
		s.warned = disk
		return ErrChanged
	}
	// What is saved has no draft. One that does not open comes after it again.
	kept := s.kept
	s.kept = nil
	err = s.Record()
	s.kept = kept
	if err != nil {
		return err
	}
	text := s.Text()
	if err := s.journal.Save(text, func() error { return publish(path, text) }); err != nil {
		return err
	}
	s.warned = ""
	s.Saved(text)
	if kept != nil {
		return s.Record()
	}
	return nil
}

// publish writes beside the file and renames it into place.
func publish(path, text string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp.*")
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	if err = errors.Join(err, f.Chmod(0o644), f.Sync(), f.Close()); err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	return nil
}

// Close closes the journal. Unsaved edits stay in it for recovery.
func (s *Session) Close() error { return s.journal.Document().Close() }
