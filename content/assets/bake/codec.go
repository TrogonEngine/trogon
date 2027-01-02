package bake

import (
	"bytes"
	"context"
	"embed"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"time"

	"github.com/trogonengine/trogon/content/assets/bake/ktx2"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

//go:embed codecs/*.js codecs/*.mjs codecs/*.cjs codecs/*.wasm
var codecFiles embed.FS

// Both hosts evaluate bundled decoders as CommonJS factories. The
// upstream AVIF factory is an ES module. Only adapt its module bindings,
// always providing the embedded Wasm bytes to the factory.
func decoderSource(name string) ([]byte, error) {
	code, err := codecFiles.ReadFile("codecs/" + name)
	if err == nil && name == "avif_dec.mjs" {
		code = bytes.ReplaceAll(code, []byte("import.meta.url"), []byte("module.url"))
		code = bytes.ReplaceAll(code, []byte("export default Module;"), []byte("module.exports=Module;"))
	}
	return code, err
}

// codecs decodes the compressed data of one import in one Node process,
// which starts with the first request and ends with close. It writes no
// project data to disk and interpolates no input into JS source. The zero
// value is ready to use, by one goroutine at a time.
type codecs struct {
	runExternal Decoder
	cmd         *exec.Cmd
	in          io.WriteCloser
	out         io.ReadCloser
	stderr      stderrHead
	sent        map[string]bool // decoders the process has
}

// stderrHead keeps the start of what a process writes.
type stderrHead struct{ text []byte }

func (h *stderrHead) Write(b []byte) (int, error) {
	h.text = append(h.text, b[:min(len(b), 1024-len(h.text))]...)
	return len(b), nil
}

// start runs node, if it does not run yet.
func (c *codecs) start(kind string) error {
	if c.cmd != nil {
		return nil
	}
	script, err := codecFiles.ReadFile("codecs/decode.cjs")
	if err != nil {
		return err
	}
	shared, err := codecFiles.ReadFile("codecs/decoder.js")
	if err != nil {
		return err
	}
	cmd := exec.Command("node", "-e", string(script)+"\n"+string(shared))
	if cmd.Err != nil {
		return fmt.Errorf("%w: %s decoding needs Node.js: %v", assets.ErrUnsupported, kind, cmd.Err)
	}
	c.stderr = stderrHead{}
	cmd.Stderr = &c.stderr
	if c.in, err = cmd.StdinPipe(); err != nil {
		return err
	}
	if c.out, err = cmd.StdoutPipe(); err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%s decoder: %w", kind, err)
	}
	c.cmd, c.sent = cmd, map[string]bool{}
	return nil
}

// close ends the process. A later request starts another one.
func (c *codecs) close() {
	if c.cmd == nil {
		return
	}
	_ = c.in.Close()
	_ = c.cmd.Process.Kill()
	_ = c.cmd.Wait()
	c.cmd = nil
}

// run decodes data. A size that is not negative is the size the result must
// have.
func (c *codecs) run(ctx context.Context, kind string, options any, data []byte, size int) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if c.runExternal != nil {
		out, err := c.runExternal(ctx, kind, options, data, size)
		if err == nil && size >= 0 && len(out) != size {
			return nil, corrupt("unexpected %s decoder output size", kind)
		}
		return out, err
	}
	if err := c.start(kind); err != nil {
		return nil, err
	}
	node := c.cmd.Process
	stop := context.AfterFunc(ctx, func() { _ = node.Kill() })
	status, out, err := c.request(kind, options, data, size)
	if !stop() {
		c.close()
		return nil, ctx.Err()
	}
	if err != nil {
		c.close() // what it still sends belongs to no request
		return nil, corrupt("%s decoder: %v %.256s", kind, err, c.stderr.text)
	}
	if status != 0 {
		if bytes.Contains(out, []byte("Basis size limit")) {
			return nil, assets.ErrLimit
		}
		return nil, corrupt("%s decoder: %.256s", kind, out)
	}
	return out, nil
}

