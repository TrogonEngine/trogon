package scenefmt

import (
	"fmt"
	"io"
	"os/exec"
	"strings"
)

// DriverName is the merge driver .gitattributes names for scenes and
// prefabs (docs/guides/scene-merge.md).
const DriverName = "trogon-scene"

// checkDriver reports a clone whose .gitattributes sends scenes or
// prefabs to the driver while git's config does not define it: git then
// falls back to a line merge without a warning (blueprint §13 acceptance,
// "missing setup detected"). It returns 0 when the setup is complete or
// unused, 1 when it is missing and 2 when git fails.
func checkDriver(dir string, stderr io.Writer) int {
	git := func(args ...string) (string, error) {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		b, err := cmd.Output()
		return strings.TrimSpace(string(b)), err
	}
	attrs, err := git("check-attr", "merge", "--", "x.scene", "x.prefab")
	if err != nil {
		fmt.Fprintf(stderr, "scenefmt: %s is not a git work tree: %v\n", dir, err)
		return 2
	}
	if !strings.Contains(attrs, ": merge: "+DriverName) {
		return 0
	}
	if driver, err := git("config", "--get", "merge."+DriverName+".driver"); err == nil && driver != "" {
		return 0
	}
	fmt.Fprintf(stderr, "scenefmt: .gitattributes uses merge=%s but git config does not define it; scenes would get line merges. Install it (docs/guides/scene-merge.md):\n"+
		"  git config merge.%s.driver \"scenefmt -merge %%O %%A %%B -path %%P\"\n", DriverName, DriverName)
	return 1
}
