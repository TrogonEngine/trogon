//go:build agentapi

package headless

import (
	"context"
	"image"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/simulation/physics"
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

// TestScreensStayInProject: the project's hook gets the tree of
// -agent-asset-root, and no link out of it.
func TestScreensStayInProject(t *testing.T) {
	project, outside := t.TempDir(), filepath.Join(t.TempDir(), "secret.screen")
	for _, name := range []string{filepath.Join(project, "hud.screen"), outside} {
		if err := os.WriteFile(name, []byte("Text { }"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	o := Options{Screen: func(_ context.Context, files fs.FS, name string, w, h int) (*image.RGBA, error) {
		if _, err := fs.ReadFile(files, name); err != nil {
			return nil, err
		}
		return image.NewRGBA(image.Rect(0, 0, w, h)), nil
	}}
	draw := screens(o, project)
	if img, err := draw(t.Context(), "hud.screen", 8, 4); err != nil || img.Rect != image.Rect(0, 0, 8, 4) {
		t.Errorf("hud.screen: %v, %v", img, err)
	}
	if err := os.Symlink(outside, filepath.Join(project, "link.screen")); err != nil {
		t.Log("no symbolic links:", err)
	} else if _, err := draw(t.Context(), "link.screen", 8, 4); err == nil {
		t.Error("a link out of the project was followed")
	}
	if _, err := screens(o, filepath.Join(project, "gone"))(t.Context(), "hud.screen", 8, 4); err == nil {
		t.Error("a project that is not there has screens")
	}
	if screens(o, "") != nil || screens(Options{}, project) != nil {
		t.Error("a host without a project or a hook offers screens")
	}
}

// game is a project's own plugin.
type game struct {
	core.BasePlugin
	id    string
	built int
}

func (g *game) ID() string            { return g.id }
func (g *game) Build(*core.App) error { g.built++; return nil }

// The host starts the plugins of the project, and leaves out one of its own
// that the project brings itself.
func TestAgentHostStartsPlugins(t *testing.T) {
	rules, own := &game{id: "game.rules"}, &game{id: physics.ID}
	h, err := startAgentHost(Options{Backend: gfx.BackendNull, Width: 64, Height: 36, Plugins: []core.Plugin{rules, own}}, agentHostConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.app.Shutdown(); err != nil {
		t.Error(err)
	}
	h.closeAll()
	if rules.built != 1 || own.built != 1 {
		t.Errorf("built %d and %d times, want once each", rules.built, own.built)
	}
}
