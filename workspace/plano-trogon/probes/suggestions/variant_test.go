// Extra test for the SDK-pinned proposal package. Both adapters use the
// package's recorded replies and fake binaries. Approval is simulated here.
package proposal

import (
	"bytes"
	"os"
	"testing"

	"github.com/trogonengine/playtest/example/lamps"
)

func TestApprovedLampsRegression(t *testing.T) {
	for _, tc := range []struct {
		provider, file, check string
		step                  int
		tick                  uint64
	}{{"codex", "ok.txt", "dark", 2, 6}, {"claude", "ok.json", "lit", 1, 1}} {
		t.Run(tc.provider, func(t *testing.T) {
			tmp := t.TempDir()
			t.Setenv("TMPDIR", tmp)
			s, err := suggestFrom(t, tc.provider, tc.file)
			if err != nil {
				t.Fatal(err)
			}
			preview := s.Preview()
			t.Log(preview.String())
			scene, err := lamps.DecodeScene([]byte(lampsScene))
			if err != nil {
				t.Fatal(err)
			}
			before, err := scene.Encode()
			if err != nil {
				t.Fatal(err)
			}
			altered := []byte(preview.Digest)
			altered[0] = '0' + (altered[0]+1)%2
			if data, err := s.Approve(Approval{Digest: string(altered)}); err == nil || len(data) > 0 {
				t.Fatal("approved changed digest")
			}
			data, err := s.Approve(Approval{Digest: preview.Digest})
			if err != nil {
				t.Fatal(err)
			}
			good := lamps.Lab{Project: lamps.Default(), Scene: scene}
			bad := lamps.Lab{Project: lamps.Default(), Scene: scene}
			toggle := bad.Project.Actions["toggle"]
			toggle.Apply = func(*lamps.State, lamps.Step) error { return nil }
			bad.Project.Actions["toggle"] = toggle
			for range 2 {
				ok, err := good.Run(t.Context(), "approved", data)
				if err != nil || ok.Failure != "" || ok.Tick != preview.Ticks || ok.Seed != preview.Seed {
					t.Fatalf("good: %+v %v", ok, err)
				}
				failure, err := bad.Run(t.Context(), "approved", data)
				if err != nil || failure.Failure == "" || failure.Seed != preview.Seed || failure.Action != "toggle" || failure.Step != tc.step || failure.Tick != tc.tick || failure.Predicate != tc.check {
					t.Fatalf("broken toggle: %+v %v", failure, err)
				}
				after, err := scene.Encode()
				if err != nil || !bytes.Equal(before, after) {
					t.Fatal("edited scene changed")
				}
				t.Logf("seed %d good %d ticks, broken toggle failed at step %d tick %d: %s", ok.Seed, ok.Tick, failure.Step, failure.Tick, failure.Failure)
			}
			if entries, err := os.ReadDir(tmp); err != nil || len(entries) != 0 {
				t.Fatalf("proposal left files: %v %v", entries, err)
			}
		})
	}
}
