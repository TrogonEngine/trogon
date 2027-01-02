package standalone

import (
	"flag"
	"os"
	"os/exec"

	"github.com/trogonengine/trogon/authoring/editor/studio"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
)

// Flags that say how Studio runs and not what it opens. They go along to the
// project that is chosen on the start page.
var hostFlags = map[string]bool{"atspi": true, "atspi-actions": true}

// asksForProject reports whether the command line names nothing to open.
func asksForProject(flags *flag.FlagSet, resumed bool) bool {
	asks := !resumed && flags.NArg() == 0
	flags.Visit(func(f *flag.Flag) { asks = asks && hostFlags[f.Name] })
	return asks
}

// startPage points cfg at an empty project in a temporary folder and returns
// what removes it.
func startPage(cfg *studio.Config) (func(), error) {
	dir, err := os.MkdirTemp("", "trogon-studio-")
	if err != nil {
		return nil, err
	}
	done := func() { _ = os.RemoveAll(dir) }
	if err := project.Create(dir, ""); err != nil {
		done()
		return nil, err
	}
	cfg.StartPage, cfg.Project, cfg.Scenes, cfg.Screen = true, dir, project.FirstScene, ""
	return done, nil
}

// reopenArgs are the arguments for the same Studio with another project.
func reopenArgs(dir string, flags *flag.FlagSet) []string {
	args := []string{"-project", dir}
	flags.Visit(func(f *flag.Flag) {
		if hostFlags[f.Name] {
			args = append(args, "-"+f.Name+"="+f.Value.String())
		}
	})
	return args
}

// openProject runs Studio again for dir. One process holds one project: its
// window, journals and asset watchers are gone before the next one starts.
func openProject(dir string, flags *flag.FlagSet) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(self, reopenArgs(dir, flags)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}
