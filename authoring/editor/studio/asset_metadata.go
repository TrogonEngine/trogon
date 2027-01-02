package studio

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/panels/browser"
)

func (e *studio) editMetadata() {
	ui := e.assetPanel
	item, ok := ui.item(ui.file)
	if !ok {
		return
	}
	root, err := os.OpenRoot(e.root)
	if err != nil {
		ui.say(sentence(err), true)
		return
	}
	data, err := browser.ReadMetadata(root, item)
	root.Close()
	if err != nil {
		ui.say(sentence(err), true)
		return
	}
	s := &sheet{name: "asset-metadata", title: "Asset metadata", note: item.Path}
	back := func() { e.showSheet(s) }
	edit := func(label, note, value string, set func(string)) {
		e.showSheet(&sheet{name: "asset-name", title: label, ask: label, note: note, text: value, done: "Apply", back: back, dismiss: back, enter: func(text string) error {
			set(strings.TrimSpace(text))
			back()
			return nil
		}})
	}
	save := func(generate bool) {
		e.closeSheet()
		e.assetSoon(func() {
			e.assetOp("Saving asset metadata…", func(ctx context.Context, root *os.Root, res *assetResult, _ func(assetStep)) error {
				if err := data.Save(ctx, root); err != nil {
					return err
				}
				res.note = "Saved metadata for " + item.Path
				if generate {
					count, err := browser.GenerateReferences(ctx, root)
					if err != nil {
						return fmt.Errorf("saved metadata, could not generate Go references: %w", err)
					}
					res.note = fmt.Sprintf("Generated %d Go references in %s", count, browser.AssetRefsFile)
				}
				return nil
			})
			ui.commit = ui.done != nil
		})
	}
	s.rows = func(string) []sheetRow {
		tags := strings.Join(data.Tags, ", ")
		return []sheetRow{
			{label: "Go name", note: data.Symbol, do: func() {
				edit("Go name", "For example BirchTree. Leave empty to omit this asset.", data.Symbol, func(value string) { data.Symbol = value })
			}},
			{label: "Tags", note: tags, do: func() {
				edit("Tags", "Separate tags with commas", tags, func(value string) { data.Tags = strings.Split(value, ",") })
			}},
			{label: "Save metadata", do: func() { save(false) }},
			{label: "Save and generate Go references", note: "All named assets and parts", do: func() { save(true) }},
		}
	}
	back()
}
