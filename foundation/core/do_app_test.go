package core_test

import (
	"errors"
	"slices"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/trogonengine/trogon/foundation/core"
)

// TestDoQueueDrainsAtTheFrameSafePoint runs the queue the way the App will:
// registered at the frame's safe point, drained once per update half before
// the PreUpdate systems, on the goroutine that runs the frame.
func TestDoQueueDrainsAtTheFrameSafePoint(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var log []string
		app := start(t, []reg{
			in(core.PreUpdate, "pre", run(func(*core.SystemCtx) { log = append(log, "pre") })),
			in(core.Render, "render", run(func(*core.SystemCtx) { log = append(log, "render") })),
		})
		q := core.NewAppDoQueueForTest(app)

		// A service goroutine waits in Do; another request is posted.
		var wg sync.WaitGroup
		var doErr error
		wg.Go(func() {
			doErr = q.Do(t.Context(), func() error { log = append(log, "thunk"); return nil })
		})
		synctest.Wait()
		if err := q.Post(func() { log = append(log, "posted") }); err != nil {
			t.Fatal(err)
		}
		if len(log) != 0 {
			t.Fatalf("thunks ran outside a frame: %v", log)
		}

		if err := app.Frame(0); err != nil {
			t.Fatal(err)
		}
		wg.Wait()
		if doErr != nil {
			t.Fatalf("Do: %v", doErr)
		}
		if want := []string{"thunk", "posted", "pre", "render"}; !slices.Equal(log, want) {
			t.Fatalf("frame 1 ran %v, want %v", log, want)
		}

		// The draw half does not drain: a thunk queued now waits for the
		// next update half.
		log = log[:0]
		q.Post(func() { log = append(log, "late") })
		if err := app.FrameDraw(); err != nil {
			t.Fatal(err)
		}
		if err := app.FrameUpdate(0); err != nil {
			t.Fatal(err)
		}
		if want := []string{"render", "late", "pre"}; !slices.Equal(log, want) {
			t.Fatalf("draw then update ran %v, want %v", log, want)
		}

		// A thunk's panic leaves the frame the way a system's does:
		// unchanged, on the frame's goroutine.
		errTorn := errors.New("torn world")
		wg.Go(func() {
			doErr = q.Do(t.Context(), func() error { panic(errTorn) })
		})
		synctest.Wait()
		func() {
			defer func() {
				if r := recover(); r != errTorn {
					t.Errorf("Frame panicked with %v, want the thunk's panic value", r)
				}
			}()
			app.Frame(0)
		}()
		wg.Wait()
		var pe *core.PanicError
		if !errors.As(doErr, &pe) || pe.Value != errTorn {
			t.Fatalf("the waiter got %v, want a PanicError carrying the panic value", doErr)
		}

		// Shutting down closes the queue and releases whoever still waits.
		wg.Go(func() {
			doErr = q.Do(t.Context(), func() error { return nil })
		})
		synctest.Wait()
		q.Close()
		wg.Wait()
		if !errors.Is(doErr, core.ErrDoQueueClosed) {
			t.Fatalf("a Do pending at close got %v, want ErrDoQueueClosed", doErr)
		}
	})
}
