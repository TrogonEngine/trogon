//go:build agentapi

package agentapi

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/panels/browser"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Serialize index scans and file transactions with assets.duplicate.
// File I/O runs on the requesting connection, outside the frame loop.
func (p *Plugin) catalog(ctx context.Context, fn func(*os.Root, []browser.Item) (any, error)) (any, error) {
	return p.catalogFrom(ctx, noPage, fn)
}

// assetPages is the listing that the pages of assets.list are cut from.
type assetPages struct {
	items []browser.Item
	at    time.Time
}

// pagesAge is how long the later pages come from the listing of the first.
const pagesAge = 5 * time.Second

// noPage is the offset of a call that is no page and may change the files.
const noPage = -1

// catalogFrom is catalog for a page that starts at offset. Pages after the
// first use its listing while it is new and no asset call came between, so
// that reading a large project page by page does not list it for each.
func (p *Plugin) catalogFrom(ctx context.Context, offset int, fn func(*os.Root, []browser.Item) (any, error)) (any, error) {
	if p.cfg.AssetRoot == "" {
		return nil, errorf(core.CodeInvalid, "no asset root configured")
	}
	p.assetFiles.Lock()
	defer p.assetFiles.Unlock()
	pages := p.assetPages
	p.assetPages = assetPages{}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(p.cfg.AssetRoot)
	if err != nil {
		return nil, errorf(core.CodeInternal, "asset root: %v", err)
	}
	defer root.Close()
	if age := p.now().Sub(pages.at); offset <= 0 || pages.items == nil || age < 0 || age > pagesAge {
		if pages.items, err = p.assetItems.List(ctx, root); err != nil {
			return nil, errorf(core.CodeConflict, "asset index: %v", err)
		}
		pages.at = p.now()
	}
	res, err := fn(root, pages.items)
	if offset >= 0 {
		p.assetPages = pages
	}
	return res, err
}

func (p *Plugin) assetsList(ctx context.Context, _ *conn, params json.RawMessage) (any, error) {
	q, err := decode[agent.AssetListParams](params)
	if err != nil {
		return nil, err
	}
	if q.Limit < 0 || q.Offset < 0 || q.Limit > 100 {
		return nil, errorf(core.CodeInvalid, "expected a nonnegative offset and a limit up to 100")
	}
	if q.Limit == 0 {
		q.Limit = 100
	}
	return p.catalogFrom(ctx, q.Offset, func(_ *os.Root, items []browser.Item) (any, error) {
		res := agent.AssetListResult{Items: []agent.AssetEntry{}}
		for _, item := range items {
			if q.Asset != (uuid.UUID{}) && item.ID.UUID() != q.Asset || q.Importer != "" && item.Importer != q.Importer || !strings.HasPrefix(item.Path, q.Prefix) {
				continue
			}
			if res.Total >= q.Offset && len(res.Items) < q.Limit {
				res.Items = append(res.Items, assetEntry(item))
			}
			res.Total++
		}
		return res, nil
	})
}

func assetEntry(item browser.Item) agent.AssetEntry {
	return agent.AssetEntry{Asset: item.ID.UUID(), Path: item.Path, Importer: item.Importer}
}

func (p *Plugin) withAsset(ctx context.Context, id uuid.UUID, fn func(*os.Root, browser.Item) (any, error)) (any, error) {
	if id == (uuid.UUID{}) {
		return nil, errorf(core.CodeInvalid, "expected an asset GUID")
	}
	return p.catalog(ctx, func(root *os.Root, items []browser.Item) (any, error) {
		for _, item := range items {
			if item.ID.UUID() == id {
				return fn(root, item)
			}
		}
		return nil, errorf(core.CodeNotFound, "no source asset with GUID %s", id)
	})
}

func (p *Plugin) assetsMove(ctx context.Context, _ *conn, params json.RawMessage) (any, error) {
	q, err := decode[agent.AssetMoveParams](params)
	if err != nil {
		return nil, err
	}
	to, err := assetPath(q.To)
	if err != nil {
		return nil, err
	}
	return p.withAsset(ctx, q.Asset, func(root *os.Root, item browser.Item) (any, error) {
		if to == item.Path {
			return assetEntry(item), nil
		}
		if err := browser.MoveAll(ctx, root, []browser.Moved{{From: item.Path, To: to}}, nil, nil); err != nil {
			return nil, errorf(core.CodeConflict, "move: %v", err)
		}
		item.Path = to
		return assetEntry(item), nil
	})
}

func (p *Plugin) assetsDelete(ctx context.Context, _ *conn, params json.RawMessage) (any, error) {
	q, err := decode[agent.AssetDeleteParams](params)
	if err != nil {
		return nil, err
	}
	return p.withAsset(ctx, q.Asset, func(root *os.Root, item browser.Item) (any, error) {
		if item.Path != q.Path {
			return nil, errorf(core.CodeConflict, "asset path changed")
		}
		// Archive looks for GUIDs in documents, and the index knows the links
		// by path too.
		index, err := browser.Inspect(ctx, root)
		if err == nil {
			err = index.Complete()
		}
		if err != nil {
			return nil, errorf(core.CodeConflict, "delete: %v", err)
		}
		if users := index.Consumers[item.Path]; len(users) > 0 {
			return nil, errorf(core.CodeConflict, "delete: %v", &browser.UsedError{Path: item.Path, By: users[0].From})
		}
		dst, err := browser.Archive(ctx, root, item, func(ids browser.References) error {
			return p.do(ctx, func() error {
				var buf [8]uuid.UUID
				refs := buf[:0]
				for _, w := range p.app.Worlds() {
					st, ok := world.StoreOf(w)
					if !ok {
						continue
					}
					for _, e := range world.Capture(st, core.ScenePersist).Entities {
						for _, c := range e.Components {
							for _, f := range c.Fields {
								refs = world.AppendUUIDs(refs[:0], f.Value)
								for _, id := range refs {
									if ids[id] {
										return errorf(core.CodeConflict, "asset is in use in a live world")
									}
								}
							}
						}
					}
				}
				return nil
			})
		})
		if err != nil {
			return nil, errorf(core.CodeConflict, "delete: %v", err)
		}
		return agent.AssetDeleteResult{Asset: q.Asset, Archive: dst}, nil
	})
}
