package preview

import (
	"os"
	"testing"
)

func TestAbortedProfileIsNotPublished(t *testing.T) {
	dir := t.TempDir()
	stop, err := stageProfile(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := stop(false); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) > 0 {
		t.Fatal(entries, err)
	}
}
