package merge

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

func orderedChild(id, parent int, key string) string {
	fields := []string{fmt.Sprintf(`"opaque":{"source":%d}`, id)}
	if parent != 0 {
		fields = append(fields, fmt.Sprintf(`"world.parent":{"entity":%q}`, worldtest.ID(parent).String()))
	}
	if key != "" {
		fields = append(fields, fmt.Sprintf(`"world.sibling_order":{"key":%q}`, key))
	}
	return fmt.Sprintf(`{"id":%q,"components":{%s}}`, worldtest.ID(id).String(), strings.Join(fields, ","))
}

func orderedScene(prefab bool, children ...string) []byte {
	list := strings.Join(children, ",")
	if prefab {
		return []byte(fmt.Sprintf(`{"schema_version":1,"entities":[],"instances":[{"id":%q,"prefab":%q,"added":[%s]}]}`, worldtest.ID(500).String(), worldtest.ID(501).String(), list))
	}
	return []byte(`{"schema_version":1,"entities":[` + list + `]}`)
}

func TestConcurrentSiblingInsert(t *testing.T) {
	types := worldtest.NewTypes()
	for _, prefab := range []bool{false, true} {
		for _, parent := range []int{0, 1} {
			for _, ours := range []int{4, 5} {
				theirs := 9 - ours
				t.Run(fmt.Sprintf("prefab=%t/parent=%d/ours=%d", prefab, parent, ours), func(t *testing.T) {
					// A concurrent edit of the neighbour narrows the gap.
					scene := func(right string, added ...string) []byte {
						return orderedScene(prefab, append([]string{orderedChild(1, 0, ""), orderedChild(2, parent, "6"), orderedChild(3, parent, right)}, added...)...)
					}
					base := scene("a")
					left := scene("8001", orderedChild(ours, parent, "8"))
					right := scene("a", orderedChild(theirs, parent, "8"))
					r, err := Scene(types, base, left, right, nil)
					if err != nil || len(r.Conflicts) > 0 {
						t.Fatal(err, r.Conflicts)
					}
					again, err := Scene(types, base, left, right, nil)
					if err != nil || !bytes.Equal(again.Data, r.Data) {
						t.Fatal("unstable merge", err)
					}
					var doc world.Document
					if err := json.Unmarshal(r.Data, &doc); err != nil {
						t.Fatal(err)
					}
					children := doc.Entities
					if prefab {
						children = doc.Instances[0].Added
					}
					var fresh string
					for _, e := range children {
						if e.ID == worldtest.ID(theirs).String() {
							var order struct {
								Key string `json:"key"`
							}
							if err := json.Unmarshal(e.Components[siblingOrder], &order); err != nil {
								t.Fatal(err)
							}
							fresh = order.Key
						}
					}
					if fresh <= "8" || fresh >= "8001" {
						t.Fatalf("outside open interval: %q", fresh)
					}
					input := scene("8001", orderedChild(ours, parent, "8"), orderedChild(theirs, parent, fresh))
					sc, err := world.ParseScene(input, types, nil)
					if err != nil {
						t.Fatal(err)
					}
					want, err := world.MarshalScene(sc, types)
					if err != nil || !bytes.Equal(want, r.Data) {
						t.Fatalf("wrong child rekeyed, lost data or noncanonical output: %v\n%s", err, r.Data)
					}
				})
			}
		}
	}
}

func TestSiblingInsertBoundaries(t *testing.T) {
	types := worldtest.NewTypes()
	scene := func(children ...string) []byte { return orderedScene(false, children...) }
	a, b := orderedChild(1, 0, ""), orderedChild(2, 0, "")
	left, right := orderedChild(3, 1, "8"), orderedChild(4, 2, "8")
	check := func(base, o, t2, want []byte) {
		t.Helper()
		for _, pair := range [][2][]byte{{o, t2}, {t2, o}} {
			r, err := Scene(types, base, pair[0], pair[1], nil)
			if err != nil || len(r.Conflicts) > 0 {
				t.Fatal(err, r.Conflicts)
			}
			sc, err := world.ParseScene(want, types, nil)
			if err != nil {
				t.Fatal(err)
			}
			data, err := world.MarshalScene(sc, types)
			if err != nil || !bytes.Equal(data, r.Data) {
				t.Fatalf("unexpected rewrite %v %s", err, r.Data)
			}
		}
	}
	check(scene(a, b), scene(a, b, left), scene(a, b, right), scene(a, b, left, right))
	check(scene(a), scene(a, left), scene(a, left), scene(a, left))
	// A pre-existing tie is never repaired as an unrelated side effect.
	same := orderedChild(4, 1, "8")
	check(scene(a, left, same), scene(a, left, same, b), scene(a, left, same), scene(a, left, same, b))
	maxKey := strings.Repeat("f", 256)
	r, err := Scene(types, scene(a), scene(a, orderedChild(3, 1, maxKey)), scene(a, orderedChild(4, 1, maxKey)), nil)
	if err == nil || r.Data != nil || !strings.Contains(err.Error(), "exhausted") {
		t.Fatalf("exhaustion %s %v", r.Data, err)
	}
}
