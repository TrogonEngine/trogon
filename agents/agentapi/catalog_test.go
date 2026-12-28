//go:build agentapi

package agentapi_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/agents/agentapi"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/agent"
	"github.com/trogonengine/trogon/core/store"
)

// A model names its picture by path: a move corrects it, and the picture
// cannot go while the model uses it.
func TestAssetsLinkedByPath(t *testing.T) {
	dir := t.TempDir()
	writeAsset(t, dir, "skin.png", id(1))
	model := filepath.Join(dir, "kit.gltf")
	if err := os.WriteFile(model, []byte(`{"asset":{"version":"2.0"},"images":[{"uri":"skin.png"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	writeAsset(t, dir, "kit.gltf", id(2))
	if err := os.Mkdir(filepath.Join(dir, "tex"), 0o700); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, agentapi.Config{Tokens: reloadTokens(), AssetRoot: dir}, store.NewPlugin())
	a := h.session("a", tokenA)
	for range 2 { // the second time it is there already
		var moved agent.AssetEntry
		a.ok(agent.MethodAssetsMove, agent.AssetMoveParams{Asset: id(1), To: "tex/skin.png"}, &moved)
		if data, err := os.ReadFile(model); err != nil || moved.Path != "tex/skin.png" || !strings.Contains(string(data), `"uri":"tex/skin.png"`) {
			t.Fatal(moved, string(data), err)
		}
	}
	a.fail(agent.MethodAssetsDelete, agent.AssetDeleteParams{Asset: id(1), Path: "tex/skin.png"}, core.CodeConflict)
	a.ok(agent.MethodAssetsDelete, agent.AssetDeleteParams{Asset: id(2), Path: "kit.gltf"}, nil)
	a.ok(agent.MethodAssetsDelete, agent.AssetDeleteParams{Asset: id(1), Path: "tex/skin.png"}, nil)
}
