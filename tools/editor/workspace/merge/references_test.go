package merge

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

func TestProjectReferences(t *testing.T) {
	r, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	for _, dir := range []string{"testdata", ".engine"} {
		if err := r.Mkdir(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	put := func(path, data string) {
		t.Helper()
		if err := r.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	declaration, prefab, added, override, texture, scene := assets.NewGUID(), assets.NewGUID(), assets.NewGUID(), assets.NewGUID(), assets.NewGUID(), assets.NewGUID()
	put("testdata/rack.prefab", fmt.Sprintf(`{"schema_version":1,"entities":[],"instances":[{"id":"%s","prefab":"%s","added":[{"id":"%s","components":{"gfx.mesh_instance":{"material":"%s"}}}],"overrides":[{"entity":"%s","component":"gfx.mesh_instance","field":"mesh","value":"%s"}]}]}`, assets.NewGUID(), prefab, assets.NewGUID(), added, declaration, override))
	put("tile.material", fmt.Sprintf(`{"schema_version":1,"name":"%s","textures":{"base_color":{"texture":"%s"}}}`, declaration, texture))
	put("level.scene", fmt.Sprintf(`{"schema_version":1,"entities":[{"id":"%s","components":{"example.level":{"rooms":["%s"],"%s":"prefix-%s"},"world.name":{"text":"%s"}}}]}`, declaration, strings.ToUpper(scene.String()), declaration, declaration, declaration))
	put("tile.material.meta", fmt.Sprintf(`{"schema_version":1,"guid":"%s"}`, declaration))
	put(".engine/previous.scene", "<<<<<<<")
	lookup, err := ProjectReferences(t.Context(), r, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []assets.GUID{prefab, added, override, texture, scene} {
		if !lookup(id) {
			t.Errorf("missing %s", id)
		}
	}
	if lookup(declaration) {
		t.Fatal("mistook declaration, name, key or fragment for reference")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if lookup, err := ProjectReferences(ctx, r, nil); lookup != nil || !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for _, broken := range []string{`{"schema_version":99}`, `{"schema_version":1,"entities":[],"entities":[]}`, "<<<<<<< HEAD"} {
		put("testdata/unloaded.scene", broken)
		if lookup, err := ProjectReferences(t.Context(), r, nil); lookup != nil || err == nil {
			t.Fatal("partial scan published", err)
		}
	}
}

func TestReferenceScanRejectsSymlink(t *testing.T) {
	r, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.Symlink("../outside.scene", "linked.scene"); err != nil {
		t.Skip(err)
	}
	if lookup, err := ProjectReferences(t.Context(), r, nil); lookup != nil || err == nil {
		t.Fatal("followed source symlink", err)
	}
}
