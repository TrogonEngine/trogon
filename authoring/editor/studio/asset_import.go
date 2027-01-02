package studio

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"image"
	"maps"
	"math"
	"os"
	"path"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/panels/browser"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// An importField is one setting that the importer of a file reads from the
// .meta file beside it. The lists below follow the importers of the assets
// repository: TextureImporter, KTX2Importer, GLTFImporter, HDRImporter,
// WAVImporter and OggImporter. Materials and shaders have no settings.
type importField struct {
	key, label, note string
	choices          []importChoice
	number           bool    // typed instead of chosen
	whole            bool    // no fractions
	lo, hi           float64 // the number's range
	def              string  // the JSON that a missing key stands for
	unit             string
}

type importChoice struct{ label, value, note string }

func onOff(key, label, note string, inverted bool) importField {
	f := importField{key: key, label: label, note: note, def: "false", choices: []importChoice{{"Off", "false", ""}, {"On", "true", ""}}}
	if inverted { // the key turns something off
		f.choices = []importChoice{{"On", "false", ""}, {"Off", "true", ""}}
	}
	return f
}

func sizes(key, label, note string) importField {
	f := importField{key: key, label: label, note: note, def: "0", choices: []importChoice{{"As large as it is", "0", ""}}}
	for n := 128; n <= 4096; n *= 2 {
		f.choices = append(f.choices, importChoice{fmt.Sprintf("%d pixels", n), fmt.Sprint(n), ""})
	}
	return f
}

func compression(formats ...importChoice) importField {
	return importField{key: "compression", label: "Compression", note: "How the picture is kept on the graphics card", def: `"auto"`,
		choices: append([]importChoice{{"Automatic", `"auto"`, "best for each device"}, {"None", `"none"`, "exact, but large"}}, formats...)}
}

var (
	bc1  = importChoice{"BC1", `"bc1"`, "small, computers"}
	bc4  = importChoice{"BC4", `"bc4"`, "one channel, computers"}
	bc5  = importChoice{"BC5", `"bc5"`, "two channels, computers"}
	bc7  = importChoice{"BC7", `"bc7"`, "good, computers"}
	etc2 = importChoice{"ETC2", `"etc2"`, "small, phones"}
	eac1 = importChoice{"EAC R11", `"eac-r11"`, "one channel, phones"}
	eac2 = importChoice{"EAC RG11", `"eac-rg11"`, "two channels, phones"}
	ast4 = importChoice{"ASTC 4x4", `"astc4x4"`, "good, phones"}
	ast6 = importChoice{"ASTC 6x6", `"astc6x6"`, "smaller, phones"}
	ast8 = importChoice{"ASTC 8x8", `"astc8x8"`, "smallest, phones"}
)

// importFields are the settings that exist for a file.
func importFields(it browser.Item) []importField {
	texture := []importField{
		compression(bc1, bc4, bc5, bc7, etc2, eac1, eac2, ast4, ast6, ast8),
		sizes("max_size", "Largest size", "A larger picture is halved until it fits"),
		onOff("normal_map", "Normal map", "The picture holds the slopes of a surface", false),
		onOff("no_mips", "Smaller copies", "They keep the picture calm when it is far away", true),
	}
	loops := []importField{
		{key: "loop_start", label: "Loop starts at", note: "Counted in samples from the start of the sound", number: true, whole: true, hi: math.MaxInt32, def: "0", unit: "samples"},
		{key: "loop_end", label: "Loop ends before", note: "0 plays the sound once", number: true, whole: true, hi: math.MaxInt32, def: "0", unit: "samples"},
	}
	switch it.Importer {
	case "texture":
		space := importField{key: "color_space", label: "The picture holds", def: `"srgb"`, choices: []importChoice{{"Colours", `"srgb"`, "what you see"}, {"Data", `"linear"`, "such as roughness"}}}
		return append([]importField{space}, texture...)
	case "ktx2":
		return texture // the file itself says what it holds
	case "gltf":
		return []importField{
			{key: "scale", label: "Scale", note: "2 makes the model twice as large", number: true, lo: 1e-6, hi: 1e6, def: "1"},
			compression(bc1, bc7, etc2, ast4, ast6, ast8),
			sizes("max_texture_size", "Largest picture", "Larger pictures of the model are halved until they fit"),
			onOff("no_lod", "Simpler when far away", "Large meshes get versions with fewer triangles", true),
		}
	case "hdr":
		f := importField{key: "face_size", label: "Sharpness of reflections", def: "64"}
		for n := 8; n <= 256; n *= 2 {
			f.choices = append(f.choices, importChoice{fmt.Sprintf("%d pixels", n), fmt.Sprint(n), ""})
		}
		return []importField{f}
	case "wav", "ogg":
		return loops
	}
	return nil
}

