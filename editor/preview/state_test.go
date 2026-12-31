package preview

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestStateContract(t *testing.T) {
	for _, bad := range []string{"", "a\x00b", "\xff", strings.Repeat("s", 256)} {
		if validSchema(bad) {
			t.Errorf("accepted %q", bad)
		}
	}
	want := bytes.Repeat([]byte{0, 235}, maxPayload/2)
	state := StateTransfer{
		Schema:  strings.Repeat("s", 255),
		Capture: func() ([]byte, error) { return want, nil },
		Restore: func(got []byte) error {
			if !bytes.Equal(got, want) {
				t.Fatal("different state")
			}
			return nil
		},
		Upgrade: func(string, []byte) ([]byte, error) { t.Fatal("same schema should not be upgraded"); return nil, nil },
	}
	data, err := state.capture()
	if err != nil {
		t.Fatal(err)
	}
	if err := state.restore(data); err != nil {
		t.Fatal(err)
	}
	state.Restore = func([]byte) error { t.Fatal("invalid checkpoint reached restore"); return nil }
	for _, bad := range [][]byte{nil, []byte("missing separator"), {0}, append([]byte{'a', 0}, make([]byte, maxPayload+1)...)} {
		if err := state.restore(bad); err == nil {
			t.Fatal("accepted invalid checkpoint")
		}
	}
	state.Capture = func() ([]byte, error) { return make([]byte, maxPayload+1), nil }
	if _, err := state.capture(); err == nil {
		t.Fatal("oversized capture")
	}
	state.Schema = "updated"
	state.Upgrade = func(string, []byte) ([]byte, error) { return make([]byte, maxPayload+1), nil }
	if err := state.restore(data); err == nil {
		t.Fatal("oversized upgrade")
	}
	unsupported := errors.New("unsupported change")
	state.Upgrade = func(string, []byte) ([]byte, error) { return nil, unsupported }
	if err := state.restore(data); !errors.Is(err, unsupported) {
		t.Fatal(err)
	}
}
