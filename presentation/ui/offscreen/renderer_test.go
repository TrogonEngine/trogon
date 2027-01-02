package offscreen_test

import (
	"bytes"
	"image"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/motion/transition"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
	"github.com/trogonengine/trogon/presentation/ui/theme/material3"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

func TestNewRenderer(t *testing.T) {
	r := offscreen.NewRenderer(400, 120)
	if r == nil {
		t.Fatal("NewRenderer returned nil")
	}
	if r.Image() != nil {
		t.Error("Image() should be nil before Render")
	}
}

func TestNewRenderer_ClampsDimensions(t *testing.T) {
	r := offscreen.NewRenderer(0, -5)
	r.Render(primitives.Text("ok"))
	img := r.Image()
	if img == nil {
		t.Fatal("Image() returned nil for clamped dimensions")
	}
	bounds := img.Bounds()
	if bounds.Dx() < 1 || bounds.Dy() < 1 {
		t.Errorf("clamped dimensions should be >= 1x1, got %dx%d", bounds.Dx(), bounds.Dy())
	}
}

func TestRenderText(t *testing.T) {
	r := offscreen.NewRenderer(400, 120)
	r.Render(primitives.Text("Hello, World!").FontSize(24))

	img := r.Image()
	if img == nil {
		t.Fatal("Image() returned nil after Render")
	}
	if img.Bounds() != image.Rect(0, 0, 400, 120) {
		t.Errorf("unexpected bounds: %v", img.Bounds())
	}
	if isBlank(img) {
		t.Error("rendered image is blank — text was not drawn")
	}
}

func TestRenderText_EmptyContent(t *testing.T) {
	r := offscreen.NewRenderer(100, 50)
	r.Render(primitives.Text(""))

	img := r.Image()
	if img == nil {
		t.Fatal("Image() returned nil for empty text")
	}
}

func TestRenderBox(t *testing.T) {
	box := primitives.Box(
		primitives.Text("Inside box"),
	).Background(widget.ColorBlue).Padding(10)

	r := offscreen.NewRenderer(300, 100)
	r.Render(box)

	img := r.Image()
	if img == nil {
		t.Fatal("Image() returned nil")
	}
	if isBlank(img) {
		t.Error("rendered box image is blank")
	}
}

func TestRendererDependencies(t *testing.T) {
	// Check the production import graph only. A caller (including the theme
	// override test below) can still opt in to a complete design system.
	out, err := exec.CommandContext(t.Context(), "go", "list", "-deps", ".").CombinedOutput()
	if err != nil {
		t.Fatalf("go list failed: %v\n%s", err, out)
	}
	for _, path := range strings.Fields(string(out)) {
		pkg, ok := strings.CutPrefix(path, "github.com/trogonengine/trogon/presentation/ui/")
		if !ok || pkg == "theme/font" {
			continue
		}
		if strings.HasPrefix(pkg, "core/") || strings.HasPrefix(pkg, "theme/") {
			t.Errorf("offscreen pulls in %s without an explicit theme", path)
		}
	}
}

func TestWithTheme(t *testing.T) {
	dark := material3.NewDark(widget.Hex(0x00FF00))
	for _, tc := range []struct {
		name string
		opts []offscreen.Option
		ink  widget.Color
	}{
		{"default", nil, widget.Hex(0x19191A)},
		{"custom", []offscreen.Option{offscreen.WithTheme(dark)}, dark.OnSurface()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := offscreen.NewRenderer(200, 60, tc.opts...)
			r.Render(primitives.Text("Sample").FontSize(16))
			want := offscreen.NewRenderer(200, 60)
			want.Render(primitives.Text("Sample").FontSize(16).Color(tc.ink))
			if isBlank(r.Image()) || !bytes.Equal(r.Image().Pix, want.Image().Pix) {
				t.Error("text did not use the theme's foreground color")
			}
		})
	}
}

func TestWithScale(t *testing.T) {
	r := offscreen.NewRenderer(200, 100, offscreen.WithScale(2.0))
	r.Render(primitives.Text("HiDPI").FontSize(14))

	img := r.Image()
	if img == nil {
		t.Fatal("Image() returned nil")
	}
	if isBlank(img) {
		t.Error("HiDPI rendered image is blank")
	}
}

