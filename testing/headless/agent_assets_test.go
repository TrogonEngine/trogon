//go:build agentapi

package headless

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	contractassets "github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// The meshes of -agent-assets have their own bounds, also when they are baked
// after the host started.
func TestAgentAssetBounds(t *testing.T) {
	dir := t.TempDir()
	call := serveAgent(t, Options{Backend: gfx.BackendNull, Width: 64, Height: 36}, agentHostConfig{Lite: true, AssetDir: dir})
	call(agent.MethodWorldCreate, `{"world":"edit:x"}`, &struct{}{})
	guid := contractassets.GUID(uuid.MustParse("c3c4a1e8-a878-4455-bb15-7258af723729"))
	call(agent.MethodCmdBatch, fmt.Sprintf(`{"world":"edit:x","commands":[{"op":"spawn","entity":"c3c4a1e8-a878-4455-bb15-7258af723700","components":{"world.transform":{"position":[0,0,0],"rotation":[0,0,0,1],"scale":[1,1,1]},"gfx.mesh_instance":{"mesh":%q}}}]}`, guid), &struct{}{})
	found := func() int {
		t.Helper()
		var res agent.EntityFindResult
		call(agent.MethodEntityFind, `{"world":"edit:x","bounds":{"min":[4,0,0],"max":[4.5,1,1]}}`, &res)
		return len(res.Entities)
	}
	if n := found(); n != 0 {
		t.Fatalf("found %d entities before the mesh is there", n)
	}
	for _, b := range shapes.Assets() {
		if kind, _, _, err := contractassets.PeekHeader(b); err != nil || kind != contractassets.KindMesh {
			continue
		}
		_, m, err := contractassets.DecodeMesh(b, contractassets.DefaultLimits())
		if err != nil {
			t.Fatal(err)
		}
		m.Bounds = contractassets.AABB{Min: [3]float32{-5, -5, -5}, Max: [3]float32{5, 5, 5}}
		if err := os.WriteFile(filepath.Join(dir, guid.String()+assets.BakedExt), contractassets.EncodeMesh(guid, m), 0o600); err != nil {
			t.Fatal(err)
		}
		break
	}
	if n := found(); n != 1 {
		t.Errorf("found %d entities where the mesh is, want 1", n)
	}
}
