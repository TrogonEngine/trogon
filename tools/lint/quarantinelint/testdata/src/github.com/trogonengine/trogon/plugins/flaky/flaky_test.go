package flaky

import (
	"runtime"
	"testing"
)

func TestEnvironmentSkips(t *testing.T) {
	if testing.Short() {
		t.Skip("software rendering is slow; -short skips it")
	}
	if runtime.GOOS == "js" {
		t.Skipf("no sockets on %s", runtime.GOOS)
	}
	t.SkipNow()
}

func TestQuarantined(t *testing.T) {
	// quarantine: #42 until 2027-01-31
	t.Skip("flaky: races the driver")
}

func TestQuarantinedByURL(t *testing.T) {
	t.Skip("quarantined") // quarantine: https://github.com/trogonengine/trogon/issues/7 until 2026-12-11
}

func TestNoMarker(t *testing.T) {
	t.Skip("Flaky on Windows") // want `quarantined skip needs a marker`
}

func BenchmarkNoMarker(b *testing.B) {
	b.Skipf("quarantine: %s", "see chat") // want `quarantined skip needs a marker`
}

func TestExpired(t *testing.T) {
	// quarantine: #9 until 2026-12-10 // want `quarantine expired on 2026-12-10`
	t.Skip("flaky")
}

func TestMalformed(t *testing.T) {
	// quarantine: until next week // want `malformed marker`
	t.Skip("flaky")
}

func TestNotADate(t *testing.T) {
	// quarantine: #3 until 2027-02-31 // want `is not a date`
	t.Skip("flaky")
}

func markerOnlySkip(tb testing.TB) {
	// quarantine: #5 until 2027-06-30
	tb.Skip("waits for the upstream fix")
}

func TestStrayMarker(t *testing.T) {
	// quarantine: #8 until 2020-01-01 // want `quarantine expired`
	_ = t
}
