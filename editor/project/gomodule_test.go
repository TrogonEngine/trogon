package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A go.work around the checkout counts only if it uses the checkout.
func TestWorkspaceOfOtherWork(t *testing.T) {
	root := t.TempDir()
	checkout := filepath.Join(root, "engine")
	for _, c := range []struct {
		uses string
		want bool
	}{{"./other", false}, {"./engine\n\t./other", true}} {
		if err := os.WriteFile(filepath.Join(root, "go.work"), []byte("go 1.27.0\n\nuse (\n\t"+c.uses+"\n)\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		work, _, err := workspace(checkout)
		if err != nil || !strings.Contains(string(work), filepath.ToSlash(checkout)) || strings.Contains(string(work), "other") != c.want {
			t.Errorf("%s: %v\n%s", c.uses, err, work)
		}
	}
}
