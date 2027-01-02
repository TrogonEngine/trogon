package designer

import (
	"strings"

	"github.com/trogonengine/trogon/presentation/ui/screen"
)

// showValue returns a value as the inspector shows it, which is simpler than
// in the file: a text has no quotes, and the name of a value of the program
// that stands in for a text has braces.
func showValue(k screen.Kind, v screen.Value) string {
	switch {
	case v.Kind == screen.NoValue:
		return ""
	case k == screen.KindAny:
		return v.String()
	case v.Kind == screen.Name && (k == screen.KindText || k == screen.KindTexts):
		return "{" + v.Text + "}"
	case v.Kind == screen.List:
		parts := make([]string, len(v.List))
		for i, e := range v.List {
			// Keep the quoted form when splitting or trimming would change a label.
			if k == screen.KindTexts && (e.Text == "" || strings.ContainsAny(e.Text, ",\n\r") || strings.TrimSpace(e.Text) != e.Text) {
				return v.String()
			}
			parts[i] = e.Text
		}
		shown := strings.Join(parts, ", ")
		if k == screen.KindTexts && (shown == "" || strings.HasPrefix(shown, "{") || strings.HasPrefix(shown, "[")) {
			return v.String() // distinguish literal labels from a binding or list
		}
		return shown
	}
	return v.Text
}

// readValue is the opposite of showValue. Nothing removes the property.
func readValue(k screen.Kind, s string) (screen.Value, error) {
	trimmed := strings.TrimSpace(s)
	if s == "" || trimmed == "" && k != screen.KindText {
		return screen.Value{}, nil
	}
	if in, ok := strings.CutPrefix(trimmed, "{"); ok {
		if name, ok := strings.CutSuffix(in, "}"); ok && name != "" {
			if v, err := screen.ParseValue(name); err == nil && v.Kind == screen.Name {
				return v, nil
			}
		}
	}
	switch k {
	case screen.KindText, screen.KindKey:
		return screen.StringValue(s), nil
	case screen.KindColor:
		if strings.HasPrefix(trimmed, "#") {
			return screen.StringValue(trimmed), nil
		}
	case screen.KindSides:
		if strings.Contains(trimmed, ",") && !strings.HasPrefix(trimmed, "[") {
			trimmed = "[" + trimmed + "]"
		}
	case screen.KindTexts:
		return readTexts(trimmed)
	case screen.KindNumbers, screen.KindColors:
		return readList(k, trimmed)
	}
	return screen.ParseValue(trimmed)
}

// readTexts accepts a comma-separated sequence or a quoted screen list.
func readTexts(s string) (screen.Value, error) {
	if rest, ok := strings.CutPrefix(s, "["); ok {
		rest = strings.TrimSpace(rest)
		if strings.HasPrefix(rest, `"`) || rest == "]" {
			return screen.ParseValue(s)
		}
	}
	v := screen.Value{Kind: screen.List}
	for part := range strings.SplitSeq(s, ",") {
		v.List = append(v.List, screen.StringValue(strings.TrimSpace(part)))
	}
	return v, nil
}

// readList reads numbers or colors.
func readList(k screen.Kind, s string) (screen.Value, error) {
	v := screen.Value{Kind: screen.List}
	for part := range strings.SplitSeq(strings.Trim(s, "[]"), ",") {
		part = strings.Trim(strings.TrimSpace(part), `"`)
		if part == "" { // the next one is still to be written
			continue
		}
		if k == screen.KindColors && strings.HasPrefix(part, "#") {
			v.List = append(v.List, screen.StringValue(part))
			continue
		}
		e, err := screen.ParseValue(part)
		if err != nil {
			return screen.Value{}, err
		}
		v.List = append(v.List, e)
	}
	return v, nil
}