// request sends one request and reads its answer; see decode.cjs.
func (c *codecs) request(kind string, options any, data []byte, size int) (status uint32, out []byte, err error) {
	js, wasm := "meshopt_decoder.js", ""
	switch kind {
	case "fbx":
		js, wasm = "fbx.js", "ufbx.wasm"
	case "avif":
		js, wasm = "avif_dec.mjs", "avif_dec.wasm"
	case "basis", "basis-file":
		js, wasm = "basis_transcoder.js", "basis_transcoder.wasm"
	case "draco":
		js, wasm = "draco_decoder_nodejs.js", "draco_decoder.wasm"
	}
	var code, module []byte
	if !c.sent[js] {
		if code, err = decoderSource(js); err != nil {
			return 0, nil, err
		}
		if wasm != "" {
			if module, err = codecFiles.ReadFile("codecs/" + wasm); err != nil {
				return 0, nil, err
			}
		}
	}
	head, err := json.Marshal(struct {
		Lib     string `json:"lib"`
		Kind    string `json:"kind"`
		Options any    `json:"options"`
		Code    int    `json:"code"`
		WASM    int    `json:"wasm"`
		Data    int    `json:"data"`
	}{js, kind, options, len(code), len(module), len(data)})
	if err != nil {
		return 0, nil, err
	}
	le := binary.LittleEndian
	for _, part := range [][]byte{le.AppendUint32(nil, uint32(len(head))), head, code, module, data} {
		if _, err := c.in.Write(part); err != nil {
			return 0, nil, err
		}
	}
	c.sent[js] = true
	var answer [8]byte
	if _, err := io.ReadFull(c.out, answer[:]); err != nil {
		return 0, nil, err
	}
	status = le.Uint32(answer[:])
	n := int(le.Uint32(answer[4:]))
	if kind == "fbx" && (n < 0 || n > maxFBXBytes) {
		return 0, nil, assets.ErrLimit
	}
	if status == 0 && size >= 0 && n != size {
		return 0, nil, corrupt("%d bytes, expected %d", n, size)
	}
	out = make([]byte, n)
	_, err = io.ReadFull(c.out, out)
	return status, out, err
}

func isBasis(b []byte) bool {
	return len(b) >= 80 && bytes.HasPrefix(b, ktx2.Identifier[:]) && binary.LittleEndian.Uint32(b[12:]) == 0
}

func decodeBasis(ctx context.Context, c *codecs, data []byte, lim assets.Limits) ([]byte, int, int, error) {
	if !isBasis(data) {
		return nil, 0, 0, corrupt("expected a Basis KTX2 image")
	}
	u := func(i int) uint32 { return binary.LittleEndian.Uint32(data[i:]) }
	w, h := int(u(20)), int(u(24))
	if err := checkSize("Basis", w, h, lim); err != nil {
		return nil, 0, 0, err
	}
	if int64(len(data)) > lim.MaxFileBytes || int64(w) > lim.MaxFileBytes/int64(h)/4 {
		return nil, 0, 0, assets.ErrLimit
	}
	if u(28) != 0 || u(32) > 1 || u(36) != 1 || u(40) > 32 {
		return nil, 0, 0, fmt.Errorf("%w: Basis expects a single 2D image", assets.ErrUnsupported)
	}
	buf, err := c.run(ctx, "basis", struct{ Width, Height int }{w, h}, data, w*h*4)
	return buf, w, h, err
}

func decodeBasisFile(ctx context.Context, c *codecs, data []byte, lim assets.Limits) ([]byte, int, int, error) {
	if int64(len(data)) > lim.MaxFileBytes {
		return nil, 0, 0, assets.ErrLimit
	}
	opts := struct{ MaxSide, MaxBytes int64 }{2 * int64(lim.MaxTextureSize), lim.MaxFileBytes}
	buf, err := c.run(ctx, "basis-file", opts, data, -1)
	if err != nil {
		return nil, 0, 0, err
	}
	if len(buf) < 8 {
		return nil, 0, 0, corrupt("missing Basis image size")
	}
	w, h := int(binary.LittleEndian.Uint32(buf)), int(binary.LittleEndian.Uint32(buf[4:]))
	if err := checkSize("Basis", w, h, lim); err != nil {
		return nil, 0, 0, err
	}
	if int64(len(buf)-8) != int64(w)*int64(h)*4 {
		return nil, 0, 0, corrupt("invalid Basis image size")
	}
	return buf[8:], w, h, nil
}
