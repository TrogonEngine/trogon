package scene3d

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"slices"
	"strings"
)

// ResourceResolver returns a model resource by its decoded relative
// path, using forward slashes. The caller owns access to the resources.
type ResourceResolver func(ctx context.Context, name string) ([]byte, error)

// DecodeGLTF reads a JSON glTF 2.0 document or a self-contained GLB. With
// a nil resolver no external resources are read.
func DecodeGLTF(ctx context.Context, data []byte, resolve ResourceResolver) (*Object, error) {
	if bytes.HasPrefix(data, []byte("glTF")) {
		return decodeGLB(ctx, data)
	}
	if len(data) > maxFile || metadataSize(data) > 8<<20 {
		return nil, errors.New("scene3d: glTF exceeds 64 MiB or 8 MiB of JSON metadata")
	}
	return decodeDocument(ctx, data, nil, resolve)
}

// Count inline base64 toward the document budget but not the metadata limit.
func metadataSize(data []byte) int {
	n := len(data)
	for n > 8<<20 {
		_, rest, ok := bytes.Cut(data, []byte("\"data:"))
		if !ok {
			break
		}
		value, tail, end := bytes.Cut(rest, []byte{'"'})
		if !end {
			break
		}
		if _, payload, found := bytes.Cut(value, []byte(";base64,")); found {
			n -= len(payload)
		}
		data = tail
	}
	return n
}

// LoadGLTF attaches a model after all required resources have loaded.
// Sidecar paths resolve inside the model's directory.
func (s *Scene) LoadGLTF(path string) (*Object, error) {
	data, err := readFile(path)
	if err != nil {
		return nil, err
	}
	model, err := DecodeGLTF(context.Background(), data, func(ctx context.Context, name string) ([]byte, error) {
		return readRelative(ctx, path, name, func(int, int64) {})
	})
	if err != nil {
		return nil, err
	}
	s.Add(model)
	return model, nil
}

// Relative paths are decoded once, before they reach the filesystem or
// are re-escaped for the browser. Do not inherit a model URL's query.
func relativeURL(base, name string) (string, error) {
	u, err := url.Parse(base)
	if err != nil || u.Opaque != "" {
		return "", errors.New("scene3d: no base URL for glTF resource")
	}
	u.Path = u.Path[:strings.LastIndexByte(u.Path, '/')+1] + name
	u.RawPath, u.RawQuery, u.Fragment, u.ForceQuery = "", "", "", false
	return u.String(), nil
}

type modelResources struct {
	resolve   ResourceResolver
	files     map[string][]byte
	remaining int
}

func (r *modelResources) read(ctx context.Context, uri string, image bool) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if src, ok := strings.CutPrefix(uri, "data:"); ok {
		kind, payload, encoded := strings.Cut(src, ";base64,")
		if !encoded || payload == "" {
			return nil, errors.New("scene3d: expected a base64 glTF resource")
		}
		switch kind {
		case "image/jpeg", "image/png", "image/webp", "image/avif", "image/ktx2":
			if !image {
				return nil, errors.New("scene3d: expected a buffer data URI")
			}
		case "application/octet-stream", "application/gltf-buffer":
		default:
			return nil, errors.New("scene3d: unsupported glTF data URI")
		}
		return base64.StdEncoding.DecodeString(payload)
	}
	name, err := url.PathUnescape(uri)
	name = strings.TrimPrefix(name, "./")
	if err != nil || !fs.ValidPath(name) || name == "." || strings.ContainsAny(name, "\\:\x00") || strings.ContainsAny(uri, "?#") {
		return nil, errors.New("scene3d: expected a relative resource path")
	}
	if r.resolve == nil {
		return nil, fmt.Errorf("scene3d: missing resource %q", name)
	}
	if data, found := r.files[name]; found {
		return data, nil
	}
	if len(r.files) >= 1024 || r.remaining <= 0 {
		return nil, errors.New("scene3d: model resource budget exceeded")
	}
	data, err := r.resolve(ctx, name)
	if err != nil {
		return nil, fmt.Errorf("scene3d: resource %q: %w", name, err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(data) == 0 || len(data) > r.remaining {
		return nil, errors.New("scene3d: empty or oversized model resource")
	}
	if r.files == nil {
		r.files = make(map[string][]byte)
	}
	r.remaining -= len(data)
	r.files[name] = data
	return data, nil
}

func (d *glbReader) loadBuffers(bin []byte) error {
	// A required Meshopt view may target a URI-less placeholder. The
	// fallback marker is optional. Leave these buffers unallocated.
	placeholder := make([]bool, len(d.Buffers))
	for _, name := range []string{meshoptExt, meshoptKHR} {
		if !slices.Contains(d.ExtensionsRequired, name) {
			continue
		}
		for _, view := range d.BufferViews {
			if view != nil && view.Buffer >= 0 && view.Buffer < len(placeholder) && view.Extensions[name] != nil {
				placeholder[view.Buffer] = true
			}
		}
	}
	for i, b := range d.Buffers {
		if b == nil || b.ByteLength < 1 || b.ByteLength > maxFile {
			return errors.New("scene3d: invalid glTF buffer length")
		}
		switch {
		case bin != nil && i == 0:
			if b.URI != "" || b.ByteLength > len(bin) || len(bin)-b.ByteLength > 3 {
				return errors.New("scene3d: inconsistent GLB buffer length")
			}
			b.Data = bin[:b.ByteLength]
		case b.URI == "":
			if !placeholder[i] {
				return errors.New("scene3d: missing glTF buffer URI")
			}
		default:
			data, err := d.resources.read(d.ctx, b.URI, false)
			if err != nil {
				return err
			}
			if len(data) < b.ByteLength {
				return fmt.Errorf("scene3d: truncated glTF buffer %d", i)
			}
			b.Data = data[:b.ByteLength]
		}
	}
	return nil
}
