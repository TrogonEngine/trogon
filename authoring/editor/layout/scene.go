package layout

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// ErrNone is returned by [Find] for a scene without a layout.
var ErrNone = errors.New("no layout in this scene: Ctrl+R generates one")

// Find returns the scene's layout host, by ID the first, and its layout.
func Find(doc *document.Document) (uuid.UUID, *Layout, error) {
	ids := doc.OpaqueEntities(Component)
	if len(ids) == 0 {
		return uuid.UUID{}, nil, ErrNone
	}
	data, err := doc.Opaque(ids[0], Component)
	if err != nil {
		return ids[0], nil, err
	}
	l, err := Parse(data)
	return ids[0], l, err
}

// Regenerate lays the scene's layout out again for seed and cfg, or adds
// a first one, and replaces every piece outside the locked rooms as one
// undo step. A locked room's entities are not touched, edits included.
// On an error, such as a *worlds.Diagnostic, the scene does not change.
func Regenerate(ctx context.Context, doc *document.Document, seed uint64, cfg Config) (*Layout, error) {
	host, prev, err := Find(doc)
	if errors.Is(err, ErrNone) {
		host, err = uuid.NewV4(), nil
	}
	if err != nil {
		return nil, err
	}
	next, err := Generate(ctx, prev, seed, cfg)
	if err != nil {
		return nil, err
	}
	data, err := next.Marshal()
	if err != nil {
		return nil, err
	}
	remove := []uuid.UUID{host}
	if prev != nil {
		for _, p := range prev.Pieces(host) {
			if !prev.IsLocked(p.Room) {
				remove = append(remove, p.ID)
			}
		}
	}
	add := []world.SceneEntity{{ID: host, Components: []world.SceneComponent{
		{Name: "world.name", Fields: []world.SceneField{{ID: 1, Value: core.TextValue(core.MustText("Layout"))}}},
		{Name: Component, Raw: data},
	}}}
	for _, p := range next.Pieces(host) {
		if !next.IsLocked(p.Room) {
			add = append(add, p.Entity())
		}
	}
	label := fmt.Sprintf("Regenerate layout, seed %d", seed)
	if prev == nil {
		label = fmt.Sprintf("Generate layout, seed %d", seed)
	}
	if err := doc.Replace(label, remove, add); err != nil {
		return nil, err
	}
	return next, nil
}

// SetLocked locks or unlocks the room at c as one undo step.
func SetLocked(doc *document.Document, c Cell, locked bool) error {
	host, l, err := Find(doc)
	if err != nil {
		return err
	}
	if err := l.SetLocked(c, locked); err != nil {
		return err
	}
	data, err := l.Marshal()
	if err != nil {
		return err
	}
	label := "Unlock room"
	if locked {
		label = "Lock room"
	}
	return doc.SetOpaque(fmt.Sprintf("%s %d,%d", label, c.X, c.Z), host, Component, data)
}
