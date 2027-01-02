package world_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

func TestSiblingKeys(t *testing.T) {
	for i := range 100 {
		a, b := id(i), id(i+1)
		left, right := world.SiblingKey(a, nil), world.SiblingKey(b, &world.SiblingOrder{})
		if (a.Compare(b) < 0) != (left < right) {
			t.Fatal("legacy UUID order", a, b, left, right)
		}
	}
	for _, pair := range [][2]string{{"", ""}, {"", "00001"}, {"f", ""}, {"7ffff", "8"}, {"8", "8001"}, {"017", "019"}} {
		left, right := pair[0], pair[1]
		for range 500 {
			k, err := world.BetweenSiblingKeys(left, right)
			if err != nil || k <= left || right != "" && k >= right || strings.HasSuffix(k, "0") {
				t.Fatalf("(%q,%q): %q %v", left, right, k, err)
			}
			left = k
		}
	}
	for _, p := range [][2]string{{"8", "8"}, {"f", "1"}, {"", strings.Repeat("0", core.MaxTextLen-1) + "1"}, {strings.Repeat("f", core.MaxTextLen), ""}} {
		if k, err := world.BetweenSiblingKeys(p[0], p[1]); err == nil || k != "" {
			t.Fatalf("invalid interval %q returned %q", p, k)
		}
	}
}

func TestSiblingOrderSchema(t *testing.T) {
	types := worldtest.NewTypes()
	ct, ok := types.ByID(world.SiblingOrderComponentID)
	if !ok || !ct.Stored(core.ScenePersist) || ct.Stored(core.BakedPersist|core.SnapshotPersist|core.SavePersist) {
		t.Fatal("sibling order should be editor-only")
	}
	for _, k := range []string{"A", "8G", "0", "010", "abc ", "-", strings.Repeat("f", core.MaxTextLen+1)} {
		if _, err := world.BetweenSiblingKeys("", k); err == nil {
			t.Errorf("invalid upper key %q", k)
		}
		input := fmt.Sprintf(`{"schema_version":1,"entities":[{"id":%q,"components":{"world.sibling_order":{"key":%q}}}]}`, id(1).String(), k)
		if _, err := world.ParseScene([]byte(input), types, nil); !errors.Is(err, world.ErrScene) {
			t.Errorf("invalid key %q: %v", k, err)
		}
	}
}
