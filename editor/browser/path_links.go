package browser

import (
	"bytes"
	"encoding/binary"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/url"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/editor/character"
	projectcfg "github.com/trogonengine/trogon/editor/project"
)

// Byte ranges refer to the original quoted token. Replacing only that
// token preserves unrelated fields, number spellings and embedded buffers.
type pathSpan struct {
	start, end         int
	relative, absolute bool
	uri                bool // percent-encoded
	suffix             string
}

func assetRoot(name string) string {
	if strings.HasPrefix(name, "assets/") {
		return "assets"
	}
	return "."
}

func relativeTarget(from, ref string) (string, error) {
	target := path.Join(path.Dir(from), ref)
	if strings.HasPrefix(ref, "/") {
		target = path.Join(assetRoot(from), ref[1:])
	}
	if !valid(target) || target == "." || strings.ContainsAny(ref, ":\x00\\") || assetRoot(from) == "assets" && assetRoot(target) != "assets" {
		return "", fmt.Errorf("invalid reference %q in %s", ref, from)
	}
	return target, nil
}

func (b Binding) spelling(from, target string) (string, error) {
	if !b.span.relative {
		return target + b.span.suffix, nil
	}
	var ref string
	if b.span.absolute {
		ref = "/" + strings.TrimPrefix(target, assetRoot(from)+"/")
	} else {
		r, err := filepath.Rel(filepath.FromSlash(path.Dir(from)), filepath.FromSlash(target))
		if err != nil {
			return "", err
		}
		ref = filepath.ToSlash(r)
	}
	if t, err := relativeTarget(from, ref); err != nil || t != target {
		return "", fmt.Errorf("cannot link %s to %s", from, target)
	}
	if b.span.uri {
		ref = (&url.URL{Path: ref}).EscapedPath()
	}
	return ref, nil
}

func glbJSON(data []byte) ([]byte, error) {
	le := binary.LittleEndian
	if len(data) < 20 || string(data[:4]) != "glTF" || le.Uint32(data[4:]) != 2 || int(le.Uint32(data[8:])) != len(data) || string(data[16:20]) != "JSON" {
		return nil, fmt.Errorf("invalid GLB header")
	}
	n := int(le.Uint32(data[12:]))
	if n < 0 || n > len(data)-20 || n%4 != 0 {
		return nil, fmt.Errorf("invalid GLB JSON length")
	}
	return data[20 : 20+n], nil
}

func pathLinks(name string, data []byte) ([]Binding, error) {
	ext := strings.ToLower(path.Ext(name))
	var links []Binding
	add := func(field, value string, span pathSpan) error {
		target := value
		if span.relative {
			if span.uri {
				if name, err := url.PathUnescape(value); err == nil {
					value = name
				}
			}
			var err error
			target, err = relativeTarget(name, value)
			if err != nil {
				return err
			}
			span.absolute = strings.HasPrefix(value, "/")
		} else if !valid(target) || target == "." {
			return fmt.Errorf("%s: invalid project path %q", field, value)
		}
		links = append(links, Binding{From: name, Field: field, Target: target, Node: strings.TrimPrefix(span.suffix, "#"), span: span})
		return nil
	}
	if ext == ".wgsl" {
		pos := 0
		for line := range strings.Lines(string(data)) {
			trim := strings.TrimSpace(line)
			if rest, ok := strings.CutPrefix(trim, "#include"); ok && (rest == "" || strings.ContainsRune(" \t\"", rune(rest[0]))) {
				arg := strings.TrimSpace(rest)
				ref, err := strconv.Unquote(arg)
				if err != nil || ref == "" || arg[0] != '"' {
					return nil, fmt.Errorf("invalid shader include %q", arg)
				}
				off := pos + strings.Index(line, arg)
				if err := add(fmt.Sprintf("include[%d]", len(links)), ref, pathSpan{start: off, end: off + len(arg), relative: true}); err != nil {
					return nil, err
				}
			}
			pos += len(line)
		}
		return links, nil
	}
	if ext == ".character" {
		if _, err := character.Parse(data); err != nil {
			return nil, err
		}
	}
	if ext == ".glb" {
		var err error
		data, err = glbJSON(data)
		if err != nil {
			return nil, err
		}
	}
	dec := jsontext.NewDecoder(bytes.NewReader(data))
	for {
		if dec.PeekKind() != '"' {
			_, err := dec.ReadToken()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, err
			}
			continue
		}
		raw, err := dec.ReadValue()
		if err != nil {
			return nil, err
		}
		depth := dec.StackDepth()
		k, n := dec.StackIndex(depth)
		if k == '{' && n%2 != 0 {
			continue
		}
		field := string(dec.StackPointer())
		parts := strings.Split(field, "/")
		model := character.IsSource(name) && len(parts) == 4 && (parts[1] == "images" || parts[1] == "buffers") && parts[3] == "uri"
		part := ext == ".character" && len(parts) == 3 && parts[1] == "parts"
		line := ext == ".character" && len(parts) > 1 && parts[1] == "lines" && (len(parts) == 4 && parts[3] == "audio" || len(parts) == 5 && parts[3] == "clip" && parts[4] == "source")
		startup := name == projectcfg.SettingsFile && (field == "/game_scene" || field == "/startup/character" || field == "/startup/screen" || strings.HasPrefix(field, "/startup/scenes/"))
		if !model && !part && !line && !startup {
			continue
		}
		if model && bytes.HasPrefix(raw, []byte(`"data:`)) {
			continue
		}
		var value string
		if err := json.Unmarshal(raw, &value); err != nil {
			return nil, err
		}
		if value == "" || model && strings.HasPrefix(value, "data:") {
			continue
		}
		end := int(dec.InputOffset())
		span := pathSpan{start: end - len(raw), end: end, relative: model, uri: model}
		if part {
			src, node, err := character.SplitPart(value)
			if err != nil {
				return nil, err
			}
			value, span.suffix = src, "#"+node
		}
		if err := add(field, value, span); err != nil {
			return nil, err
		}
	}
	if _, n := dec.StackIndex(0); n != 1 {
		return nil, fmt.Errorf("expected one document")
	}
	return links, nil
}
