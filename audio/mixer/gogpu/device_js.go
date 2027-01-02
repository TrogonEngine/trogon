//go:build js && wasm

package gogpu

import (
	"syscall/js"

	"github.com/trogonengine/trogon/audio/drivers"
)

// New selects the Web Audio driver without opening a device. It starts after
// the page's first user gesture, the earliest a browser lets a page play.
// Where the browser does not report gestures, the stream may open suspended:
// call Resume from a gesture handler.
func New() *Device {
	return &Device{
		newDriver: func() driver { return audio.NewWebAudioDriver() },
		allowed:   activated,
		fallback:  WebLatency,
	}
}

// activated reads the page's sticky user activation.
func activated() bool {
	u := js.Global().Get("navigator").Get("userActivation")
	if u.Type() != js.TypeObject {
		return true
	}
	return u.Get("hasBeenActive").Truthy()
}