func TestWithScale_IgnoresNonPositive(t *testing.T) {
	r := offscreen.NewRenderer(100, 50, offscreen.WithScale(0), offscreen.WithScale(-1))
	r.Render(primitives.Text("ok"))
	if r.Image() == nil {
		t.Fatal("Image() returned nil")
	}
}

func TestWithBackground(t *testing.T) {
	r := offscreen.NewRenderer(100, 50, offscreen.WithBackground(widget.ColorWhite))
	r.Render(primitives.Text(""))

	img := r.Image()
	if img == nil {
		t.Fatal("Image() returned nil")
	}
	if isBlank(img) {
		t.Error("white background should produce non-blank image")
	}
	// Verify a corner pixel is white (opaque).
	rr, g, b, a := img.At(0, 0).RGBA()
	if a == 0 {
		t.Error("background pixel should be opaque")
	}
	if rr < 0xF000 || g < 0xF000 || b < 0xF000 {
		t.Errorf("expected near-white corner, got RGBA(%d,%d,%d,%d)", rr, g, b, a)
	}
}

func TestRenderReplacesPreviousImage(t *testing.T) {
	r := offscreen.NewRenderer(100, 50)

	r.Render(primitives.Text("First"))
	img1 := r.Image()

	r.Render(primitives.Text("Second"))
	img2 := r.Image()

	if img1 == img2 {
		t.Error("Render should replace the previous image")
	}
}

func TestRenderMultipleOptions(t *testing.T) {
	dark := material3.NewDark(widget.Hex(0xFF5722))
	r := offscreen.NewRenderer(400, 200,
		offscreen.WithTheme(dark),
		offscreen.WithScale(1.5),
		offscreen.WithBackground(widget.Hex(0x121212)),
	)
	r.Render(
		primitives.Box(
			primitives.Text("Title").FontSize(20).Bold(),
			primitives.Text("Subtitle").FontSize(14),
		).Padding(16),
	)

	img := r.Image()
	if img == nil {
		t.Fatal("Image() returned nil")
	}
	if isBlank(img) {
		t.Error("complex render with multiple options is blank")
	}
}

func TestWithFitSize_Text(t *testing.T) {
	r := offscreen.NewRenderer(0, 0, offscreen.WithFitSize())
	r.Render(primitives.Text("Hello").FontSize(24))

	img := r.Image()
	if img == nil {
		t.Fatal("Image() returned nil")
	}
	bounds := img.Bounds()
	if bounds.Dx() < 10 || bounds.Dy() < 10 {
		t.Errorf("fit-to-content should produce reasonable size, got %dx%d", bounds.Dx(), bounds.Dy())
	}
	if bounds.Dx() > 1000 || bounds.Dy() > 1000 {
		t.Errorf("fit-to-content should not be huge for short text, got %dx%d", bounds.Dx(), bounds.Dy())
	}
}

func TestWithFitSize_Box(t *testing.T) {
	box := primitives.Box(
		primitives.Text("Fitted"),
	).Background(widget.ColorBlue).Padding(10)

	r := offscreen.NewRenderer(0, 0, offscreen.WithFitSize())
	r.Render(box)

	img := r.Image()
	if img == nil {
		t.Fatal("Image() returned nil")
	}
	if isBlank(img) {
		t.Error("fit-to-content box should not be blank")
	}
}

func TestWithFitSize_WithMaxSize(t *testing.T) {
	r := offscreen.NewRenderer(0, 0,
		offscreen.WithFitSize(),
		offscreen.WithMaxSize(100, 50),
	)
	r.Render(primitives.Text("This is a long text that should be constrained").FontSize(24))

	img := r.Image()
	if img == nil {
		t.Fatal("Image() returned nil")
	}
	bounds := img.Bounds()
	if bounds.Dx() > 100 {
		t.Errorf("width should be capped at 100, got %d", bounds.Dx())
	}
	if bounds.Dy() > 50 {
		t.Errorf("height should be capped at 50, got %d", bounds.Dy())
	}
}

