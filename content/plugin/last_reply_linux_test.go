package plugin

import (
	"io"
	"os"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

// lateReader reads only after the child has been gone for a while.
type lateReader struct {
	io.ReadCloser
	wait time.Duration
}

func (r *lateReader) Read(b []byte) (int, error) {
	time.Sleep(r.wait)
	r.wait = 0
	return r.ReadCloser.Read(b)
}

// The child answers the shutdown and exits. The memory monitor notices that it
// is gone, perhaps before the answer is read.
func TestShutdownReplyAfterExit(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	p, err := New(Config{ID: "late", Path: exe, Args: []string{"-test.run=^TestResidentChild$"},
		Env: []string{"TROGON_TEST_RSS=1", "GORACE=atexit_sleep_ms=0"}, MaxResidentBytes: 192 << 20})
	if err != nil {
		t.Fatal(err)
	}
	app := core.NewApp(p)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	p.out = &lateReader{p.out, 500 * time.Millisecond}
	if err := app.Shutdown(); err != nil {
		t.Fatal(err)
	}
}
