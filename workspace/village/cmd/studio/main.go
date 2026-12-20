// Command studio opens Studio with Pineford's campaign page installed.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"runtime"

	"github.com/trogonengine/core"
	"github.com/trogonengine/editor/extension"
	"github.com/trogonengine/editor/project"
	"github.com/trogonengine/editor/studio"
	"github.com/trogonengine/village/campaign"
)

type provider struct{ core.BasePlugin }

func (provider) ID() string              { return campaign.ID }
func (provider) Build(a *core.App) error { return extension.Settings(a).Register(campaign.Page()) }

func run() error {
	dir := flag.String("project", ".", "directory holding trogon.project.json")
	scene := flag.String("scene", "scenes/campaign.scene", "project-relative Studio scene")
	profile := flag.String("profile", "", "existing named setup to edit")
	flag.Parse()
	shared, err := project.ReadProfile(*dir, *profile)
	if err != nil {
		return err
	}
	prefs := studio.DefaultSettings()
	return studio.Run(context.Background(), studio.Config{Project: *dir, Scenes: *scene, Settings: &prefs, Profile: *profile, ProjectSettings: shared, Plugins: []core.Plugin{provider{}}})
}

func main() {
	runtime.LockOSThread()
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "Pineford Studio:", err)
		os.Exit(1)
	}
}
