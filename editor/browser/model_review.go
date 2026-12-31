package browser

import (
	"context"
	"crypto/sha256"
	"encoding/json/v2"
	"errors"
	"fmt"
	"go/token"
	"io/fs"
	"os"
	"strings"

	"github.com/trogonengine/trogon/assets/bake"
	"github.com/trogonengine/trogon/core/contracts/assets"
)

// ModelReview maps the new export to the previous, accepted identities.
// A negative match denotes a genuinely new part.
type ModelReview struct {
	Previous, Incoming []bake.ModelPart
	Match              []int
}

func (s *ImportSettings) ReviewModel(ctx context.Context, root *os.Root, item Item) (*ModelReview, error) {
	imp, m, err := checkedImporter(root, item)
	if err != nil {
		return nil, err
	}
	if imp.Name() != "gltf" {
		return nil, errors.New("select a glTF or GLB model")
	}
	var before []bake.ModelPart
	if raw := s.Values["parts"]; len(raw) > 0 {
		if err = json.Unmarshal(raw, &before); err != nil {
			return nil, err
		}
		if err = bake.ValidateModelParts(before); err != nil {
			return nil, err
		}
	}
	lim := assets.DefaultLimits()
	data, err := read(root, item.Path, lim.MaxFileBytes)
	if err != nil {
		return nil, err
	}
	file := item.Path
	if assetRoot(file) == "assets" {
		root, err = root.OpenRoot("assets")
		if err != nil {
			return nil, err
		}
		defer root.Close()
		file = strings.TrimPrefix(file, "assets/")
	}
	in := bake.NewImportContext(file, item.ID, data, m.Settings, lim, func(p string) ([]byte, error) {
		if !valid(p) {
			return nil, fs.ErrInvalid
		}
		return read(root, p, lim.MaxFileBytes)
	})
	incoming, err := bake.ModelParts(ctx, in)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	s.reviewed = &sum
	return matchParts(before, incoming), nil
}

func modelKind(key string) string { kind, _, _ := strings.Cut(key, "/"); return kind }

func matchParts(before, after []bake.ModelPart) *ModelReview {
	r := &ModelReview{Previous: before, Incoming: after, Match: make([]int, len(after))}
	type key struct{ kind, name string }
	byID := map[string]int{}
	oldNames, newNames := map[key]int{}, map[key]int{}
	for j, p := range before {
		byID[p.Source] = j
		oldNames[key{modelKind(p.Source), p.Name}]++
	}
	for _, p := range after {
		newNames[key{modelKind(p.Source), p.Name}]++
	}
	byName := map[key]int{}
	for j, p := range before {
		k := key{modelKind(p.Source), p.Name}
		if k.name != "" && oldNames[k] == 1 && newNames[k] == 1 {
			byName[k] = j
		}
	}
	used := map[int]bool{}
	for i, p := range after {
		r.Match[i] = -1
		if j, ok := byID[p.Source]; ok && (strings.Contains(p.Source, "/id/") || p.Name == before[j].Name) {
			r.Match[i], used[j] = j, true
		}
	}
	for i, p := range after {
		if j, ok := byName[key{modelKind(p.Source), p.Name}]; ok && r.Match[i] < 0 && !used[j] {
			r.Match[i] = j
		}
		if j := r.Match[i]; j >= 0 {
			r.Incoming[i].Symbol = before[j].Symbol
		}
	}
	return r
}

// Assign moves identity and Go name together. If that identity was already
// claimed, swap assignments so a reordered pair can be fixed in one action.
func (r *ModelReview) Assign(i, j int) error {
	if i < 0 || i >= len(r.Incoming) || j < -1 || j >= len(r.Previous) || j >= 0 && modelKind(r.Previous[j].Source) != modelKind(r.Incoming[i].Source) {
		return errors.New("choose a part of the same kind")
	}
	if r.Match[i] == j {
		return nil
	}
	symbol := ""
	if j >= 0 {
		symbol = r.Previous[j].Symbol
		for k, prior := range r.Match {
			if prior == j {
				r.Match[k] = r.Match[i]
				symbol, r.Incoming[k].Symbol = r.Incoming[k].Symbol, r.Incoming[i].Symbol
				break
			}
		}
	}
	r.Match[i], r.Incoming[i].Symbol = j, symbol
	return nil
}

func (r *ModelReview) Parts() ([]bake.ModelPart, error) {
	reserved := map[string]bool{}
	for _, p := range r.Previous {
		reserved[p.Target] = true
	}
	out := make([]bake.ModelPart, len(r.Incoming))
	symbols := map[string]bool{}
	// Reserve incoming source keys too, so fresh generated keys cannot steal one.
	for _, p := range r.Incoming {
		reserved[p.Source] = true
	}
	old := map[string]bool{}
	for _, p := range r.Previous {
		old[p.Target] = true
	}
	next := 1
	for i, p := range r.Incoming {
		if j := r.Match[i]; j >= 0 {
			p.Target = r.Previous[j].Target
		} else if old[p.Source] {
			for reserved[p.Target] {
				p.Target = fmt.Sprintf("%s/id/new_%d", modelKind(p.Source), next)
				next++
			}
			reserved[p.Target] = true
		}
		if name := p.Symbol; name != "" {
			if !token.IsIdentifier(name) || !token.IsExported(name) || symbols[name] || modelKind(p.Source) == "image" {
				return nil, fmt.Errorf("%q must be a unique exported Go name for a mesh or material", name)
			}
			symbols[name] = true
		}
		out[i] = p
	}
	return out, bake.ValidateModelParts(out)
}
