package document

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/checkout"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

func TestCleanExternalReload(t *testing.T) {
	a, root, base := fixture(t)
	d := openRoom(t, a, root, false)
	must(t, d.Edit("move", move(3)))
	must(t, d.Undo())
	before := d.Revision()
	epoch := d.World().Epoch()
	var observed int
	d.World().Commands().OnResult(func(r *core.BatchResult) {
		if r.Author.Kind != core.AuthorExternal {
			return
		}
		observed++
		st, _ := world.StoreOf(d.World())
		if d.Dirty() || position(d) != 9 || d.World().Epoch() != epoch+1 || r.Revision != before+1 || st.Revision(st.At(0)) != r.Revision {
			t.Fatal("partial external batch")
		}
	})
	disk := bytes.Replace(base, []byte("[1.5, 0, -2.25]"), []byte("[9, 0, 0]"), 1)
	disk = append(disk, ' ')
	must(t, os.WriteFile(d.path, disk, 0600))
	digest := sha256.Sum256(disk)
	if !errors.Is(d.InspectExternal(sha256.Sum256([]byte("stale"))), ErrExternal) || position(d) == 9 {
		t.Fatal("stale reload")
	}
	must(t, d.InspectExternal(digest))
	if observed != 1 || position(d) != 9 || d.Dirty() || d.Revision() <= before || d.Source().Base != digest || !errors.Is(d.Redo(), ErrHistory) || !bytes.Equal(readPart(t, d.path), disk) {
		t.Fatal("external reload")
	}
	must(t, d.Edit("post-merge", move(11)))
	must(t, d.Close())
	d = openRoom(t, a, root, true)
	if position(d) != 11 {
		t.Fatal("lost post-merge edit")
	}
	must(t, d.Undo())
	if position(d) != 9 || d.Dirty() || !errors.Is(d.Undo(), ErrHistory) {
		t.Fatal("undo crossed external edit")
	}
}

func TestGitSaveGuard(t *testing.T) {
	a, root, base := fixture(t)
	d := openRoom(t, a, root, false)
	must(t, d.Edit("local", move(4)))
	must(t, os.Mkdir(filepath.Join(root, ".git"), 0700))
	lock := filepath.Join(root, ".git", "index.lock")
	must(t, os.WriteFile(lock, nil, 0600))
	if !errors.Is(d.Save(), checkout.ErrBusy) || !d.Dirty() || !bytes.Equal(readPart(t, d.path), base) {
		t.Fatal("wrote during checkout")
	}
	must(t, os.Remove(lock))
	must(t, d.Save())
}
