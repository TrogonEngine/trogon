package project

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core"
)

// Session is where the user was in an editor with several scenes open:
// the scenes, the one in front and the hierarchy selection of each. It
// holds no scene data. Edits live in each document's journal and replay
// against their own base (see document.Recovery), so a session never
// writes a scene.
type Session struct {
	SchemaVersion int             `json:"schema_version"`
	Open          []string        `json:"open"`
	Active        string          `json:"active"`
	Rooms         map[string]Room `json:"rooms,omitempty"`
}

// Room is the hierarchy state of one open scene.
type Room struct {
	Selected uuid.UUID `json:"selected,omitzero"`
}

func (s Session) check() error {
	if s.SchemaVersion != 1 || len(s.Open) == 0 || !slices.Contains(s.Open, s.Active) {
		return errors.New("invalid editor session")
	}
	for i, name := range s.Open {
		if path.Ext(name) != ".scene" || !filepath.IsLocal(name) || slices.Contains(s.Open[:i], name) {
			return fmt.Errorf("invalid editor session scene %q", name)
		}
	}
	for name := range s.Rooms {
		if !slices.Contains(s.Open, name) {
			return fmt.Errorf("editor session state for a closed scene %q", name)
		}
	}
	return nil
}

// SessionPath names the session of the editor launched with key, such as
// its first scene, under root/.engine/sessions.
func SessionPath(root, key string) string {
	return filepath.Join(root, ".engine", "sessions", fmt.Sprintf("%x.json", sha256.Sum256([]byte(filepath.Clean(key)))))
}

// WriteSession replaces the session atomically. Write it after the
// journals of the edits it refers to; an entity it selects that replay did
// not restore is ignored.
func WriteSession(root, key string, s Session) error {
	if err := s.check(); err != nil {
		return err
	}
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	p := SessionPath(root, key)
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		return err
	}
	return core.WriteFileAtomic(p, data)
}

// ReadSession reads the session WriteSession left for key. It wraps
// os.ErrNotExist when there is none.
func ReadSession(root, key string) (Session, error) {
	var s Session
	data, err := os.ReadFile(SessionPath(root, key))
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return s, err
	}
	return s, s.check()
}

// OpenSession opens the scenes of s in order, replaying their journals as
// recovery says. Recovery stops at the first scene that fails, and the
// scenes already open are closed again. A replayed scene that also changed
// on disk is left pending: see document.Document.RecoveryConflict.
func OpenSession(app *core.App, root string, s Session, recovery document.Recovery) ([]*Scene, error) {
	if err := s.check(); err != nil {
		return nil, err
	}
	scenes := make([]*Scene, 0, len(s.Open))
	for _, name := range s.Open {
		sc, err := Open(app, root, name, recovery)
		if err != nil {
			for _, open := range scenes {
				err = errors.Join(err, open.Document.Close())
			}
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		scenes = append(scenes, sc)
	}
	return scenes, nil
}
