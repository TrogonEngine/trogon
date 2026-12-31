package gamepreview

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPreviewEmbeddedAssets(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a series of previews")
	}
	dir := fixture(t)
	write := func(file, data string) {
		t.Helper()
		path := filepath.Join(dir, file)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	body := strings.Replace(source, `"image"`, `"image"; "embed"`, 1)
	body = strings.Replace(body, "type game", `//go:embed .data/settings.dat
var setting string

//go:embed sprites/*.txt
var sprites embed.FS

type game`, 1)
	body = strings.Replace(body, "img.Pix[0]=11", `files,_:=sprites.ReadDir("sprites")
 img.Pix[0],img.Pix[2]=setting[0],byte(len(files))`, 1)
	write("main.go", body)
	write("sprites/a.txt", "a")
	size := image.Pt(16, 16)
	h, err := Start(t.Context(), Config{Dir: dir, Project: t.TempDir()}, size)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := h.Close(); err != nil {
			t.Error(err)
		}
	})
	wait := func(problem bool, setting, count byte) Status {
		t.Helper()
		until := time.Now().Add(30 * time.Second)
		for {
			s, img := h.Poll(size, nil)
			if time.Now().After(until) || s.Problem != "" && !strings.Contains(s.Problem, "no matching files") {
				t.Fatalf("expected %q / %d, problem %t, got %+v", setting, count, problem, s)
			}
			if !s.Building && (s.Problem != "") == problem &&
				(setting == 0 || img != nil && img.Pix[0] == setting && img.Pix[2] == count) {
				return s
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	// A missing file must be able to repair even the first build.
	wait(true, 0, 0)
	write(".data/settings.dat", "A")
	first := wait(false, 'A', 1)
	write("sprites/ignored.bin", "unrelated")
	time.Sleep(300 * time.Millisecond)
	if s := wait(false, 'A', 1); s.PID != first.PID {
		t.Fatal("unmatched file restarted the game")
	}
	write(".data/settings.dat", "B")
	wait(false, 'B', 1)
	write("sprites/b.txt", "b")
	wait(false, 'B', 2)
	if err := os.Rename(filepath.Join(dir, "sprites/b.txt"), filepath.Join(dir, "sprites/b.disabled")); err != nil {
		t.Fatal(err)
	}
	before := wait(false, 'B', 1)
	if err := os.Rename(filepath.Join(dir, ".data/settings.dat"), filepath.Join(dir, ".data/settings.disabled")); err != nil {
		t.Fatal(err)
	}
	if failed := wait(true, 'B', 1); failed.PID != before.PID {
		t.Fatal("failed embed build replaced the active game")
	}
	write(".data/settings.dat", "C")
	wait(false, 'C', 1)
}

func TestLiveEmbeddedAssets(t *testing.T) {
	const tuning = `package tuning
import "embed"
//go:embed boosts/*.bonus
var files embed.FS
func Extra() uint64 {
	entries,_:=files.ReadDir("boosts")
	var n uint64
	for _, entry := range entries {
		data,_:=files.ReadFile("boosts/"+entry.Name())
		n+=uint64(len(data))
	}
	return n
}
`
	g := startLiveGame(t, map[string]string{
		"rules/steps.go": `package rules
import "preview.test/game/speed"
func Move(n uint64) uint64 { return speed.Advance(n) }
func Tick(n uint64) uint64 { return n+1 }`,
		"speed/speed.go": `package speed
import (_ "embed"; "preview.test/game/tuning")
//go:embed base.txt
var base string
func Advance(n uint64) uint64 {
	if base=="reset" { return 0 }
	return n+uint64(len(base))+tuning.Extra()
}`,
		"speed/base.txt":        "",
		"tuning/params.go":      tuning,
		"tuning/boosts/a.bonus": "a",
		"tuning/new/a.bonus":    "new",
	})
	var initial Status
	await := func(label string, generation uint64, problem string) Status {
		t.Helper()
		s := g.wait(label, func(s Status) bool {
			w := s.Workers[0]
			return s.Workers[1].Generation > 0 && !w.Ready && !w.Building &&
				(w.Generation >= generation && w.Problem == "" && problem == "" || w.Problem != "")
		})
		w := s.Workers[0]
		if w.Generation != generation || problem == "" && w.Problem != "" || !strings.Contains(w.Problem, problem) ||
			s.Workers[1].Generation != 1 || s.Workers[1].Problem != "" || initial.PID != 0 &&
			(s.PID != initial.PID || s.Workers[1].PID != initial.Workers[1].PID) {
			t.Fatalf("%s changed the wrong worker or reported an unexpected error: %+v", label, s)
		}
		return s
	}
	initial = await("initial workers", 1, "")
	g.write("speed/base.txt", "a")
	await("direct asset edit", 2, "")
	g.write("tuning/boosts/a.bonus", "aa")
	before := await("transitive asset edit", 3, "")
	g.write("tuning/boosts/ignored.txt", "unrelated")
	time.Sleep(300 * time.Millisecond)
	if s := await("unmatched file", 3, ""); s.Workers[0].Build != before.Workers[0].Build {
		t.Fatal("unmatched file triggered a build")
	}
	g.write("tuning/boosts/b.bonus", "b")
	await("added glob match", 4, "")
	hide := func(name string) {
		t.Helper()
		path := filepath.Join(g.dir, "tuning/boosts", name)
		if err := os.Rename(path, path+".disabled"); err != nil {
			t.Fatal(err)
		}
	}
	hide("b.bonus")
	last := await("removed glob match", 5, "")
	wasX, wasFrames := g.x, g.frames
	hide("a.bonus")
	failed := await("last match missing", 5, "no matching files")
	if failed.Workers[0].PID != last.Workers[0].PID || g.frames <= wasFrames || g.x-wasX != 3*(g.frames-wasFrames) {
		t.Fatal("missing asset changed the game", failed)
	}
	g.write("tuning/boosts/a.bonus", "aaa")
	g.wait("restored asset", func(s Status) bool { return s.Workers[0].Generation >= 6 })
	restored := await("restored asset", 6, "")
	g.write("speed/base.txt", "reset")
	rejected := await("validator rollback", 6, "counter reset")
	if rejected.Workers[0].PID != restored.Workers[0].PID {
		t.Fatal("invalid embedded data replaced the working worker", rejected)
	}
	g.write("speed/base.txt", "b")
	g.wait("fixed direct asset", func(s Status) bool { return s.Workers[0].Generation >= 7 })
	g.write("tuning/params.go", strings.ReplaceAll(tuning, "boosts", "new"))
	await("changed embed pattern", 8, "")
	g.write("tuning/new/b.bonus", "b")
	await("new pattern", 9, "")
}
