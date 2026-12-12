package bake

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func problemStrings(ps []Problem) string {
	var b strings.Builder
	for _, p := range ps {
		b.WriteString(p.String())
		b.WriteByte('\n')
	}
	return b.String()
}

func TestNFCProblem(t *testing.T) {
	for _, tc := range []struct {
		name string
		ok   bool
	}{
		{"rock.png", true},
		{"caf\u00e9.png", true},                         // é precomposed: NFC
		{"cafe\u0301.png", false},                       // e + COMBINING ACUTE: NFD
		{"\u00c5ngstr\u00f6m.png", true},                // Å precomposed
		{"\u212bngstrom.png", false},                    // ANGSTROM SIGN: NFC maps it to Å
		{"\u212aelvin.png", false},                      // KELVIN SIGN: NFC maps it to K
		{"\u304c\u3063\u3053\u3046.png", true},          // が precomposed
		{"\u304b\u3099\u3063\u3053\u3046.png", false},   // か + COMBINING VOICED SOUND MARK
		{"\ud55c\uae00.png", true},                      // Hangul syllables
		{"\u1112\u1161\u11ab\u1100\u1173\u11af", false}, // the same as conjoining jamo
		{"\u0434\u043e\u043c.png", true},                // Cyrillic
		{"\uf900.png", false},                           // CJK compatibility ideograph
		{"\u0958.png", false},                           // a composition exclusion
		{"\xff.png", false},                             // not UTF-8
		{"\uff76.png", true},                            // halfwidth katakana: compatibility only, NFC keeps it
	} {
		msg := nfcProblem(tc.name)
		if (msg == "") != tc.ok {
			t.Errorf("nfcProblem(%+q) = %q, want ok=%v", tc.name, msg, tc.ok)
		}
	}
}

func TestFoldKey(t *testing.T) {
	for _, pair := range [][2]string{{"Rock.PNG", "rock.png"}, {"\u212a", "k"}, {"\u00c9t\u00c9", "\u00e9t\u00e9"}, {"\u03a3", "\u03c2"}} {
		if foldKey(pair[0]) != foldKey(pair[1]) {
			t.Errorf("%q and %q fold differently", pair[0], pair[1])
		}
	}
	if foldKey("a") == foldKey("b") {
		t.Error("a and b fold alike")
	}
}

func TestPathProblems(t *testing.T) {
	got := problemStrings(PathProblems([]string{
		"Rock.png", "Rock.png.meta", "rock.png", "rock.png.meta", // a source collision and its .meta
		"Tex/a.png", "tex/b.png", "tex/c.png", // a directory collision, reported once
		"cafe\u0301/x.png", "cafe\u0301/y.png", // a non-NFC directory, reported once
		"caf\u00e9.png", "ok/fine.png",
	}))
	for _, want := range []string{
		"rock.png: differs from Rock.png only in case",
		"tex: differs from Tex only in case",
		"cafe\u0301: holds the combining mark U+0301",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("problems lack %q:\n%s", want, got)
		}
	}
	if n := strings.Count(got, "\n"); n != 3 {
		t.Errorf("%d problems, want 3:\n%s", n, got)
	}
}

func TestCheck(t *testing.T) {
	meta := func(guid, importer string) *fstest.MapFile {
		return &fstest.MapFile{Data: []byte(`{"schema_version": 1, "guid": "` + guid + `", "importer": "` + importer + `"}`)}
	}
	const g1, g2, g3 = "0b5c3f6e-8a7d-4c1b-9e2f-3a4b5c6d7e8f", "1b5c3f6e-8a7d-4c1b-9e2f-3a4b5c6d7e8f", "2b5c3f6e-8a7d-4c1b-9e2f-3a4b5c6d7e8f"
	fsys := fstest.MapFS{
		"good.wgsl":               {Data: []byte("fn f() {}\n")},
		"good.wgsl.meta":          meta(g1, "wgsl"),
		"copy.wgsl":               {Data: []byte("fn g() {}\n")},
		"copy.wgsl.meta":          meta(g1, "wgsl"), // a copied .meta
		"bare.wgsl":               {Data: []byte("fn h() {}\n")},
		"gone.png.meta":           meta(g2, "texture"),
		"odd.wgsl":                {Data: []byte("\n")},
		"odd.wgsl.meta":           meta(g3, "nosuch"),
		"notes.txt":               {Data: []byte("no importer claims it\n")},
		"notes.txt.meta":          meta("7b5c3f6e-8a7d-4c1b-9e2f-3a4b5c6d7e8f", "nosuch"), // as the baker: not checked
		"bad.wgsl":                {Data: []byte("\n")},
		"bad.wgsl.meta":           {Data: []byte(`{"guid": "x", "guid": "y"}`)},
		"README.txt":              {Data: []byte("not an asset, needs no .meta\n")},
		".engine/bake/x.png":      {Data: []byte("hidden: skipped")},
		"Levels/a.wgsl":           {Data: []byte("\n")},
		"levels/b.wgsl":           {Data: []byte("\n")},
		"cafe\u0301.wgsl":         {Data: []byte("\n")},
		"cafe\u0301.wgsl.meta":    meta("3b5c3f6e-8a7d-4c1b-9e2f-3a4b5c6d7e8f", "wgsl"),
		"Levels/a.wgsl.meta":      meta("4b5c3f6e-8a7d-4c1b-9e2f-3a4b5c6d7e8f", "wgsl"),
		"levels/b.wgsl.meta":      meta("5b5c3f6e-8a7d-4c1b-9e2f-3a4b5c6d7e8f", "wgsl"),
		"textures/brick.png.meta": meta("6b5c3f6e-8a7d-4c1b-9e2f-3a4b5c6d7e8f", "texture"),
		"textures/brick.png":      {Data: []byte("png bytes; Check does not decode")},
	}
	ps, err := Check(fsys, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := problemStrings(ps)
	wants := []string{
		"bad.wgsl.meta: ",
		"bare.wgsl: has no .meta",
		"cafe\u0301.wgsl: holds the combining mark U+0301",
		"good.wgsl.meta: duplicate GUID " + g1 + ", also in copy.wgsl.meta",
		"gone.png.meta: orphaned .meta",
		"levels: differs from Levels only in case",
		`odd.wgsl.meta: names importer "nosuch"`,
	}
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("problems lack %q:\n%s", want, got)
		}
	}
	if n := strings.Count(got, "\n"); n != len(wants) {
		t.Errorf("%d problems, want %d:\n%s", n, len(wants), got)
	}
}

