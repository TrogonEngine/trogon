package extension

import (
	"errors"
	"fmt"
	"image"
	"slices"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

// Workspace registers a full-window tool. Open is called once per visit
// and owns its controls and canvas until the panel closes.
type Workspace struct {
	ID, Label string
	Open      func(Context) (*Panel, error)
}

// Panel runs on the Studio thread. Canvas receives the logical dimensions
// and returns a picture to fit them. Stroke coordinates use the same space.
// Tick requests a redraw by returning true. Close releases optional resources.
type Panel struct {
	Note     string
	Controls func() []Control
	Canvas   func(size image.Point) *image.RGBA
	Stroke   func(at image.Point, first bool) error
	Tick     func(time.Time) bool
	Close    func()
}

// Control is a heading when both callbacks are nil, a button with Run,
// or an editable value with Set. Studio displays errors beside the controls.
type Control struct {
	Label, Value, Hint, Disabled string
	Run                          func() error
	Set                          func(string) error
}

type WorkspaceRegistry struct{ list []Workspace }

func Workspaces(app *core.App) *WorkspaceRegistry {
	r, ok := app.Resource[*WorkspaceRegistry]()
	if !ok {
		r = &WorkspaceRegistry{}
		app.SetResource(r)
	}
	return r
}

func (r *WorkspaceRegistry) Register(w Workspace) error {
	if w.ID == "" || w.Label == "" || w.Open == nil {
		return errors.New("an extension workspace needs an ID, label and Open function")
	}
	if slices.ContainsFunc(r.list, func(v Workspace) bool { return w.ID == v.ID }) {
		return fmt.Errorf("workspace %q already registered", w.ID)
	}
	r.list = append(r.list, w)
	return nil
}
func (r *WorkspaceRegistry) List() []Workspace { return slices.Clone(r.list) }
