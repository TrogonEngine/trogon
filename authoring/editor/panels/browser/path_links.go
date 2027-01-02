package browser

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"encoding/xml"
	"fmt"
	"io"
	"net/url"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/trogonengine/trogon/authoring/editor/panels/character"
	projectcfg "github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/presentation/ui/screen"
)

// Byte ranges refer to the original quoted token. Replacing only that
// token preserves unrelated fields, number spellings and embedded buffers.
type pathSpan struct {
	start, end         int
	relative, absolute bool
	uri                bool   // percent-encoded
	prefix             string // of the document, which stands before a relative path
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
	if p := b.span.prefix; p != "" {
		if rest, ok := strings.CutPrefix(ref, p); ok && rest != "" && rest[0] != '/' {
			return rest, nil
		}
		return "/" + strings.TrimPrefix(target, assetRoot(from)+"/"), nil // which takes no prefix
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

// screenLinks finds the files that a screen names. Those are the pictures: the
// source of an Image and the icons of a list or grid, also under a condition,
// and any text that a form gets in a property, or that is the default of one.
// Target is then the text as it is written, relative to the folder of the
// screen. And there are the widgets: each can be a form, which is a screen of
// the same folder.
func screenLinks(data []byte) ([]Binding, error) {
	var found []Binding
	prop, list := "", false // the property whose value is being read
	var last pathSpan       // the word before, which is a widget if a brace follows
	when := false           // the words before the brace are a condition
	own := false            // the property is declared here, and prop is its name
	var open []string       // the widgets around, from the outside
	for i := 0; i < len(data); {
		start := i
		switch c := data[i]; {
		case c == '/' && i+1 < len(data) && data[i+1] == '/':
			for i < len(data) && data[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(data) && data[i+1] == '*':
			n := bytes.Index(data[i+2:], []byte("*/"))
			if n < 0 {
				return nil, fmt.Errorf("comment without an end in line %d", 1+bytes.Count(data[:start], []byte("\n")))
			}
			i += n + 4
		case c == '"':
			last = pathSpan{}
			for i++; i < len(data) && data[i] != '"' && data[i] != '\n'; i++ {
				if data[i] == '\\' {
					i++
				}
			}
			if i >= len(data) || data[i] != '"' {
				return nil, fmt.Errorf("text without an end in line %d", 1+bytes.Count(data[:start], []byte("\n")))
			}
			i++
			if prop == "source" || prop == "icons" {
				var value string
				if err := json.Unmarshal(data[start:i], &value); err != nil {
					return nil, fmt.Errorf("%s: %w", prop, err)
				}
				found = append(found, Binding{Field: prop, Target: value, span: pathSpan{start: start, end: i, relative: true}})
			} else if prop != "" && (own || len(open) > 0) {
				var value string
				if json.Unmarshal(data[start:i], &value) == nil {
					l := Binding{Field: prop, Target: value, span: pathSpan{start: start, end: i, relative: true}, optional: true}
					if !own {
						l.widget = open[len(open)-1]
					}
					found = append(found, l)
				}
			}
			if !list {
				prop = ""
			}
		case c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= utf8.RuneSelf:
			for i < len(data) && (data[i] == '_' || data[i] == '.' || data[i] >= utf8.RuneSelf || data[i] >= 'a' && data[i] <= 'z' || data[i] >= 'A' && data[i] <= 'Z' || data[i] >= '0' && data[i] <= '9') {
				i++
			}
			word := string(data[start:i])
			declared := string(data[last.start:last.end]) == "property"
			last = pathSpan{start: start, end: i, relative: true}
			for i < len(data) && (data[i] == ' ' || data[i] == '\t') {
				i++
			}
			if i < len(data) && data[i] == ':' {
				prop, own, list, last = word, declared, false, pathSpan{}
				i++
			} else if !list {
				prop = ""
				when = when || word == "when"
			}
		default:
			switch c {
			case '[':
				list = prop != ""
			case ']', '{', '}', ';':
				prop, list = "", false
			}
			if c == '}' && len(open) > 0 {
				open = open[:len(open)-1]
			}
			if c == '{' {
				widget := string(data[last.start:last.end])
				if when && len(open) > 0 {
					widget = open[len(open)-1]
				}
				open = append(open, widget)
				if last.end > 0 && !when {
					found = append(found, Binding{Field: "form", Target: widget + screen.Ext, span: last, form: true})
				}
				when = false
			}
			if !unicode.IsSpace(rune(c)) {
				last = pathSpan{}
			}
			i++
		}
	}
	return found, nil
}

// materialXLinks finds the images and includes of a MaterialX document, as
// its importer resolves them.
func materialXLinks(data []byte) ([]Binding, error) {
	var found []Binding
	prefixes := []string{""} // the fileprefix that holds in each open element
	dec := xml.NewDecoder(bytes.NewReader(data))
	for {
		start := int(dec.InputOffset())
		tok, err := dec.Token()
		if err == io.EOF {
			return found, nil
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.EndElement:
			prefixes = prefixes[:len(prefixes)-1]
		case xml.StartElement:
			prefix, file := prefixes[len(prefixes)-1], false
			for _, a := range t.Attr {
				switch a.Name.Local {
				case "fileprefix":
					prefix = cmp.Or(a.Value, prefix)
				case "type":
					file = a.Value == "filename"
				}
			}
			prefixes = append(prefixes, prefix)
			for _, a := range t.Attr {
				// Only values have quotes in a start tag, and they have the
				// order of the attributes.
				for data[start] != '"' && data[start] != '\'' {
					start++
				}
				span := pathSpan{start: start, end: start + 2 + bytes.IndexByte(data[start+1:], data[start]), relative: true}
				start = span.end
				switch {
				case a.Name.Local == "href" && t.Name.Local == "include":
					// Exporters name the standard library, which is built in.
					found = append(found, Binding{Field: "include", Target: a.Value, span: span, optional: true})
				case a.Name.Local == "value" && file && a.Value != "" && !strings.Contains(a.Value, "<"): // which stands for several images
					ref := a.Value
					if !strings.HasPrefix(ref, "/") {
						ref, span.prefix = prefix+ref, prefix
					}
					found = append(found, Binding{Field: "image", Target: ref, span: span})
				}
			}
		}
	}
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
	if ext == ".screen" {
		found, err := screenLinks(data)
		if err != nil {
			return nil, err
		}
		for i, l := range found {
			// Text with a name in braces comes from the game's data. What is no
			// path inside the project is no file that a screen could open.
			if l.Target == "" || strings.HasPrefix(l.Target, "/") || strings.Contains(l.Target, "{") {
				continue
			}
			if l.optional && (importer(l.Target) == nil || importer(l.Target).Name() != (bake.TextureImporter{}).Name()) {
				continue // the text of a property is mostly no picture
			}
			if _, err := relativeTarget(name, l.Target); err == nil {
				if err := add(fmt.Sprintf("%s[%d]", l.Field, i), l.Target, l.span); err != nil {
					return nil, err
				}
				to := &links[len(links)-1]
				to.form, to.optional, to.widget = l.form, l.optional, l.widget
			}
		}
		return links, nil
	}
	if ext == ".mtlx" {
		found, err := materialXLinks(data)
		if err != nil {
			return nil, err
		}
		for i, l := range found {
			// The importer does without a file outside of the project.
			if _, err := relativeTarget(name, l.Target); err == nil {
				if err := add(fmt.Sprintf("%s[%d]", l.Field, i), l.Target, l.span); err != nil {
					return nil, err
				}
				links[len(links)-1].optional = l.optional
			}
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
		setup := field
		if len(parts) > 3 && parts[1] == "profiles" {
			setup = "/" + strings.Join(parts[3:], "/") // a named profile has the same fields
		}
		startup := name == projectcfg.SettingsFile && (setup == "/game_scene" || setup == "/startup/character" || setup == "/startup/screen" || strings.HasPrefix(setup, "/startup/scenes/"))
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
