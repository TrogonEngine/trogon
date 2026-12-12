package main

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
)

// plistEntry is one key of a property-list dictionary. Value is a string
// or a bool.
type plistEntry struct {
	Key   string
	Value any
}

const plistHeader = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
`

// encodePlist writes entries as an XML property list holding one
// dictionary.
func encodePlist(entries []plistEntry) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(plistHeader)
	esc := func(s string) string {
		var e bytes.Buffer
		_ = xml.EscapeText(&e, []byte(s))
		return e.String()
	}
	for _, e := range entries {
		fmt.Fprintf(&b, "\t<key>%s</key>\n", esc(e.Key))
		switch v := e.Value.(type) {
		case string:
			fmt.Fprintf(&b, "\t<string>%s</string>\n", esc(v))
		case bool:
			fmt.Fprintf(&b, "\t<%s/>\n", strconv.FormatBool(v))
		default:
			return nil, fmt.Errorf("plist key %s: unsupported value %T", e.Key, e.Value)
		}
	}
	b.WriteString("</dict>\n</plist>\n")
	return b.Bytes(), nil
}

// decodePlist reads back a property list of one flat dictionary of
// strings and booleans, the subset encodePlist writes. It is strict: any
// other element is an error, so the test catches a malformed file.
func decodePlist(data []byte) (map[string]any, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	d.Strict = true
	var path []string
	out := map[string]any{}
	key := ""
	var text bytes.Buffer
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			path = append(path, t.Name.Local)
			text.Reset()
			switch {
			case len(path) == 1 && t.Name.Local == "plist":
			case len(path) == 2 && t.Name.Local == "dict":
			case len(path) == 3 && (t.Name.Local == "key" || t.Name.Local == "string"):
			case len(path) == 3 && (t.Name.Local == "true" || t.Name.Local == "false"):
				if key == "" {
					return nil, fmt.Errorf("<%s/> without a key", t.Name.Local)
				}
				out[key] = t.Name.Local == "true"
				key = ""
			default:
				return nil, fmt.Errorf("unexpected <%s> at depth %d", t.Name.Local, len(path))
			}
		case xml.CharData:
			text.Write(t)
		case xml.EndElement:
			switch t.Name.Local {
			case "key":
				if key != "" {
					return nil, fmt.Errorf("key %q has no value", key)
				}
				key = text.String()
				if _, dup := out[key]; dup {
					return nil, fmt.Errorf("duplicate key %q", key)
				}
			case "string":
				if key == "" {
					return nil, fmt.Errorf("string %q without a key", text.String())
				}
				out[key] = text.String()
				key = ""
			}
			path = path[:len(path)-1]
		}
	}
	if key != "" {
		return nil, fmt.Errorf("key %q has no value", key)
	}
	return out, nil
}