// TestCheckCreatesNothing: unlike Open, Check never writes a .meta.
func TestCheckCreatesNothing(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"a.wgsl": "fn a() {}\n"})
	ps, err := Check(os.DirFS(root), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 1 || !strings.Contains(ps[0].Msg, "has no .meta") {
		t.Errorf("problems: %v", ps)
	}
	if _, err := os.Stat(filepath.Join(root, "a.wgsl.meta")); !os.IsNotExist(err) {
		t.Errorf("Check created a .meta: %v", err)
	}
	openBaker(t, root) // creates it
	if ps, _ := Check(os.DirFS(root), nil); len(ps) != 0 {
		t.Errorf("after the baker created the .meta: %v", ps)
	}
}

// TestScanReportsNFC: the baker's Scan reports a non-NFC name too.
func TestScanReportsNFC(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"cafe\u0301.wgsl": "fn a() {}\n"})
	b := openBaker(t, root)
	if got := problemStrings(b.Problems()); !strings.Contains(got, "cafe\u0301.wgsl: holds the combining mark U+0301") {
		t.Errorf("problems: %s", got)
	}
}

// TestIncludeIsExactCase: an include that names a file in another case
// fails on every OS with an error naming the file as stored, where a
// case-insensitive file system (Windows, macOS) would have read it; an
// include in NFD is refused before any lookup.
func TestIncludeIsExactCase(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"lib/Tint.wgsl": "fn tint() -> f32 { return 1.0; }\n",
		"a.wgsl":        "#include \"lib/tint.wgsl\"\nfn a() {}\n",
		"b.wgsl":        "#include \"Lib/Tint.wgsl\"\nfn b() {}\n",
		"c.wgsl":        "#include \"lib/Tint.wgsl\"\nfn c() {}\n",
		"d.wgsl":        "#include \"lib/Tınt.wgsl\"\nfn d() {}\n",
		"e.wgsl":        "#include \"lib/café.wgsl\"\nfn e() {}\n",
	})
	b := openBaker(t, root)
	ctx := t.Context()
	for p, want := range map[string]string{
		"a.wgsl": "the file is lib/Tint.wgsl",
		"b.wgsl": "the file is lib/Tint.wgsl",
		"e.wgsl": "combining mark U+0301",
	} {
		if _, err := b.Bake(ctx, p); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Bake(%s) = %v, want an error containing %q", p, err, want)
		}
	}
	if _, err := b.Bake(ctx, "c.wgsl"); err != nil {
		t.Errorf("Bake(c.wgsl), the exact case: %v", err)
	}
	if _, err := b.Bake(ctx, "d.wgsl"); err == nil {
		t.Error("Bake(d.wgsl): a dotless i matched")
	}
}

// TestMetaIsExactCase: a source whose .meta exists only in another case
// is a problem, not given a second .meta (on a case-insensitive file
// system the two would be one file).
func TestMetaIsExactCase(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"Rock.wgsl": "fn r() {}\n", "Rock.WGSL.meta": "{}"})
	b := openBaker(t, root)
	if got := problemStrings(b.Problems()); !strings.Contains(got, "the file is Rock.WGSL.meta") {
		t.Errorf("problems: %s", got)
	}
	if _, err := os.Stat(filepath.Join(root, "Rock.wgsl.meta")); err == nil {
		t.Error("a second .meta was created")
	}
}
