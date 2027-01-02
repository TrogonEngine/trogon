package desk

import (
	"strings"
	"unicode"
)

const (
	unset = "Default"
	mixed = "Mixed"
)

// names are what the inspector calls properties. The file keeps its own
// words, which the tooltip shows. A property that is not here has its own
// name with spaces.
var names = map[string]string{
	"id": "Name", "minWidth": "Least width", "maxWidth": "Most width", "minHeight": "Least height", "maxHeight": "Most height",
	"weight": "Share of space", "anchor": "Stick to", "x": "X", "y": "Y",
	"xTarget": "Beside", "xAlign": "Side", "yTarget": "Above or below", "yAlign": "Position",
	"padding": "Space inside", "margin": "Space outside", "gap": "Gap", "radius": "Round corners", "border": "Border width",
	"align": "Line up", "justify": "Spread", "wrap": "New lines", "textKey": "Translation", "format": "Text around it",
	"antialias": "Smooth edges", "minSize": "Least size", "maxLines": "Most lines", "ellipsis": "End with …",
	"action": "When clicked", "onChange": "When changed", "onSubmit": "On Enter", "variant": "Kind", "enabled": "Usable",
	"source": "Picture", "alt": "Description", "min": "Lowest", "max": "Highest", "checked": "Checked", "placeholder": "Hint",
	"kind": "Accepts", "maxLength": "Most letters", "items": "Entries", "selected": "Chosen entry", "searchable": "Search box",
	"minCellWidth": "Column width", "maxColumns": "Most columns", "decimals": "Decimals", "low": "Low below", "lowColor": "Low color",
}

// choices are names for the words of a choice. Those of one property come
// first, because "center" and "fill" say different things in different places.
var choices = map[string]string{
	"justify.start": "At the start", "justify.center": "In the center", "justify.end": "At the end",
	"justify.between": "Space between", "justify.around": "Space around", "justify.evenly": "Even space",
	"align.stretch":      "Same size",
	"direction.vertical": "Downward", "direction.horizontal": "Side by side", "direction.both": "Both ways",
	"fit.contain": "Show all of it", "fit.cover": "Fill and crop", "fit.fill": "Stretch", "fit.none": "Own size",
	"variant.text": "Only text", "variant.tonal": "Soft",
	"xAlign.rightOf": "Right of it", "xAlign.leftOf": "Left of it", "xAlign.left": "Same left edge", "xAlign.center": "Same center", "xAlign.right": "Same right edge",
	"yAlign.below": "Below it", "yAlign.above": "Above it", "yAlign.top": "Same top edge", "yAlign.center": "Same center", "yAlign.bottom": "Same bottom edge",
	"true": "Yes", "false": "No",
}

func nameOf(prop string) string {
	if n := names[prop]; n != "" {
		return n
	}
	return spaced(prop)
}

func choiceOf(prop, word string) string {
	if n := choices[prop+"."+word]; n != "" {
		return n
	}
	if n := choices[word]; n != "" {
		return n
	}
	return spaced(word)
}

// spaced turns bottomRight into Bottom right.
func spaced(s string) string {
	var b strings.Builder
	for i, r := range s {
		switch {
		case i == 0:
			r = unicode.ToUpper(r)
		case r == '_':
			r = ' '
		case unicode.IsUpper(r):
			b.WriteByte(' ')
			r = unicode.ToLower(r)
		}
		b.WriteRune(r)
	}
	return b.String()
}

// usual are the properties of a widget that the inspector shows also without
// a value, because most people look for them. The others wait behind Show
// more until they have one.
var usual = map[string][]string{
	"Text": {"text", "style", "size", "color", "align"}, "Button": {"text", "action", "variant", "size"},
	"Image": {"source", "fit"}, "Icon": {"name", "size", "color"}, "Checkbox": {"text", "checked"}, "TextField": {"placeholder", "value"},
	"Slider": {"value", "min", "max"}, "Dropdown": {"items", "selected"}, "Radio": {"items", "selected"},
	"ListView": {"items", "selected"}, "GridView": {"items", "selected"}, "List": {"items", "direction", "gap"},
	"ProgressBar": {"value"}, "Gauge": {"value", "shape", "color"}, "Crosshair": {"shape", "color"},
	"Column": {"gap", "align", "justify", "background"}, "Row": {"gap", "align", "justify", "background"},
	"Stack": {"background"}, "Relative": {"gap", "background"}, "Grid": {"columns", "gap"}, "AutoGrid": {"minCellWidth", "gap"},
	"Wrap": {"gap", "justify"}, "Hud": {"gap"}, "Scroll": {"direction"}, "SafeArea": {"margin"}, "Divider": {"color"},
}
