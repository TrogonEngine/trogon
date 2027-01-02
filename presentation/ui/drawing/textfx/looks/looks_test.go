package looks

import (
	"bytes"
	"image"
	"maps"
	"math"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

func TestNames(t *testing.T) {
	all := All()
	if !slices.IsSortedFunc(all, func(a, b Look) int { return strings.Compare(a.Name, b.Name) }) {
		t.Error("the looks are not in the order of their names")
	}
	for i, l := range all {
		if i > 0 && l.Name == all[i-1].Name {
			t.Errorf("%s is there twice", l.Name)
		}
		if l.Name != strings.ToUpper(l.Name[:1])+strings.ToLower(l.Name[1:]) || strings.Contains(l.Name, " ") {
			t.Errorf("%q is not a capitalised word", l.Name)
		}
		if _, ok := samples[l.Name]; !ok {
			t.Errorf("%s has no sample", l.Name)
		}
		if !strings.HasSuffix(l.Doc, ".") {
			t.Errorf("%s: %q is not a sentence", l.Name, l.Doc)
		}
		if said := strings.Contains(l.Doc, "animated"); said != textfx.Animated(l.Effects(40, "", nil)) {
			t.Errorf("%s: the doc says animated = %t", l.Name, said)
		}
	}
}

// Text that is twice as large on a display with half the pixels for a point is
// the same picture.
func TestLooksGrow(t *testing.T) {
	for _, l := range All() {
		word := samples[l.Name].word
		var r textfx.Renderer
		small, at := r.Draw(textOf(t, word, 30, 2, textfx.Normal), l.Effects(30, "", nil), 0)
		large, largeAt := r.Draw(textOf(t, word, 60, 1, textfx.Normal), l.Effects(60, "", nil), 0)
		// The room around the text may differ by a pixel.
		area := small.Rect.Add(at).Intersect(large.Rect.Add(largeAt))
		worst := 0
		for y := area.Min.Y; y < area.Max.Y; y++ {
			for x := area.Min.X; x < area.Max.X; x++ {
				a := small.RGBAAt(x-at.X, y-at.Y)
				b := large.RGBAAt(x-largeAt.X, y-largeAt.Y)
				for _, d := range []int{int(a.R) - int(b.R), int(a.G) - int(b.G), int(a.B) - int(b.B), int(a.A) - int(b.A)} {
					worst = max(worst, d, -d)
				}
			}
		}
		if worst > 4 {
			t.Errorf("%s does not grow with the text: pixels differ by %d", l.Name, worst)
		}
	}
}

// Nothing is cut at the border of the picture, and all of it is in the reach.
func TestLooksFit(t *testing.T) {
	for _, l := range All() {
		for _, smooth := range []textfx.Antialias{textfx.Normal, textfx.High, textfx.Off} {
			effects := l.Effects(40, "", nil)
			text := textOf(t, samples[l.Name].word, 40, 1, smooth)
			room := textfx.Reach(effects, text.Size)
			whole := image.Rect(-int(math.Ceil(float64(room.Left))), -int(math.Ceil(float64(room.Top))),
				int(math.Ceil(float64(text.Size.Width+room.Right))), int(math.Ceil(float64(text.Size.Height+room.Bottom))))
			var r textfx.Renderer
			// The letters themselves may touch the edge.
			letters, lettersAt := r.Draw(text, []textfx.Effect{textfx.Fill{}}, 0)
			ink := letters.Rect.Add(lettersAt)
			for i := range 3 {
				img, at := r.Draw(text, effects, time.Duration(i)*370*time.Millisecond)
				if !img.Rect.Add(at).In(whole) {
					t.Fatalf("%s: the picture %v is not in %v", l.Name, img.Rect.Add(at), whole)
				}
				for y := range img.Rect.Dy() {
					for x := range img.Rect.Dx() {
						edge := x == 0 || y == 0 || x == img.Rect.Dx()-1 || y == img.Rect.Dy()-1
						if a := img.RGBAAt(x, y).A; edge && a > 6 && !image.Pt(x, y).Add(at).In(ink) {
							t.Fatalf("%s: alpha %d at the edge of the picture, %d, %d of %v", l.Name, a, x, y, img.Rect)
						}
					}
				}
			}
		}
	}
}

func TestLooksAreTheSameAgain(t *testing.T) {
	var all sync.WaitGroup
	for _, l := range All() {
		all.Go(func() {
			text := textOf(t, samples[l.Name].word, 36, 1, textfx.Normal)
			var used, fresh textfx.Renderer
			used.Draw(text, Gold(50), 0)
			used.Draw(text, l.Effects(36, "", nil), time.Second)
			a, _ := used.Draw(text, l.Effects(36, "", nil), 0)
			b, _ := fresh.Draw(text, l.Effects(36, "", nil), 0)
			if !bytes.Equal(a.Pix, b.Pix) {
				t.Errorf("%s: the same input paints something else", l.Name)
			}
		})
	}
	all.Wait()
}

func TestOddSizes(t *testing.T) {
	text := textOf(t, "Odd", 30, 1, textfx.Normal)
	for _, l := range All() {
		for _, size := range []float32{0, -5, float32(math.NaN())} {
			new(textfx.Renderer).Draw(text, l.Effects(size, "", nil), 0)
		}
	}
	new(textfx.Renderer).Draw(text, Comic(float32(math.Inf(1))), 0)
}

// A name that several looks have means the same thing in all of them.
func TestOptions(t *testing.T) {
	kinds := map[string]Kind{}
	groups := map[string]int{}
	for _, l := range All() {
		groups[l.Group]++
		if l.Group == "" || len(l.Tags) < 3 || len(l.Options) < 3 || len(l.Options) > 7 {
			t.Errorf("%s has group %q, %d tags and %d options", l.Name, l.Group, len(l.Tags), len(l.Options))
		}
		for _, o := range l.Options {
			if k, ok := kinds[o.Name]; ok && k != o.Kind {
				t.Errorf("%s of %s has another kind than elsewhere", o.Name, l.Name)
			}
			kinds[o.Name] = o.Kind
			if !strings.HasSuffix(o.Doc, ".") {
				t.Errorf("%s of %s: %q is not a sentence", o.Name, l.Name, o.Doc)
			}
			if !o.takes(o.Default) {
				t.Errorf("%s of %s has the default %v", o.Name, l.Name, o.Default)
			}
		}
		if l.Presets[0].Name != "classic" || l.Presets[0].Settings != nil || len(l.Presets) < 4 || len(l.Presets) > 6 {
			t.Errorf("%s has %d presets, the first one is %+v", l.Name, len(l.Presets), l.Presets[0])
		}
		names := map[string]bool{}
		for _, p := range l.Presets {
			if names[p.Name] || p.Name != strings.ToLower(p.Name) || !strings.HasSuffix(p.Doc, ".") {
				t.Errorf("preset %+v of %s", p, l.Name)
			}
			names[p.Name] = true
			for name, v := range p.Settings {
				if o := l.option(name); o == nil || !o.takes(v) {
					t.Errorf("%s of preset %s of %s is %v", name, p.Name, l.Name, v)
				}
			}
		}
	}
	for g, n := range groups {
		if n < 2 {
			t.Errorf("%s is alone in its group", g)
		}
	}
}

func (o *Option) takes(v any) bool {
	switch v := v.(type) {
	case float32:
		return o.Kind == Number && v >= o.Min && v <= o.Max
	case widget.Color:
		return o.Kind == Color
	case bool:
		return o.Kind == Switch
	case string:
		return o.Kind == Choice && slices.Contains(o.Choices, v)
	}
	return false
}

// Every option and every preset changes the picture, and any value is fine.
func TestSettingsMatter(t *testing.T) {
	var wait sync.WaitGroup
	for _, l := range All() {
		wait.Go(func() {
			text := textOf(t, samples[l.Name].word, 40, 1, textfx.Normal)
			var r textfx.Renderer
			// Several moments, for what only shows now and then.
			draw := func(preset string, s Settings) (out []byte) {
				for _, now := range []int{0, 370, 740, 1110, 1900, 3300, 8200} {
					if img, at := r.Draw(text, l.Effects(40, preset, s), time.Duration(now)*time.Millisecond); img != nil {
						out = append(append(out, byte(at.X), byte(at.Y)), img.Pix...)
					}
				}
				return out
			}
			plain := draw("", nil)
			for _, p := range l.Presets[1:] {
				if bytes.Equal(plain, draw(p.Name, nil)) && l.Name != "Written" {
					t.Errorf("preset %s of %s is the same as without it", p.Name, l.Name)
				}
			}
			base := Settings{}
			if l.Name == "Written" {
				base["progress"] = float32(0.5)
			}
			if l.option("flicker") != nil {
				base["flicker"] = float32(0.8)
			}
			if l.option("bubbles") != nil {
				base["bubbles"] = float32(0.8)
			}
			if l.Name == "Speed" {
				base["color"] = widget.ColorRed
			}
			if l.Name == "Glass" {
				base["tint"] = float32(0.5)
			}
			plain = draw("", base)
			for _, o := range l.Options {
				for _, v := range o.values() {
					if v == o.Default || v == base[o.Name] {
						continue
					}
					s := maps.Clone(base)
					s[o.Name] = v
					if bytes.Equal(plain, draw("", s)) {
						t.Errorf("%s of %s does nothing as %v", o.Name, l.Name, v)
					}
				}
			}
		})
	}
	wait.Wait()
}

// values returns some that an option may have.
func (o *Option) values() (all []any) {
	switch o.Kind {
	case Number:
		return []any{o.Min, o.Max}
	case Color:
		return []any{widget.Hex(0x12c878)}
	case Switch:
		return []any{true, false}
	}
	for _, c := range o.Choices {
		all = append(all, c)
	}
	return all
}

func TestSettings(t *testing.T) {
	shine := func(preset string, s Settings) float32 {
		for _, e := range gold.Effects(100, preset, s) {
			if b, ok := e.(textfx.Bevel); ok {
				return b.Shine
			}
		}
		return -1
	}
	for _, tt := range []struct {
		preset string
		s      Settings
		want   float32
	}{
		{"", nil, 0.7}, {"black", nil, 1}, {"nothing", nil, 0.7}, {"black", Settings{"shine": float32(0.2)}, 0.2},
		{"", Settings{"shine": float32(7)}, 1}, {"", Settings{"shine": "much"}, 0.7}, {"", Settings{"shine": float32(math.NaN())}, 0.7},
		{"", Settings{"other": float32(0)}, 0.7}, {"", Settings{"color": true}, 0.7},
	} {
		if got := shine(tt.preset, tt.s); got != tt.want {
			t.Errorf("%q with %v has shine %g, want %g", tt.preset, tt.s, got, tt.want)
		}
	}
	// What stands still does so in every look.
	for _, l := range All() {
		for _, p := range l.Presets {
			if l.option("speed") != nil && textfx.Animated(l.Effects(40, p.Name, Settings{"speed": float32(0)})) {
				t.Errorf("%s as %s moves at speed 0", l.Name, p.Name)
			}
		}
	}
}

func TestDye(t *testing.T) {
	gold := dye{rgb(0xf3b52b), rgb(0x2a6ad0)}
	near := func(a, b widget.Color) bool {
		return max(abs(a.R-b.R), abs(a.G-b.G), abs(a.B-b.B), abs(a.A-b.A)) < 0.02
	}
	for _, tt := range []struct{ from, want uint32 }{{0xf3b52b, 0x2a6ad0}, {0, 0}, {0xffffff, 0xffffff}} {
		if got := gold.color(rgb(tt.from)); !near(got, rgb(tt.want)) {
			t.Errorf("%06x becomes %+v, want %06x", tt.from, got, tt.want)
		}
	}
	if c := gold.color(rgba(0xf3b52b, 0.5)); abs(c.A-0.5) > 0.001 {
		t.Errorf("alpha %g", c.A)
	}
	if c := (dye{rgb(0x808080), rgb(0xd02020)}).color(rgb(0x808080)); c.R < c.G+0.3 {
		t.Errorf("gray becomes %+v instead of red", c)
	}
}

func abs(v float32) float32 { return max(v, -v) }

// Every look is painted on a title of about 400 x 100 points at scale 2. First
// is the first picture, and Frame the next one of an animation.
func BenchmarkLooks(b *testing.B) {
	for _, l := range All() { //nolint:gocritic // there are few
		text := textOf(b, "ROYAL 7", 100, 2, textfx.Normal)
		effects := l.Effects(100, "", nil)
		b.Run(l.Name+"/First", func(b *testing.B) {
			for b.Loop() {
				var r textfx.Renderer
				r.Draw(text, effects, 0)
			}
		})
		if !textfx.Animated(effects) {
			continue
		}
		b.Run(l.Name+"/Frame", func(b *testing.B) {
			var r textfx.Renderer
			now := time.Duration(0)
			for b.Loop() {
				now += 16 * time.Millisecond
				r.Draw(text, effects, now)
			}
		})
	}
}

// The func of a name is the look of that name without settings.
func TestFuncs(t *testing.T) {
	funcs := map[string]func(float32) []textfx.Effect{
		"Arcade": Arcade, "Aurora": Aurora, "Big": Big, "Bloom": Bloom, "Broken": Broken, "Burning": Burning,
		"Candy": Candy, "Chalk": Chalk, "Chrome": Chrome, "Comic": Comic, "Electric": Electric,
		"Engraved": Engraved, "Explode": Explode, "Fire": Fire, "Frozen": Frozen, "Glass": Glass, "Glaze": Glaze,
		"Gold": Gold, "Hologram": Hologram, "Ice": Ice, "Ink": Ink, "Iridescent": Iridescent, "Jitter": Jitter,
		"Karaoke": Karaoke, "Lava": Lava, "Lifted": Lifted, "Magic": Magic, "Neon": Neon, "Nod": Nod,
		"Outlined": Outlined, "Party": Party, "Rainbow": Rainbow, "Retro": Retro, "Ripple": Ripple, "Shake": Shake,
		"Shimmer": Shimmer, "Silver": Silver, "Small": Small, "Speed": Speed, "Stone": Stone, "Sunset": Sunset,
		"Titanium": Titanium, "Toxic": Toxic, "Tubes": Tubes, "Water": Water, "Written": Written,
	}
	for _, l := range All() {
		f := funcs[l.Name]
		if f == nil {
			t.Errorf("%s has no func", l.Name)
			continue
		}
		if got, want := f(48), l.Effects(48, "", nil); len(want) == 0 || !reflect.DeepEqual(got, want) {
			t.Errorf("%s(48) = %+v, want %+v", l.Name, got, want)
		}
	}
	if len(funcs) != len(All()) {
		t.Errorf("%d funcs for %d looks", len(funcs), len(All()))
	}
}
