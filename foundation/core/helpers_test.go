package core_test

import (
	"github.com/trogonengine/trogon/foundation/core"
)

// journal records lifecycle calls in the order they happen.
type journal struct{ events []string }

func (j *journal) add(event string) {
	if j != nil {
		j.events = append(j.events, event)
	}
}

// fake is a configurable test plugin. It embeds BasePlugin to prove that
// embedding yields a complete Plugin.
type fake struct {
	core.BasePlugin
	id                         string
	provides, requires, after  []core.Capability
	buildErr, initErr, stopErr error
	j                          *journal
	onBuild, onInit            func(*core.App) error
}

var _ core.Plugin = (*fake)(nil)

func (f *fake) ID() string                       { return f.id }
func (f *fake) Provides() []core.Capability      { return f.provides }
func (f *fake) Requires() []core.Capability      { return f.requires }
func (f *fake) OptionalAfter() []core.Capability { return f.after }

func (f *fake) Build(app *core.App) error {
	f.j.add("build:" + f.id)
	if f.onBuild != nil {
		if err := f.onBuild(app); err != nil {
			return err
		}
	}
	return f.buildErr
}

func (f *fake) Init(app *core.App) error {
	f.j.add("init:" + f.id)
	if f.onInit != nil {
		if err := f.onInit(app); err != nil {
			return err
		}
	}
	return f.initErr
}

func (f *fake) Shutdown(*core.App) error {
	f.j.add("shutdown:" + f.id)
	return f.stopErr
}

// caps converts strings to capabilities.
func caps(names ...string) []core.Capability {
	out := make([]core.Capability, len(names))
	for i, n := range names {
		out[i] = core.Capability(n)
	}
	return out
}

// ids returns the IDs of plugins in order.
func ids(ps []core.Plugin) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.ID()
	}
	return out
}
