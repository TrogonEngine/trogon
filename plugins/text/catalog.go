// Package text formats localized UI and world labels before shaping.
package text

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/text/feature/plural"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

// FirstRunLocale resolves POSIX locale precedence against the available
// catalogues. Unsupported explicit choices fall back to English.
func FirstRunLocale(getenv func(string) string, available ...string) string {
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		raw := getenv(key)
		if raw == "" {
			continue
		}
		name, _, _ := strings.Cut(raw, ".")
		name, _, _ = strings.Cut(name, "@")
		name = strings.ReplaceAll(name, "_", "-")
		for _, candidate := range available {
			if strings.EqualFold(candidate, name) {
				return candidate
			}
		}
		base, _, _ := strings.Cut(name, "-")
		for _, candidate := range available {
			if strings.EqualFold(candidate, base) {
				return candidate
			}
		}
		break
	}
	return "en"
}

type forms map[string]string

// Catalog is safe for concurrent readers. Each entry in <locale>.json is
// a string or a map of CLDR plural categories with a required "other".
type Catalog struct {
	locale         string
	tag            language.Tag
	numbers        *message.Printer
	local, english map[string]forms
	log            *slog.Logger
	missing        sync.Map
	pseudo         bool
}

// Load reads the English base and an optional translation. Missing files
// fall back to English, malformed files are errors. Set pseudo for layout
// testing in development builds.
func Load(files fs.FS, locale string, pseudo bool, log *slog.Logger) (*Catalog, error) {
	base, err := read(files, "en.json")
	if err != nil {
		return nil, err
	}
	if log == nil {
		log = slog.Default()
	}
	c := &Catalog{english: base, local: base, log: log, pseudo: pseudo, locale: "en", tag: language.English}
	if locale != "" && locale != "en" {
		tag, err := language.Parse(locale)
		if err != nil {
			return nil, err
		}
		local, err := read(files, tag.String()+".json")
		if err == nil {
			c.local, c.tag, c.locale = local, tag, tag.String()
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	c.numbers = message.NewPrinter(c.tag)
	return c, nil
}

func read(files fs.FS, path string) (map[string]forms, error) {
	data, err := fs.ReadFile(files, path)
	if err != nil {
		return nil, err
	}
	var raw map[string]json.RawMessage
	if err = json.Unmarshal(data, &raw); err != nil || raw == nil || !utf8.Valid(data) {
		return nil, fmt.Errorf("%s: invalid message catalogue", path)
	}
	out := make(map[string]forms, len(raw))
	for key, b := range raw {
		var f forms
		var label string
		if b[0] == '"' && json.Unmarshal(b, &label) == nil {
			f = forms{"other": label}
		} else if err := json.Unmarshal(b, &f); err != nil {
			return nil, fmt.Errorf("%s %q: %w", path, key, err)
		}
		if key == "" || f["other"] == "" {
			return nil, fmt.Errorf("%s %q: missing key or other form", path, key)
		}
		for category, value := range f {
			switch category {
			case "zero", "one", "two", "few", "many", "other":
			default:
				return nil, fmt.Errorf("%s %q: unknown form %q", path, key, category)
			}
			if value == "" {
				return nil, fmt.Errorf("%s %q: empty %s form", path, key, category)
			}
		}
		out[key] = f
	}
	return out, nil
}

func category(tag language.Tag, n int) string {
	// Use decimal digits so the most negative int is representable too.
	digits := strconv.AppendInt(nil, int64(n), 10)
	if digits[0] == '-' {
		digits = digits[1:]
	}
	for i := range digits {
		digits[i] -= '0'
	}
	form := plural.Cardinal.MatchDigits(tag, digits, len(digits), 0)
	return [...]string{plural.Other: "other", plural.Zero: "zero", plural.One: "one", plural.Two: "two", plural.Few: "few", plural.Many: "many"}[form]
}

// Format expands {count} and named text values in one pass. Values cannot
// introduce new placeholders. Unknown arguments stay visible in the UI.
func (c *Catalog) Format(key string, count int, args map[string]string) string {
	f, tag := c.local[key], c.tag
	if f == nil {
		if _, seen := c.missing.LoadOrStore(key, true); !seen {
			c.log.Warn("missing translation", "locale", c.locale, "key", key)
		}
		f, tag = c.english[key], language.English
	}
	label := f["other"]
	if len(f) > 1 {
		if selected := f[category(tag, count)]; selected != "" {
			label = selected
		}
	}
	if label == "" {
		label = key
	}
	if strings.Contains(label, "{") {
		var b strings.Builder
		for {
			prefix, rest, ok := strings.Cut(label, "{")
			b.WriteString(prefix)
			if !ok {
				break
			}
			name, tail, ok := strings.Cut(rest, "}")
			if !ok {
				b.WriteString("{" + rest)
				break
			}
			if name == "count" {
				b.WriteString(c.numbers.Sprintf("%d", count))
			} else if v, exists := args[name]; exists {
				b.WriteString(v)
			} else {
				b.WriteString("{" + name + "}")
			}
			label = tail
		}
		label = b.String()
	}
	if c.pseudo {
		return "[" + label + strings.Repeat("~", (utf8.RuneCountInString(label)*2+4)/5) + "]"
	}
	return label
}
