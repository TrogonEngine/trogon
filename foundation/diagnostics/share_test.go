package diagnostics

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestShare(t *testing.T) {
	for _, target := range []ReportTarget{"http://example.org", "https://user@example.org/", "https://a.example/?secret=yes", "../x"} {
		if target.Validate() == nil {
			t.Fatal(target)
		}
	}
	for _, yes := range []bool{true, false} {
		dir := t.TempDir()
		p := NewPlugin(Config{Dir: dir, Bundles: true, Redact: true})
		d := filepath.Join(dir, "crash-20261209-101500.123-f42-p1234")
		if err := os.Mkdir(d, 0700); err != nil {
			t.Fatal(err)
		}
		for f, v := range map[string]string{bundleMarker: "", BundleReport: "panic: secret\n\t/home/me/game.go:32 +0x45\n"} {
			if err := os.WriteFile(filepath.Join(d, f), []byte(v), 0600); err != nil {
				t.Fatal(err)
			}
		}
		seen := 0
		sent := 0
		shown := ""
		for range 2 {
			err := p.offer(t.Context(), "org/project", func(dest, s string) bool { seen++; shown = s; return yes }, func(_ context.Context, _ ReportTarget, data []byte) error {
				sent++
				if shown != string(data) {
					t.Fatal("different data")
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		}
		if seen != 1 || (sent == 1) != yes || strings.Contains(shown, "secret") || strings.Contains(shown, "home") || !strings.Contains(shown, "game.go:32") {
			t.Fatal(seen, sent, shown)
		}
	}
}
