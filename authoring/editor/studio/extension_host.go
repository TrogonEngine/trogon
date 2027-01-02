package studio

import (
	"errors"
	"path/filepath"

	"github.com/trogonengine/trogon/authoring/editor/studioext"
)

// ExtensionHost comes from the standalone executable. Projects cannot choose
// plugin code, a cache location or the program that resumes the session.
type ExtensionHost struct {
	Cache   string
	Sources []studioext.Source
	Prepare func(studioext.Installation, Resume) error
}

func (e *studio) canManageExtensions() error {
	if e.extensions == nil || e.extensions.Prepare == nil || !filepath.IsAbs(e.extensions.Cache) {
		return errors.New("open the standalone Studio to manage extensions")
	}
	if err := e.canNewComponent(); err != nil {
		return err
	}
	if e.flow.build.running() {
		return errors.New("finish the game build first")
	}
	return e.canSwitchScene()
}

// Save and release the same state as a normal Studio update. The child waits
// for this app to shut down before opening its journals and asset watchers.
func (e *studio) switchExtensions(build studioext.Installation) error {
	if err := e.canManageExtensions(); err != nil {
		return err
	}
	if e.busy() {
		return errors.New("finish the active edit or resolve the conflict first")
	}
	if err := e.saveAll(true); err != nil {
		return err
	}
	state, err := e.snapshot()
	if err != nil {
		return err
	}
	if err = e.extensions.Prepare(build, state); err != nil {
		return err
	}
	e.restart = nil
	e.extensions = nil
	e.view.w.App().RequestQuit()
	return nil
}
