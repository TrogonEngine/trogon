package diagnostics

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
)

// TestReportError: an error that ends the process without a panic (a
// lost GPU device) gets a report with the error, what it wraps, and the
// sections a crash report has.
func TestReportError(t *testing.T) {
	dir := t.TempDir()
	var stderr bytes.Buffer
	d := NewPlugin(Config{Dir: dir, Stderr: &stderr, HitchThreshold: -1})

	lost := errors.New("gogpu: GPU device lost")
	err := fmt.Errorf("gfx: GPU device lost: %w", fmt.Errorf("%w: %w", lost, errors.New("vkQueueSubmit: VK_ERROR_DEVICE_LOST")))
	path, rerr := d.ReportError("device-lost", err)
	if rerr != nil {
		t.Fatal(rerr)
	}
	if !strings.HasPrefix(path, dir) || !strings.Contains(path, "device-lost-") {
		t.Errorf("report path %q, want device-lost-* in %s", path, dir)
	}
	data, rerr := os.ReadFile(path)
	if rerr != nil {
		t.Fatal(rerr)
	}
	report := string(data)
	for _, want := range []string{
		"trogon device-lost report",
		"error: gfx: GPU device lost: gogpu: GPU device lost: vkQueueSubmit: VK_ERROR_DEVICE_LOST",
		" wraps: gogpu: GPU device lost: vkQueueSubmit: VK_ERROR_DEVICE_LOST",
		"   wraps: gogpu: GPU device lost [*errors.errorString]",
		"   wraps: vkQueueSubmit: VK_ERROR_DEVICE_LOST [*errors.errorString]",
		"== build ==",
		"== all goroutines ==",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("report lacks %q:\n%s", want, report)
		}
	}
	if !strings.Contains(stderr.String(), "diag: device-lost report: "+path) {
		t.Errorf("stderr lacks the report path: %q", stderr.String())
	}
}
