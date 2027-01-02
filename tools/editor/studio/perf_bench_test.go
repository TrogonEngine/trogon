package studio

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// benchStudio opens a scene of n markers in chains of four, a quarter of
// them in the multiple selection, without a window.
func benchStudio(b testing.TB, n int) *studio { return chainStudio(b, n, 4) }

// chainStudio is benchStudio with chains of the given length.
func chainStudio(b testing.TB, n, chain int) *studio {
	b.Helper()
	type entity struct {
		ID         uuid.UUID      `json:"id"`
		Components map[string]any `json:"components"`
	}
	scene := struct {
		SchemaVersion int      `json:"schema_version"`
		Entities      []entity `json:"entities"`
	}{SchemaVersion: 1}
	ids := make([]uuid.UUID, n)
	for i := range n {
		ids[i] = uuid.NewV4()
		c := map[string]any{
			"world.name":      map[string]any{"text": fmt.Sprintf("Marker %d", i)},
			"world.transform": map[string]any{"position": []float32{float32(i % 40), 0, float32(i / 40)}},
		}
		if i%chain != 0 {
			c["world.parent"] = map[string]any{"entity": ids[i-1].String()}
		}
		scene.Entities = append(scene.Entities, entity{ids[i], c})
	}
	data, err := json.Marshal(scene)
	if err != nil {
		b.Fatal(err)
	}
	a := core.NewApp(store.NewPlugin(), previewTypes{}, logicTypes{}, partTypes{})
	if err := a.Start(); err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = a.Shutdown() })
	s := &studio{root: b.TempDir(), path: "bench.scene"}
	if err := os.WriteFile(filepath.Join(s.root, s.path), data, 0600); err != nil {
		b.Fatal(err)
	}
	meta := fmt.Sprintf(`{"schema_version": 1, "guid": %q, "importer": "world.scene"}`, uuid.NewV4())
	if err := os.WriteFile(filepath.Join(s.root, s.path+".meta"), []byte(meta), 0600); err != nil {
		b.Fatal(err)
	}
	if err := s.Init(a); err != nil {
		b.Fatal(err)
	}
	for i := 0; i < n; i += 4 {
		s.group = append(s.group, ids[i])
	}
	s.refresh(ids[0])
	if len(s.nodes) != n || len(s.group) != (n+3)/4 {
		b.Fatal(len(s.nodes), len(s.group))
	}
	return s
}

func BenchmarkSessionRefresh(b *testing.B) {
	s := benchStudio(b, 2000)
	id := s.current().id
	b.ResetTimer()
	for range b.N {
		s.refresh(id)
	}
}