// An importDraft holds the settings until the file is imported again.
type importDraft struct {
	item   browser.Item
	old    browser.ImportSettings
	values map[string]jsontext.Value
	fields []importField
	review *browser.ModelReview
}

func (d *importDraft) value(f importField) string {
	if v, ok := d.values[f.key]; ok {
		return string(v)
	}
	return f.def
}

// set leaves out what the importer does by itself.
func (d *importDraft) set(f importField, value string) {
	if value == f.def {
		delete(d.values, f.key)
		return
	}
	d.values[f.key] = jsontext.Value(value)
}

func (d *importDraft) say(f importField) string {
	v := d.value(f)
	for _, c := range f.choices {
		if c.value == v {
			return c.label
		}
	}
	return strings.TrimSpace(strings.Trim(v, `"`) + " " + f.unit)
}

// openImportSettings shows how the selected file is imported.
func (e *studio) openImportSettings() {
	ui := e.assetPanel
	item, ok := ui.item(ui.file)
	if !ok {
		return
	}
	fields := importFields(item)
	if len(fields) == 0 {
		ui.say("This kind of file has no import settings", false)
		return
	}
	root, err := os.OpenRoot(e.root)
	if err != nil {
		ui.say(sentence(err), true)
		return
	}
	defer root.Close()
	old, err := browser.ReadImportSettings(root, item)
	if err != nil {
		ui.say(sentence(err), true)
		return
	}
	values := maps.Clone(old.Values)
	if values == nil {
		values = map[string]jsontext.Value{}
	}
	e.importSheet(&importDraft{item: item, old: old, values: values, fields: fields}, "")
}

func (e *studio) importSheet(d *importDraft, at string) {
	s := &sheet{name: "import-settings", title: "Import settings", note: "They are kept beside the file, for everyone who works on the project",
		rowHeight: 52, chart: 52, paintDetail: d.paintSetting,
		foot: []popupItem{{action{icon: "refresh", label: "Import again", primary: true}, func() {
			e.closeSheet()
			e.assetSoon(func() { e.reimport(d.item, d.old, d.values, false) })
		}}, {action{label: "Cancel", key: "Esc"}, e.closeSheet}}}
	s.paintChart = func(p painter, r image.Rectangle) {
		hasOverrides := false
		for _, f := range d.fields {
			if d.value(f) != f.def {
				hasOverrides = true
				break
			}
		}
		reset := action{icon: "undo", label: "Reset to defaults", off: !hasOverrides}
		mid := (r.Min.Y + r.Max.Y) / 2
		x := r.Max.X - p.actionWidth(reset)
		p.assetMark(image.Rect(r.Min.X, mid-21, r.Min.X+42, mid+21), d.item.Path, assetKinds[kindOf(d.item.Path)].icon)
		p.own().text(image.Rect(r.Min.X+54, mid-22, x-12, mid+1), path.Base(d.item.Path), theme.Body, theme.Bright, true)
		dir := path.Dir(d.item.Path)
		if dir == "." {
			dir = p.say("Project folder")
		}
		p.own().text(image.Rect(r.Min.X+54, mid, x-12, mid+20), dir, theme.Small, theme.Quiet, false)
		p.button(image.Rect(x, mid-16, r.Max.X, mid+16), reset, button{field: "sheet/import-settings/reset", do: func() {
			// Retain settings from newer importers that we don't expose.
			for _, f := range d.fields {
				d.set(f, f.def)
			}
			s.problem = ""
		}})
	}
	s.rows = func(string) []sheetRow {
		var rows []sheetRow
		for _, f := range d.fields {
			row := sheetRow{id: f.key, icon: noIcon, label: f.label, note: d.say(f), mark: f.key == at}
			if d.value(f) != f.def {
				row.icon = "check" // not what the importer does by itself
			}
			row.do = func() { e.importChoice(d, f) }
			rows = append(rows, row)
		}
		if d.item.Importer == "gltf" {
			note := "Set up"
			if len(d.values["parts"]) != 0 {
				note = "Review"
			}
			rows = append(rows, sheetRow{id: "parts", label: "Model parts", note: note, do: func() { e.reviewModel(d) }})
		}
		return rows
	}
	e.showSheet(s)
}

