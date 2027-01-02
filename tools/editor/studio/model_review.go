package studio

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"os"
	"strings"

	"github.com/trogonengine/trogon/content/assets/bake"
)

func (e *studio) reviewModel(d *importDraft) {
	if d.review != nil {
		e.modelReviewSheet(d)
		return
	}
	e.closeSheet()
	e.assetSoon(func() {
		e.assetOp("Reading model parts…", func(ctx context.Context, root *os.Root, res *assetResult, _ func(assetStep)) error {
			review, err := d.old.ReviewModel(ctx, root, d.item)
			if err != nil {
				return err
			}
			res.then = func() { d.review = review; e.modelReviewSheet(d) }
			return nil
		})
	})
}

func modelPartName(p bake.ModelPart) string {
	if p.Name == "" {
		return p.Source
	}
	return p.Name + "   ·   " + p.Source
}

func (e *studio) modelReviewSheet(d *importDraft) {
	r := d.review
	back := func() { e.importSheet(d, "parts") }
	s := &sheet{name: "model-review", title: "Model parts", ask: "Find a part", note: "Select a part to match an earlier export or give it a Go name.", back: back, dismiss: back}
	accept := func() {
		parts, err := r.Parts()
		if err != nil {
			s.problem = sentence(err)
			return
		}
		raw, err := json.Marshal(parts)
		if err != nil {
			s.problem = sentence(err)
			return
		}
		d.values["parts"] = raw
		back()
	}
	used := make([]bool, len(r.Previous))
	for _, j := range r.Match {
		if j >= 0 {
			used[j] = true
		}
	}
	var missing []sheetRow
	for j, p := range r.Previous {
		if !used[j] {
			missing = append(missing, sheetRow{label: modelPartName(p), note: "Missing   " + p.Symbol, dim: true})
		}
	}
	if len(missing) > 0 {
		s.note = fmt.Sprintf("%d missing. Match a replacement or references to those parts will break.", len(missing))
	}
	s.foot = []popupItem{{action{label: "Use matches", primary: true}, func() {
		if len(missing) == 0 {
			accept()
			return
		}
		cancel := func() { e.showSheet(s) }
		e.showSheet(&sheet{name: "missing-parts", title: "Remove unmatched parts?", note: "Their scene references will no longer resolve after import.", rows: func(string) []sheetRow { return missing }, back: cancel, dismiss: cancel, foot: []popupItem{{action{label: "Accept removals"}, accept}, {action{label: "Back"}, cancel}}})
	}}, {action{label: "Back"}, back}}
	s.rows = func(filter string) []sheetRow {
		var rows []sheetRow
		add := func(row sheetRow) {
			if strings.Contains(strings.ToLower(row.label+" "+row.note), strings.ToLower(filter)) {
				rows = append(rows, row)
			}
		}
		for _, row := range missing {
			add(row)
		}
		for i, p := range r.Incoming {
			note := "New"
			if j := r.Match[i]; j >= 0 {
				prior := r.Previous[j]
				note = "Keep " + prior.Target
				if prior.Name != p.Name || prior.Source != p.Source {
					note = "From " + modelPartName(prior)
				}
			}
			if p.Symbol != "" {
				note += "   ·   " + p.Symbol
			}
			add(sheetRow{label: modelPartName(p), note: note, do: func() { e.matchModelPart(d, i) }})
		}
		return rows
	}
	e.showSheet(s)
}

func (e *studio) matchModelPart(d *importDraft, i int) {
	r := d.review
	part := r.Incoming[i]
	back := func() { e.modelReviewSheet(d) }
	s := &sheet{name: "match-model-part", title: modelPartName(part), note: "Choosing a part already in use swaps the two matches.", back: back, dismiss: back}
	kind, _, _ := strings.Cut(part.Source, "/")
	var rows []sheetRow
	if kind != "image" {
		rows = append(rows, sheetRow{label: "Go name", note: part.Symbol, do: func() {
			cancel := func() { e.showSheet(s) }
			e.showSheet(&sheet{name: "part-go-name", title: "Go asset reference", ask: "Exported name", text: part.Symbol, note: "For example CabinDoor. Leave empty to omit the reference.", done: "Apply", back: cancel, dismiss: cancel, enter: func(name string) error {
				r.Incoming[i].Symbol = strings.TrimSpace(name)
				if _, err := r.Parts(); err != nil {
					r.Incoming[i].Symbol = part.Symbol
					return err
				}
				back()
				return nil
			}})
		}})
	}
	choose := func(j int, label, note string) {
		rows = append(rows, sheetRow{label: label, note: note, mark: r.Match[i] == j, do: func() {
			if err := r.Assign(i, j); err != nil {
				s.problem = sentence(err)
				return
			}
			back()
		}})
	}
	choose(-1, "New part", "Assign a new identity")
	for j, p := range r.Previous {
		if strings.HasPrefix(p.Source, kind+"/") {
			choose(j, modelPartName(p), p.Symbol)
		}
	}
	s.rows = func(string) []sheetRow { return rows }
	e.showSheet(s)
}
