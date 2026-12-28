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

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/store"
)

// benchStudio opens a scene of n markers in chains of four, a quarter of
// them in the multiple selection, without a window.
func benchStudio(b *testing.B, n int) *studio {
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
		if i%4 != 0 {
			c["world.parent"] = map[string]any{"entity": ids[i-1].String()}
		}
		scene.Entities = append(scene.Entities, entity{ids[i], c})
	}
	data, err := json.Marshal(scene)
	if err != nil {
		b.Fatal(err)
	}
	a := core.NewApp(store.NewPlugin(), previewTypes{})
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
	if len(s.nodes) != n || len(s.group) != n/4 {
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
