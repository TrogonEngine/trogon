package bake

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"

	"github.com/qmuntal/gltf"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

const (
	dracoExt   = "KHR_draco_mesh_compression"
	meshoptExt = "EXT_meshopt_compression"
	meshoptKHR = "KHR_meshopt_compression"
	basisExt   = "KHR_texture_basisu"
)

// Meshopt compression permits a URI-less placeholder for decoded
// views. The generic decoder stops there. Finish loading only the real
// buffers with the same confined resolver. Never allocate the placeholder.
func decodeGLTF(in *ImportContext, d *gltf.Document) (err error) {
	// The decoder trusts its input: a null buffer or a negative length makes
	// it panic.
	defer func() {
		if v := recover(); v != nil {
			err = corrupt("invalid glTF structure: %v", v)
		}
	}()
	err = gltf.NewDecoderFS(glbReader(in.Source), gltfFS{in}).Decode(d)
	if err == nil || err.Error() != "gltf: buffer without URI" || (!slices.Contains(d.ExtensionsRequired, meshoptExt) && !slices.Contains(d.ExtensionsRequired, meshoptKHR)) {
		return err
	}
	if len(d.Buffers) > in.Limits.MaxGLTFElements || len(d.BufferViews) > in.Limits.MaxGLTFElements {
		return assets.ErrLimit
	}
	placeholders := make([]bool, len(d.Buffers))
	for _, v := range d.BufferViews {
		if v != nil && v.Buffer >= 0 && v.Buffer < len(placeholders) && (v.Extensions[meshoptExt] != nil || v.Extensions[meshoptKHR] != nil) {
			placeholders[v.Buffer] = true
		}
	}
	for i, b := range d.Buffers {
		if b == nil || b.ByteLength < 1 {
			return corrupt("invalid buffer %d", i)
		}
		if b.Data != nil {
			continue
		}
		if b.URI == "" {
			if !placeholders[i] {
				return err
			}
			continue
		}
		raw, e := json.Marshal(gltf.Document{Asset: gltf.Asset{Version: "2.0"}, Buffers: []*gltf.Buffer{b}})
		if e != nil {
			return e
		}
		var doc gltf.Document
		if e = gltf.NewDecoderFS(bytes.NewReader(raw), gltfFS{in}).Decode(&doc); e != nil {
			return e
		}
		b.Data = doc.Buffers[0].Data
	}
	return nil
}

// glbReader reads a glTF or GLB file without the white space after the JSON of
// a GLB. The decoder stops at the end of the JSON object and takes what it has
// not read of the padding for the next chunk.
func glbReader(src []byte) io.Reader {
	const header = 20 // of the file and of its first chunk
	if len(src) < header || string(src[:4]) != "glTF" {
		return bytes.NewReader(src)
	}
	n := binary.LittleEndian.Uint32(src[12:])
	if uint64(n) > uint64(len(src)-header) {
		return bytes.NewReader(src)
	}
	text := bytes.TrimRight(src[header:header+int(n)], " \t\r\n")
	head := binary.LittleEndian.AppendUint32(slices.Clone(src[:12]), uint32(len(text)))
	head = append(head, src[16:header]...)
	return io.MultiReader(bytes.NewReader(head), bytes.NewReader(text), bytes.NewReader(src[header+int(n):]))
}

type meshoptView struct {
	Buffer     *int   `json:"buffer"`
	ByteOffset int    `json:"byteOffset"`
	ByteLength int    `json:"byteLength"`
	ByteStride int    `json:"byteStride"`
	Count      int    `json:"count"`
	Mode       string `json:"mode"`
	Filter     string `json:"filter"`
}

