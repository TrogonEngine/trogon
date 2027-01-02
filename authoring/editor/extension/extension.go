// Package extension lets plugins add settings pages and commands that an editor shows and
// runs. A plugin registers in Build; the editor that owns the window lists
// the commands and passes the active document and selection to the one the
// user picks.
package extension

import (
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core"
)

// Context is what a command acts on.
type Context struct {
	// Document is the scene being edited. An edit made through it is one
	// step of the editor's normal undo.
	Document *document.Document
	// Selection lists the selected entities in the editor's selection order.
	Selection []uuid.UUID
}

// Command is one entry in an editor's extension menu.
type Command struct {
	ID    string // stable and unique, such as "example.distribute"
	Label string // shown to the user
	Run   func(Context) error
}

// Registry holds the commands of one app in registration order.
type Registry struct{ commands []Command }

// Commands returns the app's registry, creating it on first use. Like other
// resources, call it on the goroutine that drives the app.
func Commands(app *core.App) *Registry {
	r, ok := app.Resource[*Registry]()
	if !ok {
		r = &Registry{}
		app.SetResource(r)
	}
	return r
}

// Register adds c. It rejects a command without an ID, a label or a Run
// function, and an ID that is already registered.
func (r *Registry) Register(c Command) error {
	if c.ID == "" || c.Label == "" || c.Run == nil {
		return errors.New("extension: a command needs an ID, a label and a Run function")
	}
	if _, ok := r.find(c.ID); ok {
		return fmt.Errorf("extension: command %q is already registered", c.ID)
	}
	r.commands = append(r.commands, c)
	return nil
}

// List returns the commands in the order they were registered.
func (r *Registry) List() []Command { return slices.Clone(r.commands) }

// Run calls the command registered as id and returns its error.
func (r *Registry) Run(id string, c Context) error {
	cmd, ok := r.find(id)
	if !ok {
		return fmt.Errorf("extension: no command %q", id)
	}
	return cmd.Run(c)
}

func (r *Registry) find(id string) (Command, bool) {
	i := slices.IndexFunc(r.commands, func(c Command) bool { return c.ID == id })
	if i < 0 {
		return Command{}, false
	}
	return r.commands[i], true
}