func TestWithFitSize_WithBackground(t *testing.T) {
	r := offscreen.NewRenderer(0, 0,
		offscreen.WithFitSize(),
		offscreen.WithBackground(widget.ColorWhite),
	)
	r.Render(primitives.Text("BG test").FontSize(16))

	img := r.Image()
	if img == nil {
		t.Fatal("Image() returned nil")
	}
	if isBlank(img) {
		t.Error("fit-to-content with background should not be blank")
	}
}

func TestWithFitSize_ExplicitDimensionsIgnored(t *testing.T) {
	r := offscreen.NewRenderer(9999, 9999, offscreen.WithFitSize())
	r.Render(primitives.Text("Small").FontSize(12))

	img := r.Image()
	if img == nil {
		t.Fatal("Image() returned nil")
	}
	bounds := img.Bounds()
	if bounds.Dx() >= 9999 || bounds.Dy() >= 9999 {
		t.Errorf("fitSize should override explicit dimensions, got %dx%d", bounds.Dx(), bounds.Dy())
	}
}

// isBlank reports whether every pixel in the image has zero alpha.
func isBlank(img *image.RGBA) bool {
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] != 0 {
			return false
		}
	}
	return true
}

// inkBounds returns the smallest rectangle holding every painted pixel.
func inkBounds(img *image.RGBA) image.Rectangle {
	var ink image.Rectangle
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if img.RGBAAt(x, y).A != 0 {
				ink = ink.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return ink
}

// The size a label reports must be the size of the text it paints.
func TestRenderText_PaintsWithinItsMeasuredSize(t *testing.T) {
	for _, s := range []string{"Hello, World!", "WWWWWWWW", "illicit", "AV Wave To Ty", "Größe"} {
		label := primitives.Text(s).FontSize(24)
		r := offscreen.NewRenderer(400, 60)
		r.Render(label)

		size, ink := label.Bounds().Size(), inkBounds(r.Image())
		if over := float32(ink.Max.X) - size.Width; over > 1 {
			t.Errorf("%q: ink reaches x=%d, measured width %v", s, ink.Max.X, size.Width)
		}
		if slack := size.Width - float32(ink.Max.X); slack > 10 {
			t.Errorf("%q: ink ends at x=%d, %v px short of the measured width", s, ink.Max.X, slack)
		}
		if float32(ink.Max.Y) > size.Height {
			t.Errorf("%q: ink reaches y=%d, measured height %v", s, ink.Max.Y, size.Height)
		}
	}
}

// The picture has the pixels of the scale, and the layout does not change.
func TestWithScaleDrawsMorePixels(t *testing.T) {
	r := offscreen.NewRenderer(40, 20, offscreen.WithScale(2))
	r.Render(primitives.Box().Width(10).Height(10).Background(widget.Hex(0xFF0000)))
	img := r.Image()
	if size := img.Bounds().Size(); size.X != 80 || size.Y != 40 {
		t.Fatalf("the image is %v, want 80×40", size)
	}
	if img.RGBAAt(18, 18).R != 255 || img.RGBAAt(22, 18).A != 0 {
		t.Error("the box is not 20 pixels wide")
	}
}

// Without WithNow, animations follow the clock.
func TestRender_Fade(t *testing.T) {
	box := primitives.Box().Width(50).Height(50).Background(widget.ColorBlack)
	fade := transition.NewFade(box, transition.FadeDuration(20*time.Millisecond))
	fade.FadeIn()
	r := offscreen.NewRenderer(50, 50, offscreen.WithBackground(widget.ColorWhite))
	r.Render(fade)
	if !r.Animated() {
		t.Error("a fade that began is not animated")
	}
	time.Sleep(30 * time.Millisecond)
	r.Render(fade)
	if got := r.Image().RGBAAt(25, 25).R; got != 0 {
		t.Errorf("after the fade the box is %d, want 0", got)
	}
	r.Render(fade)
	if r.Animated() {
		t.Error("a fade that is over is still animated")
	}
}
