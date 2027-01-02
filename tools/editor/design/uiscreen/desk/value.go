package desk

import (
	"strings"

	"github.com/trogonengine/trogon/presentation/ui/screen"
)

// show returns a value as the inspector has it: a text without quotes, and
// the name of a value of the game in braces.
func show(k screen.Kind, v screen.Value) string {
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
			// Splitting again would change such a label, so it keeps its quotes.
			if k == screen.KindTexts && (e.Text == "" || strings.ContainsAny(e.Text, ",\n\r") || strings.TrimSpace(e.Text) != e.Text) {
				return v.String()
			}
			parts[i] = e.Text
		}
		s := strings.Join(parts, ", ")
		if k == screen.KindTexts && (s == "" || strings.HasPrefix(s, "{") || strings.HasPrefix(s, "[")) {
			return v.String()
		}
		return s
	}
	return v.Text
}

// read is the opposite of show. Nothing removes the property.
func read(k screen.Kind, s string) (screen.Value, error) {
	t := strings.TrimSpace(s)
	if s == "" || t == "" && k != screen.KindText {
		return screen.Value{}, nil
	}
	if in, ok := strings.CutPrefix(t, "{"); ok {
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
		if strings.HasPrefix(t, "#") {
			return screen.StringValue(t), nil
		}
	case screen.KindSides:
		if strings.Contains(t, ",") && !strings.HasPrefix(t, "[") {
			t = "[" + t + "]"
		}
	case screen.KindTexts:
		if rest, ok := strings.CutPrefix(t, "["); ok {
			if rest = strings.TrimSpace(rest); strings.HasPrefix(rest, `"`) || rest == "]" {
				return screen.ParseValue(t)
			}
		}
		v := screen.Value{Kind: screen.List}
		for part := range strings.SplitSeq(t, ",") {
			v.List = append(v.List, screen.StringValue(strings.TrimSpace(part)))
		}
		return v, nil
	case screen.KindNumbers, screen.KindColors:
		v := screen.Value{Kind: screen.List}
		for part := range strings.SplitSeq(strings.Trim(t, "[]"), ",") {
			part = strings.Trim(strings.TrimSpace(part), `"`)
			switch {
			case part == "": // the next one is still to be written
			case k == screen.KindColors && strings.HasPrefix(part, "#"):
				v.List = append(v.List, screen.StringValue(part))
			default:
				e, err := screen.ParseValue(part)
				if err != nil {
					return screen.Value{}, err
				}
				v.List = append(v.List, e)
			}
		}
		return v, nil
	}
	return screen.ParseValue(t)
}

func hint(p screen.Prop) string {
	switch p.Kind {
	case screen.KindSize:
		return "fill, hug or 120"
	case screen.KindColor:
		return "primary, #f80"
	case screen.KindSides:
		return "Left, top, right, bottom"
	case screen.KindNumbers:
		return "0, 0.5, 1"
	case screen.KindColors:
		return "#fff, #f80"
	case screen.KindTexts:
		return "One, Two"
	case screen.KindAction:
		return "app.save"
	case screen.KindText:
		if p.Live {
			return "text or {value}"
		}
	case screen.KindNumber, screen.KindBool, screen.KindAny:
		if p.Live {
			return "number or name"
		}
	}
	return ""
}
