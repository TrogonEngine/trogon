package codewatch

import (
	"context"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core/gameplay/code"
)

func TestCoalesceDuringBuild(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	w := &Watch{changes: make(chan struct{}, 1), updates: make(chan Update, 1)}
	started, release, stopped := make(chan struct{}), make(chan struct{}), make(chan struct{})
	n := 0
	go func() {
		defer close(stopped)
		w.loop(ctx, nil, func(context.Context) (*code.Program, error) {
			n++
			if n == 1 {
				close(started)
				select {
				case <-release:
				case <-ctx.Done():
				}
				return &code.Program{Name: "stale"}, nil
			}
			return &code.Program{Name: "latest"}, nil
		})
	}()
	<-started
	for range 50 {
		w.Rebuild()
	}
	close(release)
	deadline := time.After(5 * time.Second)
	for {
		select {
		case <-deadline:
			t.Fatal("no fresh build")
		case u := <-w.Updates():
			if u.Building {
				continue
			}
			cancel()
			<-stopped
			if u.Err != nil || u.Program == nil || u.Program.Name != "latest" || n != 2 {
				t.Fatal(u, n)
			}
			return
		}
	}
}
