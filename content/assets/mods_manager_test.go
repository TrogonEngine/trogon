package assets_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/content/assets/pak"
	"github.com/trogonengine/trogon/content/mods/manager"
	contract "github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

func write(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
}

func pack(t *testing.T, path, value string) {
	t.Helper()
	var b bytes.Buffer
	id := contract.GUID{1}
	if err := pak.Write(&b, []pak.Entry{{GUID: id, Data: contract.EncodeBlob(id, []byte(value))}}); err != nil {
		t.Fatal(err)
	}
	write(t, path, b.Bytes())
}

func open(t *testing.T, o manager.Options) *manager.Manager {
	t.Helper()
	m, err := manager.Open(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := m.Close(); err != nil {
			t.Error(err)
		}
	})
	return m
}

func TestBadWinningEntry(t *testing.T) {
	o := manager.Options{OpenPack: assets.OpenModPack, Dir: t.TempDir()}
	pack(t, filepath.Join(o.Dir, "base.pak"), "good")
	path := filepath.Join(o.Dir, "override.pak")
	pack(t, path, "corrupt")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data[64] ^= 1
	write(t, path, data)
	m := open(t, o)
	if _, ok, err := m.Read(contract.GUID{1}); !ok || !errors.Is(err, contract.ErrCorrupt) {
		t.Fatalf("corrupt entry: %t %v", ok, err)
	}
	if !errors.Is(m.Verify(), contract.ErrCorrupt) {
		t.Fatal("checksum missed")
	}
	o.MaxEntryBytes = 1
	for _, c := range open(t, o).List() {
		if c.Order != 0 {
			t.Fatal("ignored limits")
		}
	}
}

func TestModVerifyRejectsMismatchedGUID(t *testing.T) {
	o := manager.Options{OpenPack: assets.OpenModPack, Dir: t.TempDir()}
	var buf bytes.Buffer
	if err := pak.Write(&buf, []pak.Entry{{GUID: contract.GUID{1}, Data: contract.EncodeBlob(contract.GUID{2}, nil)}}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "mismatch.pak")
	write(t, path, buf.Bytes())
	if err := o.Install(path); !errors.Is(err, contract.ErrCorrupt) {
		t.Fatalf("mismatched GUID: %v", err)
	}
	if len(open(t, o).List()) != 0 {
		t.Fatal("left a failed pack installed")
	}
}
