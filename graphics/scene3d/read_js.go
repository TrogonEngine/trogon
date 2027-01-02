package scene3d

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"syscall/js"

	"github.com/trogonengine/trogon/content/assets/bake"
)

func hasDecoder() bool { return js.Global().Get("Worker").Truthy() }

func assetDecoder() bake.Decoder { return bake.DecodeWorker }

func await(p js.Value) (js.Value, error) {
	type reply struct {
		value js.Value
		err   error
	}
	c := make(chan reply, 1)
	ok := js.FuncOf(func(_ js.Value, args []js.Value) any { c <- reply{value: args[0]}; return nil })
	fail := js.FuncOf(func(_ js.Value, args []js.Value) any { c <- reply{err: errors.New(args[0].String())}; return nil })
	defer ok.Release()
	defer fail.Release()
	p.Call("then", ok, fail)
	result := <-c
	return result.value, result.err
}

func readRelative(ctx context.Context, base, name string, progress func(int, int64)) ([]byte, error) {
	path, err := relativeURL(base, name)
	if err != nil {
		return nil, err
	}
	return readSource(ctx, path, progress, true)
}

func readAsset(ctx context.Context, path string, progress func(int, int64)) ([]byte, error) {
	return readSource(ctx, path, progress, false)
}

// A byte stream transfers the supplied buffer on every read. Passing it
// back to the reader avoids holding an entire model in JS until both the
// Go and browser garbage collectors have run. Some fetch implementations
// and custom ReadableStreams only support the ordinary reader.
func byteReader(body js.Value) (reader js.Value) {
	if !js.Global().Get("ReadableStreamBYOBReader").Truthy() {
		return js.Undefined()
	}
	defer func() {
		if err := recover(); err != nil {
			e, ok := err.(js.Error)
			if !ok || e.Get("name").String() != "TypeError" {
				panic(err)
			}
			reader = js.Undefined()
		}
	}()
	return body.Call("getReader", map[string]any{"mode": "byob"})
}

func readSource(ctx context.Context, path string, progress func(int, int64), relative bool) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	controller := js.Global().Get("AbortController").New()
	stop := context.AfterFunc(ctx, func() { controller.Call("abort") })
	defer stop()
	opts := map[string]any{"signal": controller.Get("signal")}
	if relative {
		opts["redirect"] = "error"
	}
	res, err := await(js.Global().Call("fetch", path, opts))
	if err != nil {
		return nil, err
	}
	if !res.Get("ok").Bool() {
		return nil, fmt.Errorf("scene3d: HTTP %d", res.Get("status").Int())
	}
	total := int64(-1)
	if length := res.Get("headers").Call("get", "Content-Length"); length.Truthy() {
		if n, e := strconv.ParseInt(length.String(), 10, 64); e == nil {
			total = n
		}
	}
	if total > maxFile {
		controller.Call("abort")
		return nil, errors.New("scene3d: file exceeds 64 MiB")
	}
	progress(0, total)
	body := res.Get("body")
	if !body.Truthy() {
		return nil, errors.New("scene3d: empty response")
	}
	reader := byteReader(body)
	var view js.Value
	if reader.Truthy() {
		size := 256 << 10
		if total > 0 {
			size = min(size, max(4096, int(total)))
		}
		view = js.Global().Get("Uint8Array").New(size)
	} else {
		reader = body.Call("getReader")
	}
	defer reader.Call("releaseLock")
	var data []byte
	for {
		var next js.Value
		if view.Truthy() {
			next = reader.Call("read", view)
		} else {
			next = reader.Call("read")
		}
		chunk, err := await(next)
		if err != nil {
			return nil, err
		}
		if chunk.Get("done").Bool() {
			return data, nil
		}
		b := chunk.Get("value")
		n := b.Get("byteLength").Int()
		if n > maxFile-len(data) {
			reader.Call("cancel")
			return nil, errors.New("scene3d: file exceeds 64 MiB")
		}
		// Avoid growing and copying the entire response for each network
		// chunk. Wasm linear memory cannot shrink after a transient peak.
		if data == nil && total > 0 {
			data = make([]byte, 0, total)
		}
		start := len(data)
		data = slices.Grow(data, n)[:start+n]
		js.CopyBytesToGo(data[start:], b)
		if view.Truthy() {
			view = js.Global().Get("Uint8Array").New(b.Get("buffer"))
		}
		progress(n, total)
	}
}
