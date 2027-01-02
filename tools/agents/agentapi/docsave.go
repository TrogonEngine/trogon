//go:build agentapi

package agentapi

// doc.save (blueprint §10, "Documents"; §9 saving; M5.10): an agent saves
// an open edit document with compare-and-swap on the file's content hash.
// It needs the document's edit: scope and files. A hash that no longer
// matches the file is conflict; unsaved human edits are busy (reason
// human_unsaved) until the human answers the save prompt; a play world,
// or any save while Play runs, is refused. The document package writes
// the file atomically.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

func fileHash(path string) (string, []byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", nil, err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), b, nil
}

func (p *Plugin) docSave(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.DocSaveParams](params)
	if err != nil {
		return nil, err
	}
	kind, doc, ok := agent.ParseWorld(prm.World)
	if !ok || kind != agent.WorldEdit {
		return nil, errorf(core.CodeInvalid, "doc.save saves an edit world, edit:<doc>; %q is not one (stop Play and save the edit world)", prm.World)
	}
	if !agent.Holds(c.sess.scopes, agent.ScopeFiles) {
		return nil, errorf(core.CodeDenied, "doc.save needs scope %q as well as %q", agent.ScopeFiles, agent.EditScope(doc))
	}
	res := &agent.DocSaveResult{World: prm.World}
	err = p.do(ctx, func() error {
		if w, ok := p.app.World("pie"); ok && w.Mode() == core.WorldPlay {
			return &apiError{code: core.CodeBusy, msg: "Play is running; documents are saved after it stops", retry: time.Second, details: []string{"playing"}}
		}
		p.mu.Lock()
		err := p.humanCheck(prm.World)
		p.mu.Unlock()
		if err != nil {
			return err
		}
		d, err := p.openDocument(prm.World)
		if err != nil {
			return err
		}
		path := d.Source().Path
		disk, _, err := fileHash(path)
		if err != nil && !os.IsNotExist(err) {
			return errorf(core.CodeInternal, "reading %s: %v", filepath.Base(path), err)
		}
		if prm.Hash != "" && prm.Hash != disk {
			return errorf(core.CodeConflict, "%s changed on disk since hash %.12s (now %.12s); reread it", doc, prm.Hash, disk)
		}
		human, err := d.EditorUnsaved()
		if err != nil {
			return apiErr(err)
		}
		if human {
			return &apiError{code: core.CodeBusy, msg: "the document holds unsaved human edits; the human must answer the save prompt first",
				retry: 5 * time.Second, details: []string{"human_unsaved"}}
		}
		if d.Dirty() {
			if err := d.Save(); err != nil {
				return apiErr(err)
			}
		}
		hash, b, err := fileHash(path)
		if err != nil {
			return errorf(core.CodeInternal, "reading back %s: %v", filepath.Base(path), err)
		}
		res.Path, res.Hash, res.Bytes, res.Revision = doc, hash, len(b), d.Revision()
		return nil
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}
