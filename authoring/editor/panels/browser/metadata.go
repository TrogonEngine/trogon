package browser

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"go/token"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/internal/materialfile"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/content/assets/bake"
)

// Metadata is the optional game-facing part of a tracked asset's sidecar.
type Metadata struct {
	Symbol string
	Tags   []string
	item   Item
	before []byte
}

func ReadMetadata(root *os.Root, item Item) (Metadata, error) {
	if !valid(item.Path) {
		return Metadata{}, errors.New("invalid asset path")
	}
	raw, err := read(root, item.Path+bake.MetaExt, 1<<20)
	if err != nil {
		return Metadata{}, err
	}
	m, err := bake.ParseMeta(raw)
	if err != nil {
		return Metadata{}, err
	}
	if m.GUID != item.ID {
		return Metadata{}, document.ErrExternal
	}
	return Metadata{m.Symbol, m.Tags, item, raw}, nil
}

func validateSymbol(s string) error {
	if s != "" && (!token.IsIdentifier(s) || !token.IsExported(s) || s == "ByTag") {
		return fmt.Errorf("choose an exported Go name other than ByTag for %q", s)
	}
	return nil
}

func (d Metadata) Save(ctx context.Context, root *os.Root) error {
	if err := validateSymbol(d.Symbol); err != nil {
		return err
	}
	m, err := bake.ParseMeta(d.before)
	if err != nil {
		return err
	}
	m.Symbol = d.Symbol
	m.Tags = nil
	for _, v := range d.Tags {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if len(v) > 128 || strings.ContainsAny(v, ",\n\r\x00") {
			return fmt.Errorf("invalid tag %q", v)
		}
		m.Tags = append(m.Tags, v)
	}
	slices.Sort(m.Tags)
	m.Tags = slices.Compact(m.Tags)
	data, err := m.Marshal()
	if err != nil {
		return err
	}
	if len(data) > 1<<20 {
		return errors.New("metadata exceeds one megabyte")
	}
	dir, err := root.OpenRoot(path.Dir(d.item.Path))
	if err != nil {
		return err
	}
	defer dir.Close()
	name := path.Base(d.item.Path) + bake.MetaExt
	return materialfile.Publish(ctx, dir, name, data, func() (bool, error) {
		now, err := read(dir, name, 1<<20)
		if err != nil {
			return false, err
		}
		if !bytes.Equal(now, d.before) {
			return false, document.ErrExternal
		}
		return !bytes.Equal(data, now), nil
	})
}
