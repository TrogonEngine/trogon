package text

import (
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"unicode/utf8"
)

// FuzzLoc: no catalogue panics the loader or the formatter; what loads is
// within the limits table, and every key formats to a non-empty string.
func FuzzLoc(f *testing.F) {
	for _, s := range []string{
		`{"a": "b"}`,
		`{"menu.quit": "Quit", "items": {"one": "{count} item", "other": "{count} items"}}`,
		`{"x": {"few": "y"}}`,
		`{"": "empty key"}`,
		`{"a": ""}`,
		`{"a": {"other": "b", "bogus": "c"}}`,
		`{"a": "{name} and {count} and {"}`,
		`[]`, `null`, `{`, "{\"a\": \"\xff\"}",
	} {
		f.Add([]byte(s), "pt-BR", 3)
	}
	f.Fuzz(func(t *testing.T, data []byte, locale string, n int) {
		files := fstest.MapFS{"en.json": {Data: []byte(`{"base": "Base"}`)}, "pt-BR.json": {Data: data}, "xx.json": {Data: data}}
		for _, name := range []string{"en.json", "pt-BR.json"} {
			m, err := read(files, name)
			if err != nil {
				continue
			}
			if len(m) > MaxKeys {
				t.Fatalf("%d keys loaded", len(m))
			}
			for k, forms := range m {
				if k == "" || len(k) > MaxKeyBytes || forms["other"] == "" {
					t.Fatalf("bad entry %q %v", k, forms)
				}
				for _, v := range forms {
					if len(v) > MaxMessageBytes || !utf8.ValidString(v) {
						t.Fatalf("bad form %q", v)
					}
				}
			}
		}
		c, err := Load(files, locale, n%2 == 0, nil)
		if err != nil {
			return
		}
		for k := range c.local {
			if out := c.Format(k, n, map[string]string{"name": strings.Repeat("n", (n%8+8)%8)}); out == "" {
				t.Fatalf("%q formats empty", k)
			}
		}
	})
}

// TestCatalogLimits: a catalogue over a limit is refused before its
// entries are kept.
func TestCatalogLimits(t *testing.T) {
	big := `{"a": "` + strings.Repeat("x", MaxCatalogBytes) + `"}`
	longKey := `{"` + strings.Repeat("k", MaxKeyBytes+1) + `": "v"}`
	longMsg := `{"a": "` + strings.Repeat("m", MaxMessageBytes+1) + `"}`
	for name, data := range map[string]string{"file": big, "key": longKey, "message": longMsg} {
		files := fstest.MapFS{"en.json": {Data: []byte(data)}}
		if _, err := read(files, "en.json"); err == nil || !strings.Contains(err.Error(), "limit") {
			t.Errorf("%s over the limit: %v", name, err)
		}
	}
	var keys strings.Builder
	keys.WriteString("{")
	for i := range MaxKeys + 1 {
		if i > 0 {
			keys.WriteString(",")
		}
		keys.WriteString(`"k` + strconv.Itoa(i) + `": "v"`)
	}
	keys.WriteString("}")
	if _, err := read(fstest.MapFS{"en.json": {Data: []byte(keys.String())}}, "en.json"); err == nil {
		t.Error("too many keys accepted")
	}
}
