package scene3d

import (
	"errors"
	"fmt"
	"syscall/js"
)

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

func readFile(path string) ([]byte, error) {
	res, err := await(js.Global().Call("fetch", path))
	if err != nil {
		return nil, err
	}
	if !res.Get("ok").Bool() {
		return nil, fmt.Errorf("scene3d: HTTP %d", res.Get("status").Int())
	}
	reader := res.Get("body").Call("getReader")
	defer reader.Call("releaseLock")
	var data []byte
	for {
		chunk, err := await(reader.Call("read"))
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
		start := len(data)
		data = append(data, make([]byte, n)...)
		js.CopyBytesToGo(data[start:], b)
	}
}
