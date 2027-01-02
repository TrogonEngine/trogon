package document

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// BenchmarkJournalAppend measures one field edit on the caller's goroutine:
// with per-record durability (an fsync each) and with the group writer.
func BenchmarkJournalAppend(b *testing.B) {
	for _, mode := range []string{"sync", "group"} {
		b.Run(mode, func(b *testing.B) {
			a := core.NewApp(store.NewPlugin())
			if err := a.Start(); err != nil {
				b.Fatal(err)
			}
			defer a.Shutdown()
			root := b.TempDir()
			data, err := os.ReadFile("testdata/room.scene")
			if err != nil {
				b.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "room.scene"), data, 0600); err != nil {
				b.Fatal(err)
			}
			d, err := Open(a, root, "room.scene", false)
			if err != nil {
				b.Fatal(err)
			}
			g := core.NewTaskGroup(context.Background(), "journal", nil)
			if mode == "group" {
				if err := d.StartJournalWriter(g); err != nil {
					b.Fatal(err)
				}
			}
			b.ResetTimer()
			for i := range b.N {
				if err := d.Edit("move", move(float32(i%7+1))); err != nil {
					b.Fatal(err)
				}
			}
			b.StopTimer()
			if err := g.Shutdown(time.Second); err != nil {
				b.Fatal(err)
			}
			if err := d.Close(); err != nil {
				b.Fatal(err)
			}
		})
	}
}
