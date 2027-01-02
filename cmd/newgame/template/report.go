package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/trogonengine/trogon/foundation/diagnostics"
)

func gameReports() *diagnostics.Plugin {
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" && runtime.GOOS != "darwin" {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	file, err := os.ReadFile(filepath.Join(filepath.Dir(exe), "crash-report.txt"))
	if err != nil {
		return nil
	}
	t := diagnostics.ReportTarget(strings.TrimSpace(string(file)))
	if t == "" || t.Validate() != nil {
		return nil
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return nil
	}
	p := diagnostics.NewPlugin(diagnostics.Config{Dir: filepath.Join(dir, "trogon", filepath.Base(exe), "reports"), Bundles: true, Redact: true})
	if err = p.OfferLatest(context.Background(), t, diagnostics.DesktopReview); err != nil {
		slog.Warn("Review previous crash", "error", err)
	}
	return p
}
