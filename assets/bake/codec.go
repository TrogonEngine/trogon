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
	"strconv"
	"time"

	"github.com/trogonengine/trogon/assets/bake/ktx2"
	"github.com/trogonengine/trogon/core/contracts/assets"
)

//go:embed codecs/*.js codecs/*.cjs codecs/*.wasm
var codecFiles embed.FS

// runCodec isolates each decode in a short-lived Node process, without
// writing project data to disk or interpolating any input into JS source.
func runCodec(ctx context.Context, kind string, options any, data []byte, size int) ([]byte, error) {
	script, err := codecFiles.ReadFile("codecs/decode.cjs")
	if err != nil {
		return nil, err
	}
	js, wasm := "meshopt_decoder.js", ""
	switch kind {
	case "basis", "basis-file":
		js, wasm = "basis_transcoder.js", "basis_transcoder.wasm"
	case "draco":
		js, wasm = "draco_decoder_nodejs.js", "draco_decoder.wasm"
	}
	code, err := codecFiles.ReadFile("codecs/" + js)
	if err != nil {
		return nil, err
	}
	var module []byte
	if wasm != "" {
		module, err = codecFiles.ReadFile("codecs/" + wasm)
		if err != nil {
			return nil, err
		}
	}
	opt, err := json.Marshal(options)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "-e", string(script), kind, strconv.Itoa(len(code)), strconv.Itoa(len(module)), string(opt))
	if cmd.Err != nil {
		return nil, fmt.Errorf("%w: %s decoding needs Node.js: %v", assets.ErrUnsupported, kind, cmd.Err)
	}
	cmd.Stdin = io.MultiReader(bytes.NewReader(code), bytes.NewReader(module), bytes.NewReader(data))
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		if e, ok := err.(*exec.ExitError); ok {
			if bytes.Contains(e.Stderr, []byte("Basis size limit")) {
				return nil, assets.ErrLimit
			}
			return nil, corrupt("%s decoder: %.256s", kind, e.Stderr)
		}
		return nil, fmt.Errorf("%s decoder: %w", kind, err)
	}
	if size >= 0 && len(out) != size {
		return nil, corrupt("%s returned %d bytes, expected %d", kind, len(out), size)
	}
	return out, nil
}

func isBasis(b []byte) bool {
	return len(b) >= 80 && bytes.HasPrefix(b, ktx2.Identifier[:]) && binary.LittleEndian.Uint32(b[12:]) == 0
}

func decodeBasis(ctx context.Context, data []byte, lim assets.Limits) ([]byte, int, int, error) {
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
	buf, err := runCodec(ctx, "basis", struct{ Width, Height int }{w, h}, data, w*h*4)
	return buf, w, h, err
}

func decodeBasisFile(ctx context.Context, data []byte, lim assets.Limits) ([]byte, int, int, error) {
	if int64(len(data)) > lim.MaxFileBytes {
		return nil, 0, 0, assets.ErrLimit
	}
	opts := struct{ MaxSide, MaxBytes int64 }{2 * int64(lim.MaxTextureSize), lim.MaxFileBytes}
	buf, err := runCodec(ctx, "basis-file", opts, data, -1)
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
