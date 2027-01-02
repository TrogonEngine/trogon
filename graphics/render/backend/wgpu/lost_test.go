package wgpu

import (
	"errors"
	"testing"

	gw "github.com/trogonengine/gpu"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// The queue is gone after Close, and every call still returns.
func TestCallsAfterClose(t *testing.T) {
	d := openTest(t)
	idx, err := d.Submit(&gfx.CommandList{})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	if got := d.Completed(); got < idx {
		t.Errorf("submission %d is completed, want %d after Close", got, idx)
	}
	if err := d.Wait(idx); !errors.Is(err, gfx.ErrClosed) {
		t.Errorf("Wait: %v", err)
	}
	if _, err := d.Submit(&gfx.CommandList{}); !errors.Is(err, gfx.ErrClosed) {
		t.Errorf("Submit: %v", err)
	}
	if _, _, err := d.SubmitFrameTime(&gfx.CommandList{}); !errors.Is(err, gfx.ErrClosed) {
		t.Errorf("SubmitFrameTime: %v", err)
	}
}

// Waiting for a lost device fails. The rebuild is still good once a request
// for another one works.
func TestRebuildOfLostDevice(t *testing.T) {
	d := openTest(t)
	defer d.Close()
	d.dev.Release() // WaitIdle fails from now on, as after a loss
	resetting := errors.New("resetting")
	if err := d.rebuild(func(*gw.DeviceDescriptor) (*gw.Device, error) { return nil, resetting }); !errors.Is(err, resetting) {
		t.Fatalf("a failed request: %v", err)
	}
	if err := d.Rebuild(); err != nil {
		t.Fatalf("a good request: %v", err)
	}
	if _, err := d.Submit(&gfx.CommandList{}); err != nil {
		t.Error(err)
	}
}
