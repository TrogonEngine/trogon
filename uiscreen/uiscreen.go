// Package uiscreen is an open screen file of package ui/screen: the layout
// of any program, be it a game or not. The visual editor changes it, and the
// project journal keeps every change, so that a crash loses nothing.
package uiscreen

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/trogonengine/core"
	"github.com/trogonengine/editor/document"
	"github.com/trogonengine/ui/screen"
	"github.com/trogonengine/ui/screen/designer"
)

// Session is a screen being edited.
type Session struct {
	*designer.Editor

	root, name string
	journal    *document.TextJournal
	recorded   string  // the text the journal has
	template   string  // generated preview of an empty screen
	warned     *string // a change on the disk that Save has reported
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
	text, err := j.Text()
	if err != nil {
		return nil, errors.Join(err, j.Document().Close())
	}
	if o.Files == nil {
		o.Files = os.DirFS(filepath.Dir(filepath.Join(root, name)))
	}
	ed := designer.NewEditor(filepath.Base(name), text, o)
	base, err := j.BaseText()
	if err != nil {
		return nil, errors.Join(err, j.Document().Close())
	}
	ed.Saved(base)
	s := &Session{Editor: ed, root: root, name: name, journal: j, recorded: text}
	if strings.TrimSpace(text) == "" && !j.Document().Dirty() {
		s.template = ed.Text()
	}
	return s, nil
}

// Path returns the project-relative path.
func (s *Session) Path() string { return s.name }

// Edited excludes the untouched template generated for a missing screen.
// Previewing a project must never cause autosave to add a new screen.
func (s *Session) Edited() bool {
	return s.Dirty() && (s.template == "" || s.Text() != s.template || s.journal.Document().Dirty())
}

// Record writes the changes since the last call to the journal, as one step.
// Call it when a change is complete, not for every move of a drag.
func (s *Session) Record() error {
	if s.Text() == s.recorded || s.template != "" && !s.Edited() {
		return nil
	}
	if err := s.journal.Edit("Edit "+filepath.Base(s.name), s.Text()); err != nil {
		return err
	}
	s.recorded = s.Text()
	return nil
}

// Save writes the file. See [ErrChanged].
func (s *Session) Save() error { return s.save(true) }

// SaveAutomatic never acknowledges a warning or uses a previous confirmation.
func (s *Session) SaveAutomatic() error {
	if !s.Edited() {
		return nil
	}
	if err := s.Err(); err != nil {
		return err
	}
	return s.save(false)
}

func (s *Session) save(manual bool) error {
	path := filepath.Join(s.root, s.name)
	data, err := os.ReadFile(path)
	missing := errors.Is(err, fs.ErrNotExist)
	if err != nil && !missing {
		return err
	}
	disk, text := string(data), s.Text()
	if disk != s.SavedText() && disk != text {
		if !manual {
			return document.ErrExternal
		}
		if s.warned == nil || *s.warned != disk {
			s.warned = &disk
			return ErrChanged
		}
	}
	if manual {
		s.template = ""
	}
	if err := s.Record(); err != nil {
		return err
	}
	if err := s.journal.Save(text, func() error {
		if !missing && disk == text && !s.journal.Document().Dirty() {
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return err
		}
		return core.WriteFileAtomicChecked(path, []byte(text), func() error {
			now, err := os.ReadFile(path)
			if missing && errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			if missing || string(now) != disk {
				return document.ErrExternal
			}
			return nil
		})
	}); err != nil {
		return err
	}
	s.warned, s.template = nil, ""
	s.Saved(text)
	return nil
}

// Close closes the journal. Unsaved edits stay in it for recovery.
func (s *Session) Close() error { return s.journal.Document().Close() }

// FlushJournal records pending text for a restart without publishing the file.
func (s *Session) FlushJournal() error {
	if err := s.Record(); err != nil {
		return err
	}
	return s.journal.Document().RetryJournal()
}

// JournalDocument returns the recovery document for a coordinated discard on exit.
func (s *Session) JournalDocument() *document.Document { return s.journal.Document() }