func BenchmarkViewportSync(b *testing.B) {
	s := benchStudio(b, 2000)
	b.ResetTimer()
	for range b.N {
		if err := s.view.sync(&s.session); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkStudioMove is one arrow-key move on the UI goroutine: the edit,
// its journal record, the recovery session and the redraw, written there
// ("sync", as in tests) or by the window's writers ("background").
func BenchmarkStudioMove(b *testing.B) {
	for _, mode := range []string{"sync", "background"} {
		b.Run(mode, func(b *testing.B) {
			s := benchStudio(b, 200)
			s.group = nil
			g := core.NewTaskGroup(context.Background(), "writers", nil)
			if mode == "background" {
				if err := s.startWriters(g); err != nil {
					b.Fatal(err)
				}
			}
			b.ResetTimer()
			for i := range b.N {
				key := platform.KeyRight
				if i%2 == 1 {
					key = platform.KeyLeft
				}
				s.execute(key, false)
			}
			b.StopTimer()
			if err := g.Shutdown(time.Second); err != nil {
				b.Fatal(err)
			}
			if s.failed != "" {
				b.Fatal(s.failed)
			}
		})
	}
}

func BenchmarkDuplicate(b *testing.B) {
	s := chainStudio(b, 4000, 1)
	id := s.nodes[0].id
	for _, paste := range []bool{false, true} {
		b.Run(map[bool]string{false: "duplicate", true: "paste"}[paste], func(b *testing.B) {
			for range b.N {
				s.group = nil
				for _, n := range s.nodes {
					s.group = append(s.group, n.id)
				}
				s.refresh(id)
				var err error
				if paste {
					if err = s.copyObjects(); err == nil {
						_, err = s.pasteObjects(nil)
					}
				} else {
					_, err = s.duplicateObjects()
				}
				if err == nil {
					err = s.scene.Document.Undo()
				}
				if err != nil {
					b.Fatal(err)
				}
				s.refresh(id)
			}
		})
	}
}

// fallStudio is a 3D scene of n still boxes and one falling cube in Play.
func fallStudio(tb testing.TB, n int) *studio {
	tb.Helper()
	s := chainStudio(tb, n+1, 1)
	s.group = nil
	st := s.store()
	solid := physics.DefaultCollider()
	for i := range st.Len() {
		c, err := st.Add(st.At(i), physics.ColliderComponentID)
		if err != nil {
			tb.Fatal(err)
		}
		*c.(*physics.Collider) = solid
		if i == 0 {
			if _, err := st.Add(st.At(i), physics.RigidBodyComponentID); err != nil {
				tb.Fatal(err)
			}
			st.Get(st.At(i), world.TransformComponentID).(*world.Transform).Position[1] = 1000
		}
	}
	st.Touch()
	s.refresh(uuid.UUID{})
	s.execute(keyPlay, false)
	s.advance(1)
	if s.sim == nil {
		tb.Fatal(s.status)
	}
	return s
}

func BenchmarkPlay3D(b *testing.B) {
	for _, n := range []int{1000, 5000} {
		for _, paint := range []bool{false, true} {
			b.Run(fmt.Sprintf("%d/paint=%v", n, paint), func(b *testing.B) {
				s := fallStudio(b, n)
				b.ReportAllocs()
				for b.Loop() {
					s.advance(1)
					if paint {
						s.paint(testSize)
					}
				}
			})
		}
	}
}

// BenchmarkSelectedScene is a repaint, and the search for the objects that
// are under no other one, with one object selected and with all of them.
func BenchmarkSelectedScene(b *testing.B) {
	for _, all := range []bool{false, true} {
		s := benchStudio(b, 4000)
		s.group = nil
		name := "one"
		if all {
			name = "all"
			s.selectAll()
			if len(s.group) != len(s.nodes) {
				b.Fatal(len(s.group), s.status)
			}
		}
		b.Run("paint/"+name, func(b *testing.B) {
			for range b.N {
				s.painted = image.Point{}
				s.paint(testSize)
			}
		})
		b.Run("topmost/"+name, func(b *testing.B) {
			for range b.N {
				s.topmost(s.selection())
			}
		})
	}
}

// BenchmarkHierarchySearch measures a full rebuild of visible and offscreen
// rows as the user types, including the parents of matching objects.
func BenchmarkHierarchySearch(b *testing.B) {
	s := benchStudio(b, 10_000)
	for _, tc := range []struct{ name, query string }{
		{"idle", ""}, {"name", "marker 99"}, {"miss", "missing object"}, {"kind", "empty"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			s.tree.query = tc.query
			s.treeRows() // the initial paint has established the scene order
			b.ReportAllocs()
			for b.Loop() {
				s.treeRows()
			}
		})
	}
}

// BenchmarkHierarchyEdit forces a new order on every search.
func BenchmarkHierarchyEdit(b *testing.B) {
	s := benchStudio(b, 10_000)
	s.tree.query = "marker 99"
	st := s.store()
	b.ReportAllocs()
	for b.Loop() {
		st.Touch()
		s.treeRows()
	}
}

// BenchmarkHierarchyTyping adds and removes characters in a 10k-node scene.
// Each iteration measures one changed query, including broadening the search.
func BenchmarkHierarchyTyping(b *testing.B) {
	s := benchStudio(b, 10_000)
	queries := [...]string{"marker 9", "marker 99", "marker 999", "marker 9999", "marker 999", "marker 99"}
	i := 0
	s.treeRows()
	b.ReportAllocs()
	for b.Loop() {
		s.tree.query = queries[i]
		s.treeRows()
		i = (i + 1) % len(queries)
	}
}

// BenchmarkHierarchyTypingMixed varies names across the scene. Each step
// types or deletes one character, or replaces the query with another name.
func BenchmarkHierarchyTypingMixed(b *testing.B) {
	s := benchStudio(b, 10_000)
	names := [...]string{"Lamp post", "Table", "Player", "Wall", "Floor", "Tree", "Light", "Door"}
	// Scene IDs are random. Use tree order so each run includes the same
	// ancestors, rotating names across the four depths of each chain.
	order, _ := s.sceneOrder()
	for i, index := range order {
		s.nodes[index].name = fmt.Sprintf("%s %d", names[(i+i/4)%len(names)], i)
	}
	var typing []string
	const target = "lamp post 9824"
	for i := 1; i <= len(target); i++ {
		typing = append(typing, target[:i])
	}
	for i := len(target) - 1; i > 1; i-- {
		typing = append(typing, target[:i])
	}
	for _, tc := range []struct {
		name    string
		queries []string
	}{
		{"type-delete", typing},
		{"replace", []string{"lamp", "door", "floor", "player", "tree"}},
	} {
		b.Run(tc.name, func(b *testing.B) {
			s.tree.query = ""
			s.treeRows()
			i := 0
			b.ReportAllocs()
			for b.Loop() {
				s.tree.query = tc.queries[i]
				s.treeRows()
				i = (i + 1) % len(tc.queries)
			}
		})
	}
}
