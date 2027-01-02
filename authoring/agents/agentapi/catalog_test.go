//go:build agentapi

package agentapi_test

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/store"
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

// The later pages of assets.list come from the listing of the first, until an
// asset call comes between or that listing is old.
func TestAssetPagesShareAListing(t *testing.T) {
	dir := t.TempDir()
	for i, name := range []string{"a.png", "b.png", "c.png"} {
		writeAsset(t, dir, name, id(i+1))
	}
	var late atomic.Int64
	h := newHarness(t, agentapi.Config{Tokens: reloadTokens(), AssetRoot: dir,
		Now: func() time.Time { return time.Now().Add(time.Duration(late.Load())) }}, store.NewPlugin())
	a := h.session("a", tokenA)
	total := func(offset, want int) {
		t.Helper()
		var res agent.AssetListResult
		a.ok(agent.MethodAssetsList, agent.AssetListParams{Offset: offset, Limit: 1}, &res)
		if res.Total != want {
			t.Errorf("the page at %d is one of %d assets, want %d", offset, res.Total, want)
		}
	}
	total(0, 3)
	writeAsset(t, dir, "d.png", id(4)) // by someone else
	total(1, 3)
	total(2, 3)
	total(0, 4)
	writeAsset(t, dir, "e.png", id(5))
	a.ok(agent.MethodAssetsMove, agent.AssetMoveParams{Asset: id(1), To: "z.png"}, nil)
	total(1, 5)
	writeAsset(t, dir, "f.png", id(6))
	total(1, 5)
	late.Store(int64(time.Minute))
	total(1, 6)
}
