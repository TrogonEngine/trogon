package gamepreview

import (
	"debug/buildinfo"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTrainAndBuildPGO(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a preview twice")
	}
	dir := fixture(t)
	// A real CPU workload ensures even the first frame has profile samples.
	body := strings.Replace(source, `"strconv"`, `"strconv"; "time"`, 1)
	body = strings.Replace(body, "img.Pix[0]=11", `
	end := time.Now().Add(200*time.Millisecond)
	for time.Now().Before(end) {
		img.Pix[0]++
	}
	img.Pix[0]=11`, 1)
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Dir: dir, Project: t.TempDir(), TrainPGO: t.TempDir()}
	size := image.Pt(12, 12)
	g, _, _, err := launch(t.Context(), cfg, size)
	if err != nil {
		t.Fatal(err)
	}
	g.close()
	profiles, err := filepath.Glob(filepath.Join(cfg.TrainPGO, "*.pprof"))
	if err != nil || len(profiles) != 1 {
		t.Fatalf("want one complete CPU profile, got %v, %v", profiles, err)
	}
	cfg.PGO, cfg.TrainPGO = profiles[0], ""
	g, img, _, err := launch(t.Context(), cfg, size)
	if err != nil {
		t.Fatal(err)
	}
	defer g.close()
	if img.Pix[0] != 11 {
		t.Fatal("optimized preview drew the wrong image")
	}
	info, err := buildinfo.ReadFile(g.cmd.Path)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range info.Settings {
		if s.Key == "-pgo" && s.Value == cfg.PGO {
			return
		}
	}
	t.Fatalf("missing profile %s in build info %v", cfg.PGO, info.Settings)
}
