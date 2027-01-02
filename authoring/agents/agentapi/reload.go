//go:build agentapi

package agentapi

// scene.reload and assets.reload (blueprint §10 "Documents"; M5.1): an
// agent that edited files on disk has the engine read them again, without
// waiting for a file watcher. "A dirty scene is never auto-reloaded": a
// document with unsaved changes, the human's or an agent's, refuses with
// conflict and stays as it is.

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/panels/browser"
	"github.com/trogonengine/trogon/authoring/editor/workspace/checkout"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// maxReloadAssets caps the GUIDs of an assets.reload and the lists of its
// answer.
const maxReloadAssets = 1000

// replaced records that the whole document was read from disk again, by
// scene.reload or by the host itself ([core.AuthorExternal]).
func (ws *worldState) replaced() {
	ws.resync()
	clear(ws.shear)
}

// unsavedError refuses to reload over d's unsaved changes.
func unsavedError(d *document.Document) error {
	why := []string{"dirty"}
	if human, err := d.EditorUnsaved(); err != nil || human {
		why = append(why, "human_unsaved")
	}
	return &apiError{code: core.CodeConflict, details: why,
		msg: d.World().Name() + " has unsaved changes, which a reload would discard: save them or undo them first"}
}

func (p *Plugin) sceneReload(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.SceneReloadParams](params)
	if err != nil {
		return nil, err
	}
	kind, doc, ok := agent.ParseWorld(prm.World)
	if !ok || kind != agent.WorldEdit {
		return nil, errorf(core.CodeInvalid, "scene.reload reloads an edit world, edit:<doc>; %q is not one", prm.World)
	}
	if !agent.Holds(c.sess.scopes, agent.ScopeFiles) {
		return nil, errorf(core.CodeDenied, "scene.reload needs scope %q as well as %q", agent.ScopeFiles, agent.EditScope(doc))
	}
	res := &agent.SceneReloadResult{World: prm.World, Path: doc}
	err = p.do(ctx, func() error {
		if w, ok := p.app.World("pie"); ok && w.Mode() == core.WorldPlay {
			return &apiError{code: core.CodeBusy, msg: "Play is running; documents reload after it stops", retry: time.Second, details: []string{"playing"}}
		}
		d, err := p.openDocument(prm.World)
		if err != nil {
			return err
		}
		if err := p.lease(c.sess, prm.World); err != nil {
			return err
		}
		if d.Dirty() {
			return unsavedError(d)
		}
		hash, b, err := fileHash(d.Source().Path)
		if errors.Is(err, fs.ErrNotExist) {
			return errorf(core.CodeNotFound, "%s is no longer on disk", doc)
		}
		if err != nil {
			return errorf(core.CodeInternal, "reading %s failed", doc)
		}
		if prm.Hash != "" && prm.Hash != hash {
			return errorf(core.CodeConflict, "%s on disk has hash %.12s, not %.12s; reread it", doc, hash, prm.Hash)
		}
		digest := sha256.Sum256(b)
		stale := digest != d.Source().Base
		if !stale {
			// The file of a prefab in it can have changed alone.
			err := d.CheckPrefabs()
			if stale = errors.Is(err, document.ErrExternal); err != nil && !stale {
				return reloadError(doc, err)
			}
		}
		if stale {
			reload := p.cfg.ReloadScene
			if reload == nil {
				reload = (*document.Document).InspectExternal
			}
			if err := reload(d, digest); err != nil {
				return reloadError(doc, err)
			}
			if d.Source().Base != digest || errors.Is(d.CheckPrefabs(), document.ErrExternal) {
				return &apiError{code: core.CodeBusy, msg: "the host put the reload off", retry: time.Second}
			}
			res.Reloaded = true
		}
		ws := d.World().MustResource[*worldState]()
		res.Hash, res.Entities, res.Revision = hash, ws.ents.Len(), ws.rev
		return nil
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

// reloadError gives a document's reload error its code.
func reloadError(doc string, err error) error {
	var pe *fs.PathError
	switch {
	case errors.Is(err, checkout.ErrBusy):
		return &apiError{code: core.CodeBusy, msg: "the host cannot reload now: a Git operation or the human's work is in the way", retry: time.Second}
	case errors.Is(err, document.ErrExternal), errors.Is(err, document.ErrPaired):
		return errorf(core.CodeConflict, "%s: %s", doc, clip(err.Error()))
	case core.CodeOf(err) != core.CodeInternal:
		return apiErr(err)
	case errors.As(err, &pe), errors.Is(err, core.ErrLifecycle):
		return errorf(core.CodeInternal, "reloading %s failed: %s", doc, clip(err.Error()))
	}
	return errorf(core.CodeInvalid, "%s does not load, and the document is unchanged: %s", doc, clip(err.Error()))
}

func (p *Plugin) assetsReload(ctx context.Context, _ *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.AssetsReloadParams](params)
	if err != nil {
		return nil, err
	}
	if len(prm.Assets) > maxReloadAssets {
		return nil, errorf(core.CodeQuota, "%d assets in one call; the limit is %d: send none to reload everything", len(prm.Assets), maxReloadAssets)
	}
	if p.cfg.ReloadAssets == nil {
		return nil, errorf(core.CodeNotFound, "this host does not reload assets")
	}
	// One at a time: a reload imports files, which takes every CPU.
	if !p.reloading.CompareAndSwap(false, true) {
		return nil, &apiError{code: core.CodeBusy, msg: "another assets.reload is running", retry: time.Second}
	}
	defer p.reloading.Store(false)

	// The index is read under the lock the other file methods take; the
	// import, which may be long, runs without it.
	var paths []string
	if _, err := p.catalog(ctx, func(_ *os.Root, items []browser.Item) (any, error) {
		paths, err = selectSources(items, prm.Assets)
		return nil, err
	}); err != nil {
		return nil, err
	}
	res := &agent.AssetsReloadResult{Reloaded: []uuid.UUID{}}
	if paths, err = p.leaveUnsaved(ctx, paths, len(prm.Assets) > 0, res); err != nil {
		return nil, err
	}
	res.Sources = len(paths)
	if len(paths) == 0 {
		return res, nil
	}
	ids, err := p.cfg.ReloadAssets(ctx, paths)
	if err != nil {
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			return nil, errorf(core.CodeQuota, "the reload passed the call's deadline; name fewer assets")
		case errors.Is(err, context.Canceled):
			return nil, &apiError{code: core.CodeRestarting, msg: "the server is shutting down"}
		}
		return nil, apiErr(err)
	}
	ids = slices.Clone(ids)
	slices.SortFunc(ids, uuid.UUID.Compare)
	ids = slices.Compact(ids)
	res.Total = len(ids)
	res.Reloaded = append(res.Reloaded, ids[:min(len(ids), maxReloadAssets)]...)
	return res, nil
}

