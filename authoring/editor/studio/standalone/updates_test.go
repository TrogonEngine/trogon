package standalone

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/studio"
)

func TestWatchStudioSettings(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	changes := make(chan studio.LiveChange, 1)
	done := make(chan struct{})
	go func() { defer close(done); watch(ctx, dir, changes, 5*time.Millisecond) }()
	expect := func(data []byte) {
		t.Helper()
		select {
		case c := <-changes:
			if c.Version != "" || !bytes.Equal(c.Data, data) || (c.Data == nil) != (data == nil) {
				t.Fatal("unexpected settings", c)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no change delivered")
		}
	}
	name := filepath.Join(dir, "studio.live.json")
	for _, text := range []string{`{"theme":{"status":"#f3c047"}}`, `{"theme":{"status":"#113344"}}`} {
		if err := os.WriteFile(name+".next", []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(name+".next", name); err != nil {
			t.Fatal(err)
		}
		expect([]byte(text))
	}
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	expect(nil)
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("watcher did not stop")
	}
}

func TestServicesApplyOnlySavedPreferences(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	s := services{path: path, project: dir}
	opts := studio.DefaultSettings()
	opts.AutoUpdate = false
	first := s.configure(opts)
	defer func() { s.stop(); s.workers.Wait() }()
	if first.Live == nil || first.Ready != nil {
		t.Fatal("unexpected services")
	}
	opts.CheckMinutes = 120
	second, err := s.save(opts)
	if err != nil || first.Live == second.Live {
		t.Fatal("timer did not replace channels", err)
	}
	opts.MoveCM = 5
	third, err := s.save(opts)
	if err != nil || third != second {
		t.Fatal("unrelated edit restarted services", err)
	}
	opts.LiveReload = false
	s.path = dir
	if feeds, err := s.save(opts); err == nil || feeds != third || s.feeds != third {
		t.Fatal("failed write changed active services")
	}
	s.path = path
	if feeds, err := s.save(opts); err != nil || feeds != (studio.Feeds{}) {
		t.Fatal("services still active", err)
	}
	if saved, err := studio.ReadSettings(path); err != nil || saved != opts {
		t.Fatal(saved, err)
	}
}
