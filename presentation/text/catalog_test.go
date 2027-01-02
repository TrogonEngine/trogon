package text_test

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/trogonengine/trogon/presentation/text"
)

func TestLocPlurals(t *testing.T) {
	sample := &fstest.MapFile{Data: []byte(`{"items":{"zero":"zero","one":"one","two":"two","few":"few","many":"many","other":"other"}}`)}
	files := fstest.MapFS{"en.json": sample, "pt-BR.json": sample, "ar.json": sample}
	for locale, want := range map[string]string{"en": "other one other other other other", "pt-BR": "one one other other other other", "ar": "zero one two few many other"} {
		c, err := text.Load(files, locale, false, nil)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, n := range []int{0, 1, 2, 5, 11, 100} {
			got = append(got, c.Format("items", n, nil))
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%s: %v, want %s", locale, got, want)
		}
	}
}

func TestMissingKeyFallsBack(t *testing.T) {
	files := fstest.MapFS{"pt-BR.json": {Data: []byte("{}")}, "en.json": {Data: []byte(`{"pump":{"one":"pump","other":"{count} pumps"}}`)}}
	var logs bytes.Buffer
	c, err := text.Load(files, "pt-BR", false, slog.New(slog.NewTextHandler(&logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if got := c.Format("pump", 0, nil); got != "0 pumps" {
			t.Fatal(got)
		}
	}
	if strings.Count(logs.String(), "missing translation") != 1 {
		t.Fatal(logs.String())
	}
}

func TestFirstRunLocale(t *testing.T) {
	for _, tc := range []struct{ all, msg, lang, want string }{
		{"", "", "pt_BR.UTF-8", "pt-BR"}, {"", "", "C", "en"}, {"", "pt_BR", "C", "pt-BR"}, {"C", "pt_BR", "pt_BR", "en"}, {"", "", "ja_JP", "en"}, {"", "", "", "en"},
	} {
		env := map[string]string{"LC_ALL": tc.all, "LC_MESSAGES": tc.msg, "LANG": tc.lang}
		if got := text.FirstRunLocale(func(k string) string { return env[k] }, "en", "pt-BR"); got != tc.want {
			t.Errorf("%v: %q", tc, got)
		}
	}
}

func TestFormatPlaceholders(t *testing.T) {
	files := fstest.MapFS{
		"en.json":    {Data: []byte(`{"label":"résumé"}`)},
		"pt-BR.json": {Data: []byte(`{"label":"{name} {count} {missing}"}`)},
	}
	c, err := text.Load(files, "pt-BR", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Format("label", 1200, map[string]string{"name": "{count}"}); got != "{count} 1.200 {missing}" {
		t.Fatal(got)
	}
	c, err = text.Load(files, "en", true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.Format("label", 0, nil); got != "[résumé~~~]" {
		t.Fatal(got)
	}
}

func TestBadMessages(t *testing.T) {
	for _, s := range []string{`{"bad":null}`, `{"bad":{"one":"missing other"}}`, `{"bad":{"typo":"x","other":"x"}}`, `{"bad":7}`, `null`} {
		if _, err := text.Load(fstest.MapFS{"en.json": {Data: []byte(s)}}, "en", false, nil); err == nil {
			t.Errorf("accepted %s", s)
		}
	}
}
