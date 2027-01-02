package shape

import (
	"encoding/binary"
	"errors"
	"math"
	"slices"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/trogonengine/trogon/presentation/text/fonts"
)

// collection joins single fonts into a TrueType collection.
func collection(members ...[]byte) []byte {
	be := binary.BigEndian
	head := 12 + 4*len(members)
	out := make([]byte, head)
	copy(out, "ttcf")
	be.PutUint32(out[4:], 0x00010000)
	be.PutUint32(out[8:], uint32(len(members)))
	for i, m := range members {
		out = append(out, make([]byte, -len(out)&3)...)
		base := len(out)
		be.PutUint32(out[12+4*i:], uint32(base))
		out = append(out, m...)
		tables := int(be.Uint16(m[4:]))
		for k := range tables {
			e := out[base+12+16*k:]
			be.PutUint32(e[8:], be.Uint32(e[8:])+uint32(base))
		}
	}
	return out
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func TestRegisterUsesFamilyThenEmbeddedFaces(t *testing.T) {
	fs := new(Fonts)
	// Inter Bold stands in for a game font, registered as regular.
	if err := fs.RegisterAs("Game", 400, false, fonts.InterBold); err != nil {
		t.Fatal(err)
	}
	sh := &Shaper{Fonts: fs}
	game := Font{Family: "Game"}
	if got, want := sh.LayoutFont("Harbour", 20, game).Width(), sh.Layout("Harbour", 20, true).Width(); !near(got, want) {
		t.Errorf("game font width %g, want Inter Bold's %g", got, want)
	}
	if sh.LayoutFont("Harbour", 20, game).Width() == sh.Layout("Harbour", 20, false).Width() {
		t.Error("the game font was not used")
	}
	// Inter has no Arabic or Hebrew: those fall back to the embedded faces.
	for _, s := range []string{"السلام عليكم", "שָׁלוֹם"} {
		if got, want := sh.LayoutFont(s, 20, game).Width(), sh.Layout(s, 20, false).Width(); !near(got, want) {
			t.Errorf("%q: fallback width %g, want %g", s, got, want)
		}
	}
	sh.mu.Lock()
	fam := sh.chain(game)
	inter := fam.faces[0].gt
	if fam.ResolveFace('H') != inter || fam.ResolveFace('ש') == inter || fam.ResolveFace('ש') != fam.faces[3].gt {
		t.Error("the chain does not start with the game face and fall back to Noto Sans Hebrew")
	}
	if sh.chain(game) != fam {
		t.Error("the chain was rebuilt")
	}
	sh.mu.Unlock()
	// An unknown family gets the embedded faces.
	if got, want := sh.LayoutFont("Harbour", 20, Font{Family: "Nope"}).Width(), sh.Layout("Harbour", 20, false).Width(); got != want {
		t.Errorf("unknown family width %g, want %g", got, want)
	}
}

func TestRegisterMatchesWeightAndStyle(t *testing.T) {
	fs := new(Fonts)
	if err := fs.Register("Inter", fonts.InterRegular); err != nil {
		t.Fatal(err)
	}
	if err := fs.Register("Inter", fonts.InterBold); err != nil {
		t.Fatal(err)
	}
	if err := fs.RegisterAs("Inter", 400, true, fonts.NotoSansHebrew); err != nil {
		t.Fatal(err)
	}
	weightOf := func(w int, italic bool) (int, bool) {
		e, _ := fs.match("Inter", w, italic)
		return e.weight, e.italic
	}
	for _, c := range []struct {
		want, got int
		italic    bool
	}{
		{0, 400, false}, // Font.weight turns 0 into 400 before match
		{400, 400, false}, {500, 400, false}, {550, 700, false}, {449, 400, false},
		{600, 700, false}, {900, 700, false}, {100, 400, false},
		{700, 400, true}, // the style counts first
	} {
		w := c.want
		if w == 0 {
			w = Font{}.weight()
		}
		got, it := weightOf(w, c.italic)
		if got != c.got || it != c.italic {
			t.Errorf("weight %d italic %t matched %d italic %t, want %d", c.want, c.italic, got, it, c.got)
		}
	}
	// Without an italic face the upright one serves.
	fs.Remove("Inter")
	if err := fs.Register("Inter", fonts.InterBold); err != nil {
		t.Fatal(err)
	}
	if e, _ := fs.match("Inter", 400, true); e == nil || e.weight != 700 {
		t.Error("the upright bold face does not serve italic 400")
	}
	sh := &Shaper{Fonts: fs}
	if got, want := sh.LayoutFont("Wave", 16, Font{Family: "Inter", Weight: 700}).Width(), sh.Layout("Wave", 16, true).Width(); !near(got, want) {
		t.Errorf("bold width %g, want %g", got, want)
	}
}

func TestRegisterVariableFont(t *testing.T) {
	fs := new(Fonts)
	if err := fs.Register("Arabic", fonts.NotoSansArabic); err != nil {
		t.Fatal(err)
	}
	e, at := fs.match("Arabic", 650, false)
	if !e.variable || at != 650 {
		t.Fatalf("variable face matched at %d (variable %t), want 650", at, e.variable)
	}
	if _, at := fs.match("Arabic", 1000, false); at != e.hi {
		t.Errorf("weight 1000 drawn at %d, want the axis maximum %d", at, e.hi)
	}
	sh := &Shaper{Fonts: fs}
	const s = "السلام عليكم"
	thin := sh.LayoutFont(s, 30, Font{Family: "Arabic", Weight: 100}).Width()
	heavy := sh.LayoutFont(s, 30, Font{Family: "Arabic", Weight: 900}).Width()
	if thin >= heavy {
		t.Errorf("weight 100 is %g wide, 900 %g: the weight axis was not set", thin, heavy)
	}
}

// A face registered for the requested weight wins over a variable font that
// can draw that weight too, in any order of registration.
func TestRegisterBesideVariableFont(t *testing.T) {
	type entry struct {
		weight   int
		variable bool
	}
	for _, c := range []struct {
		entries []entry
		want    map[int]entry
	}{
		{[]entry{{400, true}, {700, false}}, map[int]entry{100: {400, true}, 400: {400, true}, 650: {400, true}, 700: {700, false}}},
		{[]entry{{700, true}, {400, false}}, map[int]entry{400: {400, false}, 500: {700, true}, 700: {700, true}}},
		{[]entry{{400, true}, {700, true}}, map[int]entry{300: {400, true}, 500: {400, true}, 700: {700, true}, 900: {700, true}}},
		{[]entry{{400, true}, {400, false}}, map[int]entry{400: {400, false}, 450: {400, true}}},
	} {
		for range 2 {
			fs := new(Fonts)
			for _, e := range c.entries {
				data := fonts.InterBold
				if e.variable {
					data = fonts.NotoSansHebrew
				}
				if err := fs.RegisterAs("G", e.weight, false, data); err != nil {
					t.Fatal(err)
				}
			}
			for w, want := range c.want {
				if e, _ := fs.match("G", w, false); e.weight != want.weight || e.variable != want.variable {
					t.Errorf("%v: weight %d matched {%d %t}, want %v", c.entries, w, e.weight, e.variable, want)
				}
			}
			slices.Reverse(c.entries)
		}
	}
}

func TestRegisterCollection(t *testing.T) {
	fs := new(Fonts)
	if err := fs.Register("Pair", collection(fonts.InterRegular, fonts.InterBold)); err != nil {
		t.Fatal(err)
	}
	var ws []int
	for _, e := range fs.families["Pair"] {
		ws = append(ws, e.weight)
	}
	slices.Sort(ws)
	if !slices.Equal(ws, []int{400, 700}) {
		t.Fatalf("collection weights %v, want [400 700]", ws)
	}
	sh := &Shaper{Fonts: fs}
	for _, w := range []int{400, 700} {
		got := sh.LayoutFont("Lantern", 18, Font{Family: "Pair", Weight: w}).Width()
		if want := sh.Layout("Lantern", 18, w == 700).Width(); !near(got, want) {
			t.Errorf("weight %d width %g, want %g", w, got, want)
		}
	}
	// A one-font collection works too.
	if err := fs.Register("One", collection(fonts.InterBold)); err != nil {
		t.Fatal(err)
	}
	if err := fs.RegisterAs("Pair", 400, false, collection(fonts.InterRegular, fonts.InterBold)); !errors.Is(err, ErrFont) {
		t.Errorf("RegisterAs with a collection: %v", err)
	}
}

func TestRegisterErrors(t *testing.T) {
	fs := new(Fonts)
	cut := collection(fonts.InterRegular, fonts.InterBold)
	binary.BigEndian.PutUint32(cut[16:], uint32(len(cut)-4)) // second font starts past the end
	for name, data := range map[string][]byte{
		"empty":   nil,
		"garbage": []byte("this is not a font file at all, not even close"),
		"cut":     fonts.InterRegular[:200],
		"bad ttc": cut,
	} {
		if err := fs.Register("X", data); !errors.Is(err, ErrFont) {
			t.Errorf("%s: err %v, want ErrFont", name, err)
		}
	}
	if err := fs.Register("", fonts.InterRegular); !errors.Is(err, ErrFont) {
		t.Errorf("empty family: %v", err)
	}
	if len(fs.Families()) != 0 {
		t.Errorf("failed registrations left %v", fs.Families())
	}
	if err := fs.SetDefault("X"); err == nil {
		t.Error("SetDefault accepted an unknown family")
	}
	files := fstest.MapFS{"ui/font.ttf": {Data: fonts.InterBold}}
	if err := fs.RegisterFS(files, "Files", "ui/missing.ttf"); err == nil {
		t.Error("RegisterFS of a missing file succeeded")
	}
	if err := fs.RegisterFS(files, "Files", "ui/font.ttf"); err != nil {
		t.Fatal(err)
	}
	if got := fs.Families(); !slices.Equal(got, []string{"Files"}) {
		t.Errorf("families %v", got)
	}
}

// A reloaded asset replaces the face, and shapers see it at once.
func TestRegisterReplacesAndDefault(t *testing.T) {
	fs := new(Fonts)
	sh := &Shaper{Fonts: fs}
	regular, bold := sh.Layout("Tide", 16, false).Width(), sh.Layout("Tide", 16, true).Width()
	if sh.NeedsShaping("Tide") {
		t.Fatal("plain Latin needs shaping without a default family")
	}
	if err := fs.RegisterAs("Game", 400, false, fonts.InterRegular); err != nil {
		t.Fatal(err)
	}
	if err := fs.SetDefault("Game"); err != nil {
		t.Fatal(err)
	}
	if !sh.NeedsShaping("Tide") {
		t.Error("a default family must route all text through the shaper")
	}
	p := sh.Paragraph("Tide", Options{Size: 16})
	if got := sh.Layout("Tide", 16, false).Width(); !near(got, regular) {
		t.Errorf("default family width %g, want %g", got, regular)
	}
	if err := fs.RegisterAs("Game", 400, false, fonts.InterBold); err != nil {
		t.Fatal(err)
	}
	if n := len(fs.families["Game"]); n != 1 {
		t.Errorf("%d faces after replacing one", n)
	}
	if got := sh.Layout("Tide", 16, false).Width(); !near(got, bold) {
		t.Errorf("replaced face width %g, want %g", got, bold)
	}
	if q := sh.Paragraph("Tide", Options{Size: 16}); q == p || !near(q.Width, bold) {
		t.Errorf("the paragraph cache kept a layout from the old face (width %g)", q.Width)
	}
	fs.Remove("Game")
	if fs.Default() != "" || sh.NeedsShaping("Tide") {
		t.Error("removing the default family left it set")
	}
	if err := fs.SetDefault(""); err != nil {
		t.Error(err)
	}
}

// A font registered while a shaper lays out other text replaces the lines that
// the shaper keeps.
func TestRegisterDuringLayout(t *testing.T) {
	fs := new(Fonts)
	sh := &Shaper{Fonts: fs}
	game := Font{Family: "Game"}
	sh.LayoutFont("Harbour", 20, game)
	// The search for an emoji font is the longest part of a layout.
	find := sharedEmoji
	defer func() { sharedEmoji = find }()
	sharedEmoji = func() *parsed {
		if err := fs.RegisterAs("Game", 400, false, fonts.InterBold); err != nil {
			t.Error(err)
		}
		return nil
	}
	sh.LayoutFont("👍", 20, Font{})
	if got, want := sh.LayoutFont("Harbour", 20, game).Width(), sh.Layout("Harbour", 20, true).Width(); !near(got, want) {
		t.Errorf("width %g after the registration, want %g", got, want)
	}
}

func TestFontsConcurrentUse(t *testing.T) {
	fs := new(Fonts)
	sh := &Shaper{Fonts: fs}
	var wg sync.WaitGroup
	for i := range 4 {
		wg.Go(func() {
			for k := range 5 {
				data := fonts.InterRegular
				if (i+k)%2 == 1 {
					data = fonts.InterBold
				}
				if err := fs.RegisterAs("Game", 400, false, data); err != nil {
					t.Error(err)
				}
				fs.Families()
			}
		})
		wg.Go(func() {
			for range 5 {
				sh.LayoutFont("Signal fire", 14, Font{Family: "Game"})
				sh.Paragraph("Signal fire on the hill", Options{Font: Font{Family: "Game"}, Size: 14, MaxWidth: 60})
			}
		})
	}
	wg.Wait()
}
