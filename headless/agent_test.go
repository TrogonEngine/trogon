//go:build agentapi

package headless

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/contracts/gfx"
)

func TestAgentHostStartupFailure(t *testing.T) {
	dir := t.TempDir()
	cfg := agentHostConfig{
		Socket:    filepath.Join(dir, "agent.sock"),
		TokenFile: filepath.Join(dir, "missing-tokens.json"),
		AuditFile: filepath.Join(dir, "audit.log"),
	}
	h, err := startAgentHost(Options{Backend: gfx.BackendNull, Width: 64, Height: 36}, cfg)
	if h != nil || err == nil || !strings.Contains(err.Error(), "missing-tokens.json") {
		t.Fatalf("expected token file error and no host, got host %p, error %v", h, err)
	}
}
