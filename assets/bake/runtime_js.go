package bake

import (
	"context"
	"encoding/json"
	"fmt"
	"syscall/js"
)

// DecodeWorker runs a codec request in a disposable browser worker. Only
// bundled code enters the script. All caller data is sent by structured clone.
func DecodeWorker(ctx context.Context, kind string, options any, data []byte, size int) (out []byte, err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("codec worker: %v", v)
		}
	}()
	var code, wasm string
	switch kind {
	case "fbx":
		code, wasm = "fbx.js", "ufbx.wasm"
	case "meshopt":
		code = "meshopt_decoder.js"
	case "draco":
		code, wasm = "draco_decoder_nodejs.js", "draco_decoder.wasm"
	case "avif":
		code, wasm = "avif_dec.mjs", "avif_dec.wasm"
	case "basis":
		code, wasm = "basis_transcoder.js", "basis_transcoder.wasm"
	default:
		return nil, fmt.Errorf("unsupported worker codec %q", kind)
	}
	jsCode, e := decoderSource(code)
	if e != nil {
		return nil, e
	}
	common, e := codecFiles.ReadFile("codecs/decoder.js")
	if e != nil {
		return nil, e
	}
	cfg, e := json.Marshal(options)
	if e != nil {
		return nil, e
	}
	global := js.Global()
	if !global.Get("Worker").Truthy() {
		return nil, fmt.Errorf("codec %s requires a Web Worker", kind)
	}
	script := []any{"const decoderLibrary=(()=>{const module={exports:{}},exports=module.exports;\n", string(jsCode), "\nreturn module.exports;})();\n", string(common), `
 self.onmessage=async event=>{
   const {kind,cfg,wasmBinary,source}=event.data;
   try {
     const output=await decode({exports:decoderLibrary,wasmBinary},kind,cfg,source);
     self.postMessage({output},[output.buffer]);
   } catch(error){ self.postMessage({error:String(error)}) }
 };`}
	url := global.Get("URL")
	href := url.Call("createObjectURL", global.Get("Blob").New(script, map[string]any{"type": "text/javascript"}))
	defer url.Call("revokeObjectURL", href)
	worker := global.Get("Worker").New(href)
	type result struct {
		value js.Value
		err   error
	}
	done := make(chan result, 1)
	callback := js.FuncOf(func(_ js.Value, args []js.Value) any {
		ev := args[0]
		var r result
		if ev.Get("type").String() == "error" {
			r.err = fmt.Errorf("worker: %s", ev.Get("message").String())
		} else if d := ev.Get("data"); d.Get("error").Truthy() {
			r.err = fmt.Errorf("worker: %s", d.Get("error").String())
		} else {
			r.value = d.Get("output")
		}
		select {
		case done <- r:
		default:
		}
		return nil
	})
	defer callback.Release()
	defer worker.Call("terminate")
	worker.Set("onmessage", callback)
	worker.Set("onerror", callback)
	bytes := func(data []byte) js.Value {
		b := global.Get("Uint8Array").New(len(data))
		js.CopyBytesToJS(b, data)
		return b
	}
	source := bytes(data)
	transfers := []any{source.Get("buffer")}
	message := map[string]any{"kind": kind, "source": source, "cfg": global.Get("JSON").Call("parse", string(cfg))}
	if wasm != "" {
		bin, e := codecFiles.ReadFile("codecs/" + wasm)
		if e != nil {
			return nil, e
		}
		b := bytes(bin)
		message["wasmBinary"] = b
		transfers = append(transfers, b.Get("buffer"))
	}
	worker.Call("postMessage", message, transfers)
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-done:
		if r.err != nil {
			return nil, r.err
		}
		if kind == "fbx" && size == -1 && r.value.Length() <= maxFBXBytes {
			size = r.value.Length()
		}
		if size < 0 || r.value.Length() != size {
			return nil, fmt.Errorf("invalid %s output size", kind)
		}
		out = make([]byte, size)
		js.CopyBytesToGo(out, r.value)
		return out, nil
	}
}