// selectSources returns the sorted paths of the sources ids name, or of
// every source when ids is empty.
func selectSources(items []browser.Item, ids []uuid.UUID) ([]string, error) {
	want := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	var paths []string
	for _, item := range items {
		if id := item.ID.UUID(); len(ids) == 0 || want[id] {
			paths = append(paths, item.Path)
			delete(want, id)
		}
	}
	for _, id := range ids { // in the caller's order
		if want[id] {
			return nil, errorf(core.CodeNotFound, "no source asset with GUID %s", id)
		}
	}
	slices.Sort(paths)
	return paths, nil
}

// leaveUnsaved takes the open documents with unsaved changes out of paths:
// named ones are refused with conflict, and in a reload of everything they
// are skipped and listed.
func (p *Plugin) leaveUnsaved(ctx context.Context, paths []string, named bool, res *agent.AssetsReloadResult) ([]string, error) {
	if !slices.ContainsFunc(paths, isDocument) {
		return paths, nil
	}
	err := p.do(ctx, func() error {
		for _, w := range p.app.Worlds() {
			d, ok := document.Of(w)
			if !ok || !d.Dirty() {
				continue
			}
			i := slices.IndexFunc(paths, func(rel string) bool {
				return isDocument(rel) && sameFile(filepath.Join(p.cfg.AssetRoot, filepath.FromSlash(rel)), d.Source().Path)
			})
			if i < 0 {
				continue
			}
			if named {
				return unsavedError(d)
			}
			if len(res.Skipped) < maxReloadAssets {
				res.Skipped = append(res.Skipped, paths[i])
			}
			paths = slices.Delete(paths, i, i+1)
		}
		return nil
	})
	slices.Sort(res.Skipped)
	return paths, err
}

// isDocument reports whether an asset path may be open as a document.
func isDocument(rel string) bool {
	ext := strings.ToLower(path.Ext(rel))
	return ext == ".scene" || ext == ".prefab"
}

// sameFile reports whether two paths name one file, however each is
// spelled.
func sameFile(a, b string) bool {
	if filepath.Base(a) != filepath.Base(b) {
		return false
	}
	ia, err1 := os.Stat(a)
	ib, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(ia, ib)
}
