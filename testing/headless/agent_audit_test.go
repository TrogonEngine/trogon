//go:build agentapi

package headless

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
)

func TestOpenAudit(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, agentapi.AuditDir) + "/"
	w, err := openAudit(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := w.(*agentapi.AuditLog); !ok {
		t.Fatalf("directory opened as %T", w)
	}
	if _, err := w.Write([]byte("{}\n")); err != nil {
		t.Fatal(err)
	}
	w.Close()
	if _, err := os.Stat(filepath.Join(dir, "audit.log")); err != nil {
		t.Fatal(err)
	}
	// An existing directory without the slash is a directory too.
	if w, err = openAudit(filepath.Join(root, agentapi.AuditDir)); err != nil {
		t.Fatal(err)
	}
	w.Close()
	file := filepath.Join(root, "audit.jsonl")
	if w, err = openAudit(file); err != nil {
		t.Fatal(err)
	}
	if _, ok := w.(*os.File); !ok {
		t.Fatalf("file opened as %T", w)
	}
	w.Close()
}