func (d *importDraft) paintSetting(p painter, r image.Rectangle, it sheetRow, fg uint32) {
	var f importField
	for _, field := range d.fields {
		if field.key == it.id {
			f = field
			break
		}
	}
	mid := (r.Min.Y + r.Max.Y) / 2
	left, right := r.Min.X+6, r.Max.X-178
	ink := uint32(theme.Soft)
	if d.value(f) != f.def {
		ink = theme.Jade
		p.fill(image.Rect(r.Min.X-4, mid-12, r.Min.X-1, mid+12), ink)
	}
	title := image.Rect(left, r.Min.Y, right-10, r.Max.Y)
	if f.note != "" {
		title.Max.Y = mid + 3
		p.text(image.Rect(left, mid+1, right-10, mid+21), f.note, theme.Small, theme.Quiet, false)
	}
	p.text(title, it.label, theme.Body, fg, true)
	box := image.Rect(right, mid-16, r.Max.X, mid+16)
	p.box(box, 5, theme.Coal, theme.Bevel)
	p.text(image.Rect(right+10, mid-16, r.Max.X-24, mid+16), it.note, theme.Body, ink, false)
	if !f.number {
		p.icon("chevron-down", r.Max.X-14, mid, 11, theme.Quiet)
	}
}

func (e *studio) importChoice(d *importDraft, f importField) {
	back := func() { e.importSheet(d, f.key) }
	s := &sheet{name: "import-" + f.key, title: f.label, note: f.note, back: back}
	if f.number {
		s.ask, s.done, s.text = "Type a number", "Set", d.value(f)
		s.foot = []popupItem{{action{label: "Back", key: "Esc"}, back}}
		s.enter = func(text string) error {
			v, err := importNumber(text, f)
			if err != nil {
				return err
			}
			d.set(f, v)
			back()
			return nil
		}
		e.showSheet(s)
		return
	}
	s.rowHeight = 38
	s.foot = []popupItem{{action{label: "Back", key: "Esc"}, back}}
	s.rows = func(string) []sheetRow {
		var rows []sheetRow
		for _, c := range f.choices {
			row := sheetRow{id: c.value, icon: noIcon, label: c.label, note: c.note, mark: c.value == d.value(f), do: func() { d.set(f, c.value); back() }}
			if c.value == f.def && c.note == "" {
				row.note = "Default"
			}
			if row.mark {
				row.icon = "check"
			}
			rows = append(rows, row)
		}
		return rows
	}
	e.showSheet(s)
}

func importNumber(text string, f importField) (string, error) {
	n, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(text), ",", "."), 64)
	switch {
	case err != nil || math.IsNaN(n):
		return "", errors.New("type a number")
	case f.whole && n != math.Trunc(n):
		return "", errors.New("type a number without a fraction")
	case n < f.lo || n > f.hi:
		if f.lo == 0 {
			return "", fmt.Errorf("type a number from 0 to %.0f", f.hi)
		}
		return "", errors.New("type a number above 0")
	}
	return strconv.FormatFloat(n, 'f', -1, 64), nil
}

// reimport imports the file again with other settings.
func (e *studio) reimport(item browser.Item, old browser.ImportSettings, values map[string]jsontext.Value, undo bool) {
	ui := e.assetPanel
	base := path.Base(item.Path)
	e.painted = image.Point{}
	e.assetOp("Importing "+base+" again…", func(ctx context.Context, root *os.Root, res *assetResult, _ func(assetStep)) error {
		now, warnings, err := browser.Reimport(ctx, root, item, old, values)
		if err != nil {
			return fmt.Errorf("the settings stay as they were. %s", sentence(err))
		}
		res.selected, res.restored = item.Path, undo
		if !undo && old.Changed(values) {
			res.settings = &settingsStep{item: item, old: old, now: now}
		}
		switch {
		case undo:
			res.note = "The import settings of " + base + " are back"
		case len(warnings) > 0:
			res.note = "Imported " + base + " again. " + sentence(errorText(strings.Join(warnings, ". ")))
		default:
			res.note = "Imported " + base + " again"
		}
		return nil
	})
	ui.commit = ui.done != nil
}
