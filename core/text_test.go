package core_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/core"
)

func TestText(t *testing.T) {
	a, err := core.NewText("lamp")
	if err != nil {
		t.Fatal(err)
	}
	if b := core.MustText("lamp"); a != b || core.TextValue(a) != core.TextValue(b) {
		t.Error("equal strings got different handles")
	}
	if core.MustText("lamp ") == a {
		t.Error("different strings got one handle")
	}
	if a.String() != "lamp" || core.Text(0).String() != "" || core.Text(1<<62).String() != "" {
		t.Error("String")
	}
	if v := core.TextValue(a); v.Kind() != core.KindText || v.Text() != a || v.String() != `text("lamp")` {
		t.Errorf("value %v", v)
	}
	if k, ok := core.ParseValueKind("text"); !ok || k != core.KindText {
		t.Error("ParseValueKind")
	}

	n := core.TextTableLen()
	for name, s := range map[string]string{
		"too long":  strings.Repeat("é", core.MaxTextLen/2+1),
		"not UTF-8": "a\xffb",
	} {
		_, err := core.NewText(s)
		if !errors.Is(err, core.ErrText) || core.CodeOf(err) != core.CodeInvalid {
			t.Errorf("%s: err %v", name, err)
		}
	}
	if core.TextTableLen() != n {
		t.Error("a rejected string entered the table")
	}
	if _, err := core.NewText(strings.Repeat("x", core.MaxTextLen)); err != nil {
		t.Errorf("text at the limit: %v", err)
	}
}

// TestTextHashAndEncoding checks that text hashes and encodes by its string,
// and that hashing it does not allocate.
func TestTextHashAndEncoding(t *testing.T) {
	sum := func(v core.Value) uint64 {
		h := core.NewStateHasher(0)
		h.Value(v)
		return h.Sum64()
	}
	door, gate := core.TextValue(core.MustText("door")), core.TextValue(core.MustText("gate"))
	if sum(door) == sum(gate) || sum(door) != sum(core.TextValue(core.MustText("door"))) {
		t.Error("text hash")
	}
	// Text hashes as its kind plus the string, as StateHasher.String feeds it.
	h := core.NewStateHasher(0)
	h.Uint32(uint32(core.KindText))
	h.String("door")
	if h.Sum64() != sum(door) {
		t.Error("text hash is not kind + string")
	}
	h = core.NewStateHasher(0)
	if n := testing.AllocsPerRun(100, func() { h.Value(door) }); n != 0 {
		t.Errorf("hashing text: %v allocs", n)
	}
	b := core.AppendField(nil, 1, door)
	if want := []byte{1, byte(core.KindText), 4, 'd', 'o', 'o', 'r'}; string(b) != string(want) {
		t.Errorf("encoding %x, want %x", b, want)
	}
}
