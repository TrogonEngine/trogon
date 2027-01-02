package server

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/netcode/online"
	"github.com/trogonengine/trogon/network/netcode/rollback"
)

func TestSaveFileChecksBeforeRestore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "match.json")
	k1, k2 := netcode.GenerateKey().Public(), netcode.GenerateKey().Public()
	cfg := online.Config{Match: online.Match{Build: 1, Rules: 2, Content: 3}, Keys: []netcode.PublicKey{k1, k2}}
	if tick, err := resume(path, "race", 60, cfg, nil); tick != 0 || err != nil {
		t.Fatalf("new save %d: %v", tick, err)
	}
	if _, err := resume(filepath.Join(path, "missing"), "race", 60, cfg, nil); err == nil {
		t.Fatal("missing directory")
	}
	snapshot := online.HostSnapshot{Boundary: rollback.Hash{Tick: 60, Hash: 42}, Inputs: []byte{0, 1, 2}, State: []byte("test state")}
	if err := saveMatch(path, "race", 60, cfg, snapshot); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// Each mismatch must be detected before invoking the game's loader.
	for _, tc := range []struct {
		protocol string
		rate     int
		cfg      online.Config
	}{
		{"other", 60, cfg}, {"race", 120, cfg},
		{"race", 60, online.Config{Match: online.Match{Build: 2, Rules: 2, Content: 3}, Keys: cfg.Keys}},
		{"race", 60, online.Config{Match: cfg.Match, Keys: []netcode.PublicKey{k2, k1}}},
		{"race", 60, online.Config{Match: cfg.Match, Keys: cfg.Keys[:1]}},
	} {
		if _, err := resume(path, tc.protocol, tc.rate, tc.cfg, nil); err == nil {
			t.Fatal("accepted incompatible save")
		}
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, original) {
		t.Fatal("failed restore overwrote file", err)
	}
	for _, invalid := range [][]byte{nil, original[:len(original)-1], append(original, bytes.Repeat([]byte(" "), maxSaveBytes)...)} {
		if err := os.WriteFile(path, invalid, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := resume(path, "race", 60, cfg, nil); err == nil {
			t.Fatal("accepted invalid save")
		}
	}
}
