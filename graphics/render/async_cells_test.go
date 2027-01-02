package render

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
)

func TestAsyncCellGeneration(t *testing.T) {
	var starts atomic.Int32
	started, retired := make(chan struct{}), make(chan struct{})
	source, err := NewAsyncCells(1, func(ctx context.Context, k WorldKey) ([]gfx.Instance, error) {
		if starts.Add(1) == 1 {
			close(started)
			<-ctx.Done()
			close(retired)
			return []gfx.Instance{{Mesh: 1}}, nil
		}
		return []gfx.Instance{{Mesh: 2}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	key := WorldKey{X: -3}
	source.Acquire(key)
	<-started
	source.Acquire(key)
	source.Acquire(WorldKey{})
	if len(source.pending) != 1 {
		t.Fatal("queue unbounded")
	}
	source.Release(key)
	<-retired
	deadline := time.Now().Add(time.Second)
	for {
		data, ready, err := source.Acquire(key)
		if err != nil || time.Now().After(deadline) {
			t.Fatal("read failed", err)
		}
		if ready {
			if len(data) != 1 || data[0].Mesh != 2 {
				t.Fatal("stale read published")
			}
			break
		}
		time.Sleep(time.Millisecond)
	}
	source.Close()
	if _, _, err := source.Acquire(key); !errors.Is(err, gfx.ErrClosed) {
		t.Fatal(err)
	}
}

func TestAsyncWorldStreamRetry(t *testing.T) {
	r, d := newRenderer(t, null.Config{}, Config{})
	defer closeAll(t, r, d)
	var count atomic.Int32
	failure := errors.New("read")
	src, _ := NewAsyncCells(1, func(context.Context, WorldKey) ([]gfx.Instance, error) {
		if count.Add(1) == 1 {
			return nil, failure
		}
		return nil, nil
	})
	defer src.Close()
	w, err := r.NewWorldStream(WorldStreamConfig{Size: 16, Capacity: 1, Polls: 1}, src)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	var failed bool
	deadline := time.Now().Add(time.Second)
	for {
		stats, err := w.Update([]WorldFocus{{}}, 1)
		if errors.Is(err, failure) {
			failed = true
		} else if err != nil {
			t.Fatal(err)
		}
		if stats.Resident == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("cell never ready")
		}
		time.Sleep(time.Millisecond)
	}
	if !failed || count.Load() != 2 {
		t.Fatal("missing failure or duplicate request")
	}
}

func TestAsyncCellsWaitForSameKeyCleanup(t *testing.T) {
	started := make(chan WorldKey, 2)
	cleanup := make(chan struct{})
	src, err := NewAsyncCells(2, func(ctx context.Context, k WorldKey) ([]gfx.Instance, error) {
		started <- k
		<-ctx.Done()
		<-cleanup
		return nil, ctx.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	defer close(cleanup)
	key, other := WorldKey{}, WorldKey{X: 1}
	src.Acquire(key)
	<-started
	src.Release(key)
	if _, ready, err := src.Acquire(key); ready || err != nil || src.pending[key] != nil {
		t.Fatal("restarted a retiring key", err)
	}
	src.Acquire(other)
	select {
	case k := <-started:
		if k != other {
			t.Fatalf("unexpected decoder %v", k)
		}
	case <-time.After(time.Second):
		t.Fatal("unrelated cell blocked")
	}
}
