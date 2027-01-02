package merge

import (
	"bytes"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

func TestAddedMeta(t *testing.T) {
	used := assets.NewGUID()
	a := sidecar(t, assets.NewGUID(), "scene", "")
	b := sidecar(t, used, "scene", "")
	for i, pair := range [][2][]byte{{a, b}, {b, a}} {
		r, s, err := AddedMeta(pair[0], pair[1], func(id assets.GUID) bool { return id == used })
		if err != nil || len(r.Conflicts) != 1 || s != []Side{Theirs, Ours}[i] || !bytes.Equal(r.Data, pair[0]) {
			t.Fatal(r, s, err)
		}
		_, s, err = AddedMeta(pair[0], pair[1], func(assets.GUID) bool { return true })
		if s != "" || err != nil {
			t.Fatal(s, err)
		}
	}
}
