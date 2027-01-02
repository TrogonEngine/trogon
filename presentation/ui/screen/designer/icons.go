package designer

import (
	"embed"
	"path"
	"regexp"
	"strings"
	"sync"

	"github.com/trogonengine/trogon/presentation/ui/drawing/icon"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// The icons have the names of the types, such as Text, or a prefix: motion- and
// entrance- for what Move and Reveal offer, group- for the groups of looks, kind-
// for what has no icon of its own, and ui- for commands.
//
//go:embed icons/*.svg
var iconFiles embed.FS

// glyph is an icon in up to two colors.
type glyph struct{ lines, accent icon.IconData }

var (
	glyphs    = map[string]*glyph{} // by the text of the file
	byName    = map[string]*glyph{} // of the editor, nil if there is none
	glyphLock sync.Mutex

	shapeTag = regexp.MustCompile(`(?s)<(?:path|circle|ellipse|rect|line|polyline|polygon)\b[^>]*>`)
	accented = regexp.MustCompile(`\bclass\s*=\s*["']accent["']`)
)

// glyphOf returns the icon in the text of an SVG file. It is kept, and so is
// what the canvas has read of it.
func glyphOf(svg string) *glyph {
	glyphLock.Lock()
	defer glyphLock.Unlock()
	g := glyphs[svg]
	if g == nil { //nolint:nestif // the steps belong together
		only := func(accent bool) icon.IconData {
			some := false
			text := shapeTag.ReplaceAllStringFunc(svg, func(tag string) string {
				if accented.MatchString(tag) != accent {
					// The tag stays, as one that says nothing, because it may have an end.
					if strings.HasSuffix(tag, "/>") {
						return "<desc/>"
					}
					return tag[:strings.IndexAny(tag, " \t\r\n>")] + ">"
				}
				some = true
				return tag
			})
			if !some {
				return icon.IconData{}
			}
			return icon.FromSVGXML("", []byte(text))
		}
		g = &glyph{lines: only(false), accent: only(true)}
		glyphs[svg] = g
	}
	return g
}

// paint draws the icon into a square in the middle of a place.
func (g *glyph) paint(canvas widget.Canvas, b geometry.Rect, size float32, lines, accent widget.Color) {
	at := geometry.NewRect(round(b.Center().X-size/2), round(b.Center().Y-size/2), size, size)
	icon.Draw(canvas, g.lines, at, lines)
	icon.Draw(canvas, g.accent, at, accent)
}

// named returns an icon of the editor, or nil.
func named(name string) *glyph {
	glyphLock.Lock()
	g, known := byName[name]
	glyphLock.Unlock()
	if !known {
		if svg, err := iconFiles.ReadFile("icons/" + name + ".svg"); err == nil {
			g = glyphOf(string(svg))
		}
		glyphLock.Lock()
		byName[name] = g
		glyphLock.Unlock()
	}
	return g
}

// iconSize is that of the icons in rows and buttons.
const iconSize = 16

// typeIcon returns the icon of a type, or a form if it is nil.
func typeIcon(t *screen.Type) *glyph {
	if t == nil {
		return named("kind-form")
	}
	if t.Icon != "" {
		return glyphOf(t.Icon)
	}
	if k := t.TextLook(); k != nil {
		return groupIcon(k.Group)
	}
	if g := named(path.Base(t.Name)); g != nil {
		return g
	}
	switch {
	case t.IsEffect():
		return named("kind-effect")
	case t.Children != screen.NoChildren:
		return named("kind-container")
	}
	return named("kind-widget")
}

// groupIcon returns the icon of a group of looks.
func groupIcon(group string) *glyph {
	if group == formGroup {
		return named("group-saved")
	}
	if g := named("group-" + group); g != nil && group != "" {
		return g
	}
	return named("kind-look")
}
