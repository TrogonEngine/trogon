package document

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func benchID(i int) uuid.UUID {
	return uuid.MustParse(fmt.Sprintf("00000000-0000-8000-8000-%012x", i+1))
}

// benchScene writes n named, placed entities, about 400 bytes each like
// the Waterworks rooms.
func benchScene(n int, name string) []byte {
	var b strings.Builder
	b.WriteString("{\n  \"schema_version\": 1,\n  \"entities\": [\n")
	for i := range n {
		if i > 0 {
			b.WriteString(",\n")
		}
		label := fmt.Sprintf("fence post %d", i)
		if i == n-1 {
			label = name
		}
		fmt.Fprintf(&b, `    {"id": %q, "components": {"world.name": {"text": %q}, "world.transform": {"position": [%d, 0.25, 3], "rotation": [0, 0, 0, 1], "scale": [0.18, 1.6, 0.18]}}}`,
			benchID(i), label, i%97)
	}
	b.WriteString("\n  ]\n}\n")
	return []byte(b.String())
}

// BenchmarkSaveResolved measures what one save costs on the caller's
// goroutine: one field edit, then SaveResolved. "merge" changes another
// entity on disk first, so every save takes the three-way merge path.
// "plan" counts only the document thread's part of a background save,
// PrepareSave and Finish, and leaves Write out of the timing.
func BenchmarkSaveResolved(b *testing.B) {
	for _, n := range []int{100, 1000, 10000} {
		for _, mode := range []string{"clean", "merge", "plan"} {
			b.Run(fmt.Sprintf("%s/%d", mode, n), func(b *testing.B) {
				a := core.NewApp(store.NewPlugin())
				if err := a.Start(); err != nil {
					b.Fatal(err)
				}
				defer a.Shutdown()
				root := b.TempDir()
				path := filepath.Join(root, "big.scene")
				if err := os.WriteFile(path, benchScene(n, "gate"), 0600); err != nil {
					b.Fatal(err)
				}
				d, err := Open(a, root, "big.scene", false)
				if err != nil {
					b.Fatal(err)
				}
				defer d.Close()
				// Studio's window writes the journal in the background, so
				// an edit costs no fsync.
				g := core.NewTaskGroup(context.Background(), "journal", nil)
				defer g.Shutdown(time.Second)
				if err := d.StartJournalWriter(g); err != nil {
					b.Fatal(err)
				}
				b.ResetTimer()
				for i := range b.N {
					if mode == "merge" {
						b.StopTimer()
						disk, err := d.Snapshot()
						if err != nil {
							b.Fatal(err)
						}
						disk = []byte(strings.Replace(string(disk), `"text": "fence post 0"`, fmt.Sprintf(`"text": "fence post 0 %d"`, i), 1))
						if err := os.WriteFile(path, disk, 0600); err != nil {
							b.Fatal(err)
						}
						b.StartTimer()
					}
					cmd := core.SetField(benchID(n/2), world.TransformComponentID, 1, core.Vec3Value([3]float32{float32(i%7 + 1), 0, 0}))
					if err := d.Edit("move", cmd); err != nil {
						b.Fatal(err)
					}
					if mode != "plan" {
						if err := SaveResolved([]*Document{d}, nil); err != nil {
							b.Fatal(err)
						}
						continue
					}
					p, err := PrepareSave([]*Document{d})
					if err != nil {
						b.Fatal(err)
					}
					b.StopTimer()
					if err := p.Write(); err != nil {
						b.Fatal(err)
					}
					b.StartTimer()
					if err := p.Finish(); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