func (im *gltfImport) decodeView(v *gltf.BufferView, name string, ext any, remaining *int64) error {
	var x meshoptView
	if readLightExtension(ext, &x) != nil || x.Buffer == nil || *x.Buffer < 0 || *x.Buffer >= len(im.doc.Buffers) || im.doc.Buffers[*x.Buffer] == nil {
		return corrupt("invalid meshopt source")
	}
	if v.Buffer < 0 || v.Buffer >= len(im.doc.Buffers) || im.doc.Buffers[v.Buffer] == nil ||
		v.ByteOffset < 0 || v.ByteLength < 1 || v.ByteLength > im.doc.Buffers[v.Buffer].ByteLength ||
		v.ByteOffset > im.doc.Buffers[v.Buffer].ByteLength-v.ByteLength {
		return corrupt("invalid meshopt fallback range")
	}
	src := im.doc.Buffers[*x.Buffer].Data
	n, s := x.Count, x.ByteStride
	if x.ByteOffset < 0 || x.ByteLength <= 0 || x.ByteOffset > len(src)-x.ByteLength || n < 1 || s < 1 || s > 256 || v.ByteStride != 0 && v.ByteStride != s || v.ByteLength <= 0 || v.ByteLength%s != 0 || v.ByteLength/s != n {
		return corrupt("invalid meshopt byte range or stride")
	}
	if x.Filter == "" {
		x.Filter = "NONE"
	}
	switch x.Mode {
	case "ATTRIBUTES":
		if s%4 != 0 {
			return corrupt("invalid attribute stride")
		}
		switch x.Filter {
		case "NONE", "EXPONENTIAL":
		case "OCTAHEDRAL":
			if s != 4 && s != 8 {
				return corrupt("invalid octahedral stride")
			}
		case "COLOR":
			if name != meshoptKHR || (s != 4 && s != 8) {
				return corrupt("invalid meshopt color filter")
			}
		case "QUATERNION":
			if s != 8 {
				return corrupt("invalid quaternion stride")
			}
		default:
			return fmt.Errorf("%w: meshopt filter %q", assets.ErrUnsupported, x.Filter)
		}
	case "TRIANGLES", "INDICES":
		if s != 2 && s != 4 || x.Filter != "NONE" || x.Mode == "TRIANGLES" && n%3 != 0 {
			return corrupt("invalid compressed index view")
		}
	default:
		return corrupt("invalid meshopt mode")
	}
	if int64(v.ByteLength) > *remaining {
		return assets.ErrLimit
	}
	data, err := im.codec.run(im.ctx, "meshopt", x, src[x.ByteOffset:x.ByteOffset+x.ByteLength], v.ByteLength)
	if err != nil {
		return err
	}
	*remaining -= int64(len(data))
	v.Buffer, v.ByteOffset = len(im.doc.Buffers), 0
	im.doc.Buffers = append(im.doc.Buffers, &gltf.Buffer{ByteLength: len(data), Data: data})
	return nil
}

type dracoAttr struct {
	ID                uint32
	Components, Bytes int
	Type              gltf.ComponentType
}
type dracoRequest struct {
	Vertices, Indices, IndexSize, Bytes int
	Attributes                          []dracoAttr
}

