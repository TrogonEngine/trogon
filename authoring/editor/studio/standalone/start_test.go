package standalone

import (
	"flag"
	"os"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/studio"
)

func TestAsksForProject(t *testing.T) {
	for _, c := range []struct {
		args []string
		asks bool
	}{{nil, true}, {[]string{"-atspi"}, true}, {[]string{"-project", "x"}, false}, {[]string{"-scene", "a.scene"}, false}, {[]string{"-atspi", "-recover"}, false}} {
		f := flag.NewFlagSet("studio", flag.ContinueOnError)
		f.Bool("atspi", false, "")
		f.Bool("recover", false, "")
		f.String("project", "", "")
		f.String("scene", "", "")
		if err := f.Parse(c.args); err != nil {
			t.Fatal(err)
		}
		if asksForProject(f, false) != c.asks || asksForProject(f, true) {
			t.Error(c.args)
		}
		if c.asks && len(c.args) > 0 && !slices.Equal(reopenArgs("dir", f), []string{"-project", "dir", "-atspi=true"}) {
			t.Error(reopenArgs("dir", f))
		}
	}
}

func TestStartPageLeavesNothing(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	var cfg studio.Config
	done, err := startPage(&cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.StartPage || cfg.Scenes == "" {
		t.Fatal(cfg)
	}
	done()
	if _, err := os.Stat(cfg.Project); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}
