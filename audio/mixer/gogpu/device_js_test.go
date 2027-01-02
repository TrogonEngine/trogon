//go:build js && wasm

package gogpu

import (
	"errors"
	"syscall/js"
	"testing"
	"time"

	a "github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

// fakeBrowser installs a Web Audio context that is always running and a
// navigator whose sticky activation the test sets.
func fakeBrowser(t *testing.T) js.Value {
	t.Helper()
	page := js.Global().Get("Function").New(`
		const page = {made: 0, sources: 0, activation: {hasBeenActive: false}};
		const saved = [globalThis.AudioContext, Object.getOwnPropertyDescriptor(globalThis, "navigator")];
		page.restore = () => {
			globalThis.AudioContext = saved[0];
			if (saved[1]) Object.defineProperty(globalThis, "navigator", saved[1]); else delete globalThis.navigator;
		};
		Object.defineProperty(globalThis, "navigator", {value: {userActivation: page.activation}, configurable: true});
		globalThis.AudioContext = function (options) {
			page.made++;
			this.state = "running";
			this.currentTime = 0;
			this.destination = {};
			this.resume = () => Promise.resolve();
			this.close = () => { this.state = "closed"; return Promise.resolve(); };
			this.createBuffer = () => ({copyToChannel() {}});
			this.createBufferSource = () => { page.sources++; return {connect() {}, disconnect() {}, start() {}, stop() {}}; };
		};
		return page;
	`).Invoke()
	t.Cleanup(func() { page.Call("restore") })
	return page
}

func TestWebAudioAfterGesture(t *testing.T) {
	page := fakeBrowser(t)
	d := New()
	pulls := make(chan int, 64)
	render := func(buf []float32) {
		select {
		case pulls <- len(buf):
		default:
		}
	}
	format := a.Format{Rate: 48000, Channels: 2}
	if err := d.Start(format, render); !errors.Is(err, ErrGesture) || page.Get("made").Int() != 0 {
		t.Fatal("made a context before a gesture", err)
	}
	page.Get("activation").Set("hasBeenActive", true)
	if err := d.Start(format, render); err != nil {
		t.Fatal(err)
	}
	select {
	case n := <-pulls:
		// 250 ms over the driver's four buffers.
		if n != 2*3000 {
			t.Fatal("buffer", n)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the mixer was never pulled")
	}
	if d.Lost() || page.Get("made").Int() != 1 || page.Get("sources").Int() == 0 {
		t.Fatal("playback", d.Lost(), page.Get("made").Int())
	}
	d.Resume() // running: nothing to do
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
}