func (im *gltfImport) decodePrimitive(p *gltf.Primitive, ext any, remaining *int64) error {
	var src struct {
		BufferView *int              `json:"bufferView"`
		Attributes map[string]uint32 `json:"attributes"`
	}
	if readLightExtension(ext, &src) != nil || src.BufferView == nil || p.Indices == nil || p.Mode != gltf.PrimitiveTriangles {
		return corrupt("expected indexed Draco triangles")
	}
	if _, ok := src.Attributes["POSITION"]; !ok {
		return corrupt("missing Draco POSITION")
	}
	if err := im.checkView(*src.BufferView, 0, 1, 1); err != nil {
		return err
	}
	d := im.doc
	view := d.BufferViews[*src.BufferView]
	compressed := d.Buffers[view.Buffer].Data[view.ByteOffset : view.ByteOffset+view.ByteLength]
	indices, err := im.accessor(*p.Indices, im.lim.MaxIndices)
	if err != nil {
		return err
	}
	if indices.Count <= 0 || indices.Count%3 != 0 || indices.Type != gltf.AccessorScalar || indices.ComponentType != gltf.ComponentUbyte && indices.ComponentType != gltf.ComponentUshort && indices.ComponentType != gltf.ComponentUint {
		return corrupt("invalid Draco indices")
	}
	cfg := dracoRequest{Indices: indices.Count, IndexSize: indices.ComponentType.ByteSize()}
	cfg.Bytes = cfg.Indices * cfg.IndexSize
	if len(src.Attributes) > 64 || int64(cfg.Bytes) > *remaining {
		return assets.ErrLimit
	}
	names := slices.Sorted(maps.Keys(src.Attributes))
	for _, name := range names {
		k, ok := p.Attributes[name]
		if !ok {
			return corrupt("Draco attribute %s has no accessor", name)
		}
		a, err := im.accessor(k, im.lim.MaxVertices)
		if err != nil {
			return err
		}
		if a.Count < 1 || cfg.Vertices != 0 && a.Count != cfg.Vertices || a.Type.Components() > 4 {
			return corrupt("invalid Draco attribute %s", name)
		}
		cfg.Vertices = a.Count
		size := a.Count * gltf.SizeOfElement(a.ComponentType, a.Type)
		if int64(size) > *remaining-int64(cfg.Bytes) {
			return assets.ErrLimit
		}
		cfg.Attributes = append(cfg.Attributes, dracoAttr{src.Attributes[name], a.Type.Components(), size, a.ComponentType})
		cfg.Bytes += size
	}
	data, err := im.codec.run(im.ctx, "draco", cfg, compressed, cfg.Bytes)
	if err != nil {
		return err
	}
	*remaining -= int64(len(data))
	// Clone accessors because a fallback may be shared by other primitives.
	install := func(k, size int) int {
		a := *d.Accessors[k]
		a.ByteOffset = 0
		view := len(d.BufferViews)
		a.BufferView = &view
		d.BufferViews = append(d.BufferViews, &gltf.BufferView{Buffer: len(d.Buffers), ByteLength: size})
		d.Buffers = append(d.Buffers, &gltf.Buffer{ByteLength: size, Data: data[:size:size]})
		data = data[size:]
		d.Accessors = append(d.Accessors, &a)
		return len(d.Accessors) - 1
	}
	for i, name := range names {
		p.Attributes[name] = install(p.Attributes[name], cfg.Attributes[i].Bytes)
	}
	index := install(*p.Indices, len(data))
	p.Indices = &index
	return nil
}

func (im *gltfImport) decompress() error {
	d := im.doc
	remaining := im.lim.MaxFileBytes
	fallback := func(ext string, err error) bool {
		if !errors.Is(err, assets.ErrUnsupported) || slices.Contains(d.ExtensionsRequired, ext) {
			return false
		}
		im.warn(ext, "%s unavailable, using core fallback", ext)
		return true
	}
	for i, b := range d.Buffers {
		if b != nil && b.Extensions[meshoptExt] != nil && b.Extensions[meshoptKHR] != nil {
			return corrupt("overlapping meshopt extensions on buffer %d", i)
		}
	}
	for i, v := range d.BufferViews {
		if v == nil {
			continue
		}
		name := meshoptExt
		if v.Extensions[meshoptKHR] != nil {
			if v.Extensions[meshoptExt] != nil {
				return corrupt("overlapping meshopt extensions on view %d", i)
			}
			name = meshoptKHR
		}
		if ext, ok := v.Extensions[name]; ok {
			if err := im.decodeView(v, name, ext, &remaining); err != nil && !fallback(name, err) {
				return fmt.Errorf("%s view %d: %w", name, i, err)
			}
		}
	}
	for i, m := range d.Meshes {
		for j, p := range m.Primitives {
			if ext, ok := p.Extensions[dracoExt]; ok {
				if err := im.decodePrimitive(p, ext, &remaining); err != nil && !fallback(dracoExt, err) {
					return fmt.Errorf("%s mesh %d primitive %d: %w", dracoExt, i, j, err)
				}
			}
		}
	}
	return nil
}
