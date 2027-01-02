package integration_test

import (
	"testing"
	"testing/fstest"

	"github.com/trogonengine/trogon/presentation/text"
	"github.com/trogonengine/trogon/presentation/ui/i18n"
)

// The same quantity should read the same way in a world label and a menu.
func TestCatalogAndUIPlurals(t *testing.T) {
	sample := &fstest.MapFile{Data: []byte(`{"items":{"one":"one","two":"two","few":"few","many":"many","zero":"zero","other":"other"}}`)}
	for _, tc := range []struct {
		tag   string
		count int
		want  string
	}{
		{"pt-PT", 0, "other"}, {"pt-BR", 0, "one"}, {"he", 2, "two"}, {"cs", -2, "few"},
		{"ga", 2, "two"}, {"ar", 0, "zero"}, {"ru", 11, "many"}, {"en", -1, "one"},
	} {
		catalog, err := text.Load(fstest.MapFS{"en.json": sample, tc.tag + ".json": sample}, tc.tag, false, nil)
		if err != nil {
			t.Fatal(err)
		}
		tag := i18n.ParseLocale(tc.tag)
		b := i18n.NewBundle(tag)
		b.SetPlural("items", i18n.PluralForms{Zero: "zero", One: "one", Two: "two", Few: "few", Many: "many", Other: "other"})
		tr := i18n.NewTranslator(tag)
		tr.AddBundle(b)
		a, ui := catalog.Format("items", tc.count, nil), tr.Tpf("items", tc.count)
		if a != tc.want || ui != tc.want {
			t.Errorf("%s count %d: catalog %q, UI %q, want %q", tc.tag, tc.count, a, ui, tc.want)
		}
	}
}
