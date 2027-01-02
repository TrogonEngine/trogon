package studioext

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
)

func TestOnlyPublishReviewedModules(t *testing.T) {
	pin := Source{Module: "github.com/example/tool", Version: "v1.2.3"}
	local := Source{Module: pin.Module, Dir: t.TempDir()}
	for _, test := range []struct {
		src         Source
		linked      string
		replacement string
		want        bool
	}{
		{pin, "v1.2.3", "", true},
		{pin, "v1.3.0", "", false},
		{pin, "v1.2.3", local.Dir, false},
		{pin, "", "", false},
		{local, "(devel)", "", true},
		{local, "v0.0.0", local.Dir, true},
		{local, "v1.2.3", "", false},
	} {
		var info debug.BuildInfo
		if test.linked != "" {
			dep := &debug.Module{Path: pin.Module, Version: test.linked}
			if test.replacement != "" {
				dep.Replace = &debug.Module{Path: test.replacement}
			}
			info.Deps = []*debug.Module{dep}
		}
		if err := verifyModules(&info, []Source{test.src}); (err == nil) != test.want {
			t.Errorf("%+v: %v", test, err)
		}
	}
}

func TestModuleChangedBeforeBuild(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/other\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	err := Build(t.Context(), filepath.Join(dir, "studio"), []Source{{Module: "example.com/reviewed", Dir: dir}}, &log)
	if err == nil || !strings.Contains(err.Error(), "module changed") || log.Len() != 0 {
		t.Fatal(err, log.String())
	}
}
