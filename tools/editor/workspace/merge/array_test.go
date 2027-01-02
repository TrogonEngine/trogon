package merge

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

func TestArrayMerge(t *testing.T) {
	types := worldtest.NewTypes()
	if err := types.Add(world.Define(worldtest.NewArrays())); err != nil {
		t.Fatal(err)
	}
	entity := fmt.Sprintf(`{"schema_version":1,"entities":[{"id":"%s","components":{"worldtest.arrays":{"values":%%s}}}]}`, worldtest.ID(1))
	override := fmt.Sprintf(`{"schema_version":1,"entities":[],"instances":[{"id":"%s","prefab":"%s","overrides":[{"entity":"%s","component":"worldtest.arrays","field":"values","value":%%s}]}]}`, worldtest.ID(1), worldtest.ID(2), worldtest.ID(3))
	for _, tc := range []struct{ name, base, left, right, want, suffix string }{
		{"disjoint", "[1,2,3]", "[1,4,3]", "[5,2,3]", "[5,4,3]", ""},
		{"overlap", "[1,2,3]", "[8,4,3]", "[1,5,7]", "[8,5,7]", "/1"},
		{"append", "[1,2]", "[1,2,3]", "[4,2]", "[4,2,3]", ""},
		{"simultaneous", "[1,2]", "[1,2,4]", "[1,2,3]", "[1,2,3]", "/2"},
		{"truncate", "[1,2,3]", "[1,2]", "[1,8,3]", "[1,8]", ""},
		{"delete-edited", "[1,2,3]", "[1,2]", "[1,2,8]", "[1,2,8]", "whole"},
		{"reorder", "[1,2,3]", "[2,1,3]", "[1,2,8]", "[1,2,8]", "whole"},
		{"shift", "[1,2,3]", "[1,3]", "[8,2,3]", "[8,2,3]", "whole"},
		{"duplicates", "[1,2,1]", "[2,1,1]", "[1,2,8]", "[1,2,8]", "whole"},
		{"clear", "[1]", "[]", "[8]", "[8]", "whole"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, format := range []string{entity, override} {
				doc := func(values string) []byte { return fmt.Appendf(nil, format, values) }
				run := func(left, right string, choices map[string]Side) Result {
					t.Helper()
					got, err := Scene(types, doc(tc.base), doc(left), doc(right), choices)
					if err != nil {
						t.Fatal(err)
					}
					return got
				}
				for _, swap := range []bool{false, true} {
					l, r, side := tc.left, tc.right, Theirs
					if swap {
						l, r, side = r, l, Ours
					}
					got := run(l, r, nil)
					if tc.suffix != "" {
						if len(got.Conflicts) != 1 {
							t.Fatalf("%s: %+v", format, got)
						}
						c := got.Conflicts[0]
						if tc.suffix == "whole" {
							if !strings.HasSuffix(c.Path, "values") || c.Reason != "array order or length changed" {
								t.Fatalf("not a whole array: %+v", c)
							}
						} else if !strings.HasSuffix(c.Path, "values"+tc.suffix) {
							t.Fatalf("wrong element: %+v", c)
						}
						got = run(l, r, map[string]Side{c.Path: side})
					}
					want := run(tc.want, tc.want, nil)
					if len(got.Conflicts) != 0 || !bytes.Equal(got.Data, want.Data) {
						t.Fatalf("conflicts %+v, got %s, want %s", got.Conflicts, got.Data, want.Data)
					}
				}
			}
		})
	}
}

func TestOpaqueArrayMerge(t *testing.T) {
	for _, field := range []string{`"unknown":{"entries":%s}`, `"world.transform":{"position":%s}`} {
		doc := func(a string) []byte {
			return fmt.Appendf(nil, `{"schema_version":1,"entities":[{"id":"%s","components":{%s}}]}`, worldtest.ID(1), fmt.Sprintf(field, a))
		}
		got, err := Scene(worldtest.NewTypes(), doc("[1,2,3]"), doc("[1,4,3]"), doc("[5,2,3]"), nil)
		if err != nil || len(got.Conflicts) != 1 || got.Conflicts[0].Reason != "different values" {
			t.Fatalf("%s: %v %+v", field, err, got)
		}
	}
}
